import 'dart:async';
import 'dart:convert';
import 'dart:developer' as developer;
import 'dart:io';

import 'wiki/wiki_hub_screen.dart';
import 'profile_selector_screen.dart';
import 'backend_selector_screen.dart';
import 'debug/debug_drawer.dart';
import 'lock_screen.dart';
import '../service/activity_log.dart';
import '../service/wiki_service.dart';
import '../service/presence_service.dart';
import '../service/backend_profile_service.dart';
import '../service/presence_style_service.dart';
import '../ui/hold_gesture.dart';
import '../ui/motion.dart';
import '../ui/presence/presence_mood.dart';
import '../ui/presence/presence_visual.dart';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:audioplayers/audioplayers.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:livekit_client/livekit_client.dart';
import 'package:permission_handler/permission_handler.dart';

import '../generated/config.dart';
import '../service/api_service.dart';
import '../service/backend_discovery.dart';

// ---- State ----------------------------------------------------------------

enum DonorState {
  idle,
  discovering,
  connecting,
  listening,
  thinking,
  deciding,
  heardButSilent,
  speaking,
  error,
}

class DonorSessionState {
  final DonorState donorState;
  final String? errorMessage;

  /// Whether the backend agent participant has joined the room.
  final bool agentJoined;

  /// Count of TTS audio packets received from the backend.
  final int audioPacketsReceived;

  /// Live voice-energy level (0..1), from LiveKit's active-speaker level for
  /// the local participant. Drives the living bonsai's ripple strength.
  final double amplitude;

  /// Most recent activity-log lines (capped), newest last.
  final List<LogLine> activityLog;

  /// Live conversation transcript (capped), newest last.
  final List<TranscriptLine> transcript;

  /// The resolved API base URL (set after backend discovery).
  final String? apiUrl;

  /// The currently selected presence profile slug.
  final String activePresenceSlug;

  /// The backend to connect to (null until the store has finished its initial
  /// async load, at which point it is always set — see
  /// [DonorNotifier.restoreSession]). A `local` backend falls through to mDNS
  /// discovery; a `fixed` one is used directly.
  final BackendProfile? selectedBackend;

  const DonorSessionState({
    this.donorState = DonorState.idle,
    this.errorMessage,
    this.agentJoined = false,
    this.audioPacketsReceived = 0,
    this.amplitude = 0,
    this.activityLog = const [],
    this.transcript = const [],
    this.apiUrl,
    this.activePresenceSlug = 'donor-elias',
    this.selectedBackend,
  });

  DonorSessionState copyWith({
    DonorState? donorState,
    String? errorMessage,
    bool? agentJoined,
    int? audioPacketsReceived,
    double? amplitude,
    List<LogLine>? activityLog,
    List<TranscriptLine>? transcript,
    String? apiUrl,
    String? activePresenceSlug,
    BackendProfile? selectedBackend,
  }) =>
      DonorSessionState(
        donorState: donorState ?? this.donorState,
        errorMessage: errorMessage,
        agentJoined: agentJoined ?? this.agentJoined,
        audioPacketsReceived: audioPacketsReceived ?? this.audioPacketsReceived,
        amplitude: amplitude ?? this.amplitude,
        activityLog: activityLog ?? this.activityLog,
        transcript: transcript ?? this.transcript,
        apiUrl: apiUrl ?? this.apiUrl,
        activePresenceSlug: activePresenceSlug ?? this.activePresenceSlug,
        selectedBackend: selectedBackend ?? this.selectedBackend,
      );
}

// ---- Notifier -------------------------------------------------------------

class DonorNotifier extends Notifier<DonorSessionState> {
  Room? _room;
  EventsListener<RoomEvent>? _roomListener;
  final _player = AudioPlayer();
  bool _audioContextSet = false;

  // TTS chunk-reassembly state.
  // The backend splits each WAV blob into ≤15 KB "tts.audio" messages, each
  // prefixed with [uint32 offset BE][uint32 total BE].  We accumulate chunks
  // here and play the audio only when all bytes have arrived.
  Uint8List? _audioBuf;
  int _audioExpectedTotal = 0;
  int _audioReceived = 0;

  /// Endpoints discovered earlier in this app run. Re-used on reconnect so we
  /// skip the mDNS/health-check round trip (and the "Looking for server…"
  /// screen) once the backend has already been found.
  BackendEndpoints? _knownEndpoints;

  final _backendStore = const BackendProfileStore();

  static const _maxLogLines = 200;

  @override
  DonorSessionState build() => const DonorSessionState();

  /// Restores persisted session choices on startup: the selected backend
  /// (defaults to [KodamaConfig.defaultBackendId]) and the last presence
  /// profile used with that backend (defaults to `'donor-elias'` if none
  /// was ever saved).
  /// Called once from the screen's `initState`, in every build mode, so both
  /// choices survive restarts on release/TestFlight builds too.
  Future<void> restoreSession() async {
    final backend = await _backendStore.selected();
    final slug = await _backendStore.lastProfileSlug(backend.id);
    state = state.copyWith(
      selectedBackend: backend,
      activePresenceSlug: slug,
    );
  }

  /// Append a timestamped line to the activity log, mirror it to the dev
  /// console (`flutter run` / DevTools), and preserve the current error.
  void _log(String message) {
    developer.log(message, name: 'donor');
    debugPrint('[donor] $message');
    final next = [...state.activityLog, LogLine(DateTime.now(), message)];
    if (next.length > _maxLogLines) {
      next.removeRange(0, next.length - _maxLogLines);
    }
    state = state.copyWith(activityLog: next, errorMessage: state.errorMessage);
  }

  /// Append a line to the conversation transcript panel (separate from the
  /// diagnostic activity log below it).
  void _logTranscript(String role, String text) {
    final next = [...state.transcript, TranscriptLine(DateTime.now(), role, text)];
    if (next.length > _maxLogLines) {
      next.removeRange(0, next.length - _maxLogLines);
    }
    state = state.copyWith(transcript: next, errorMessage: state.errorMessage);
  }

  Future<void> connect({String? manualHost}) async {
    state = state.copyWith(
      donorState: DonorState.discovering,
      errorMessage: null,
      agentJoined: false,
      audioPacketsReceived: 0,
    );
    try {
      _log('Unlock gesture completed — requesting microphone permission.');
      final micStatus = await Permission.microphone.request();
      if (!micStatus.isGranted) {
        _log('Microphone permission denied.');
        state = state.copyWith(
          donorState: DonorState.error,
          errorMessage: 'Microphone permission denied. Enable it in Settings.',
        );
        return;
      }
      _log('Microphone permission granted.');

      // A selected fixed backend (e.g. a GCP Cloud Run URL) skips
      // mDNS/manual-host discovery entirely — see backend_selector_screen.dart.
      final fixedBackend = state.selectedBackend?.kind == BackendKind.fixed
          ? state.selectedBackend
          : null;

      BackendEndpoints? endpoints;
      String bearerToken = KodamaConfig.bearerToken;

      if (fixedBackend != null) {
        _log('Using selected backend: ${fixedBackend.name} (${fixedBackend.baseUrl})');
        bearerToken = fixedBackend.effectiveBearerToken;
        // livekitUrl is unknown ahead of time for hosted backends — the
        // session response below carries the authoritative LiveKit URL
        // (e.g. LiveKit Cloud), so this is only a placeholder.
        endpoints = BackendEndpoints(apiUrl: fixedBackend.baseUrl, livekitUrl: '');
      } else {
        // Resolve host via Bonjour, cache, or manual override.
        final overrideHost = (manualHost != null && manualHost.isNotEmpty)
            ? manualHost
            : KodamaConfig.manualHostOverride.isNotEmpty
                ? KodamaConfig.manualHostOverride
                : null;

        if (_knownEndpoints != null && overrideHost == null) {
          endpoints = _knownEndpoints;
          _log('Reusing already-discovered backend: ${endpoints!.apiUrl}');
        } else {
          endpoints = await discoverBackend(manualHost: overrideHost, onLog: _log);
        }

        if (endpoints == null) {
          _log('Discovery failed — no backend found.');
          state = state.copyWith(
            donorState: DonorState.error,
            errorMessage: 'Could not find the Kodama server on this network.',
          );
          return;
        }
        _knownEndpoints = endpoints;
      }

      _log('Backend resolved: api=${endpoints.apiUrl}');
      state = state.copyWith(apiUrl: endpoints.apiUrl);

      state = state.copyWith(donorState: DonorState.connecting);
      await _configureAudioSession();

      // Model settings (STT/Reasoning/TTS/VAD, plus the background thinker)
      // are resolved entirely server-side from the profile's persisted
      // settings — see model_settings_screen.dart and
      // provider.ProfileSettings on the backend — so nothing is sent here.
      _log('Creating session on ${fixedBackend?.id ?? localBackendId} '
          '(token length ${bearerToken.length})…');
      if (bearerToken.isEmpty) {
        throw Exception(
          'No bearer token configured for this backend. '
          'GCP profiles need their token baked in at build time.',
        );
      }
      final session = await ApiService.createSession(
        baseUrl: endpoints.apiUrl,
        bearerToken: bearerToken,
        presenceSlug: state.activePresenceSlug,
      );
      _log('Session created: ${session.sessionId}');

      _room = Room();
      _roomListener = _room!.createListener();
      _attachRoomListeners(_roomListener!);

      // For a fixed/hosted backend there is no local-network LiveKit
      // endpoint to discover — use the server-provided URL (e.g. LiveKit
      // Cloud). For local discovery, the discovered URL is used instead
      // because Docker returns a localhost URL that's unreachable from a
      // device.
      final livekitUrl =
          fixedBackend != null ? session.livekitUrl : endpoints.livekitUrl;
      _log('Connecting to LiveKit at $livekitUrl…');
      await _room!.connect(livekitUrl, session.livekitToken);
      _log('Connected to LiveKit room.');

      // If the agent already joined before our listener attached, reflect it.
      final remoteCount = _room!.remoteParticipants.length;
      if (remoteCount > 0) {
        _log('$remoteCount participant(s) already in room.');
        state = state.copyWith(agentJoined: true);
      }

      // Enable mic — the agent-worker runs VAD on the continuous RTP stream.
      await _room!.localParticipant?.setMicrophoneEnabled(true);
      _log('Microphone published — streaming audio to backend.');

      state = state.copyWith(donorState: DonorState.listening);
      _log('Ready — listening.');
    } catch (e) {
      _log('Connection error: $e');
      state = state.copyWith(
        donorState: DonorState.error,
        errorMessage: e.toString(),
      );
    }
  }

  void _attachRoomListeners(EventsListener<RoomEvent> listener) {
    listener
      ..on<DataReceivedEvent>((event) {
        _log('Data received (topic=${event.topic ?? '-'}, ${event.data.length} bytes).');
        _handleDataMessage(event.data, event.topic);
      })
      ..on<ParticipantConnectedEvent>((event) {
        _log('Agent joined room: ${event.participant.identity}');
        state = state.copyWith(agentJoined: true);
      })
      ..on<ParticipantDisconnectedEvent>((event) {
        _log('Participant left: ${event.participant.identity}');
      })
      ..on<TrackSubscribedEvent>((event) {
        _log('Track subscribed from ${event.participant.identity} (${event.track.kind}).');
      })
      ..on<ActiveSpeakersChangedEvent>((event) {
        // Drives the living bonsai's ripple strength from real voice energy
        // rather than a decorative loop — see `ui/bonsai/ripple_painter.dart`.
        final localId = _room?.localParticipant?.identity;
        final local = event.speakers.where((p) => p.identity == localId);
        final level = local.isEmpty ? 0.0 : local.first.audioLevel.toDouble();
        state = state.copyWith(amplitude: level.clamp(0.0, 1.0));
      })
      ..on<RoomReconnectingEvent>((_) {
        _log('LiveKit reconnecting…');
      })
      ..on<RoomReconnectedEvent>((_) {
        _log('LiveKit reconnected.');
      })
      ..on<RoomDisconnectedEvent>((event) {
        _log('LiveKit disconnected (reason=${event.reason}).');
      });
  }

  void clearError() {
    state = state.copyWith(donorState: DonorState.idle, errorMessage: null);
  }

  /// Switch to a different donor presence profile (only allowed when idle),
  /// and persist the choice against the current backend so it survives app
  /// restarts.
  Future<void> setPresenceSlug(String slug) async {
    if (state.donorState != DonorState.idle) return;
    final backendId = state.selectedBackend?.id ?? localBackendId;
    await _backendStore.setLastProfileSlug(backendId, slug);
    state = state.copyWith(activePresenceSlug: slug);
  }

  /// Switch which backend `connect()` targets, persist the choice so it
  /// survives app restarts, and restore that backend's own last-used presence
  /// profile (profiles are fetched per-backend, so each backend remembers its
  /// own).
  Future<void> setBackend(BackendProfile backend) async {
    await _backendStore.setSelectedId(backend.id);
    // A newly-selected backend invalidates any previously-discovered
    // endpoints (they belonged to whichever backend was active before).
    _knownEndpoints = null;
    final slug = await _backendStore.lastProfileSlug(backend.id);
    state = state.copyWith(selectedBackend: backend, activePresenceSlug: slug);
  }

  Future<void> disconnect() async {
    _log('Ending session…');
    await _room?.localParticipant?.setMicrophoneEnabled(false);
    await _roomListener?.dispose();
    _roomListener = null;
    await _room?.disconnect();
    _room = null;
    await _player.stop();
    // Keep the activity log, presence slug, and backend selection so the next
    // unlock can reconnect quickly and the user can still read what happened.
    state = DonorSessionState(
      activityLog: state.activityLog,
      transcript: state.transcript,
      apiUrl: state.apiUrl,
      activePresenceSlug: state.activePresenceSlug,
      selectedBackend: state.selectedBackend,
    );
    _log('Session ended. Backend stays discovered for a quick reconnect.');
  }

  Future<void> _configureAudioSession() async {
    if (_audioContextSet) return;
    _audioContextSet = true;
    // PlayAndRecord lets the mic stay active while TTS audio plays through the
    // speaker. defaultToSpeaker routes audio to the loudspeaker, not earpiece.
    await AudioPlayer.global.setAudioContext(
      AudioContext(
        iOS: AudioContextIOS(
          category: AVAudioSessionCategory.playAndRecord,
          options: {
            AVAudioSessionOptions.defaultToSpeaker,
            AVAudioSessionOptions.allowBluetooth,
          },
        ),
        android: const AudioContextAndroid(
          isSpeakerphoneOn: false,
          stayAwake: true,
          contentType: AndroidContentType.speech,
          usageType: AndroidUsageType.media,
          audioFocus: AndroidAudioFocus.gain,
        ),
      ),
    );
  }

  void _handleDataMessage(List<int> data, String? topic) {
    try {
      if (topic == 'tts.audio') {
        _handleTtsChunk(data);
        return;
      }

      final jsonStr = utf8.decode(data);
      final json = jsonDecode(jsonStr) as Map<String, dynamic>;
      final type = json['type'] as String?;

      switch (type) {
        case 'transcript':
          final role = json['role'] as String? ?? 'agent';
          final text = json['text'] as String? ?? '';
          if (text.isNotEmpty) {
            _log('${role == 'user' ? 'You' : 'Kodama'}: $text');
            _logTranscript(role, text);
          }
        case 'agent.state':
          final s = json['state'] as String? ?? 'listening';
          _log('Agent state → $s');
          state = state.copyWith(
            donorState: _parseDonorState(s),
            // Clear error when state transitions to a non-error state.
            errorMessage: null,
          );
        case 'agent.error':
          final msg = json['message'] as String? ?? 'An error occurred';
          _log('Agent error: $msg');
          state = state.copyWith(errorMessage: msg);
        case 'tts.stop':
          // The backend detected the user talking over Kodama (barge-in) and
          // wants us to stop immediately, instead of finishing a reply the
          // user has already interrupted.
          _log('Barge-in — stopping TTS playback.');
          _stopTtsPlayback();
        case 'agent.metrics':
          final stt = json['stt_ms'] as num? ?? 0;
          final llmTtft = json['llm_ttft_ms'] as num? ?? 0;
          final llmTotal = json['llm_total_ms'] as num? ?? 0;
          final tts = json['tts_ms'] as num? ?? 0;
          final total = json['total_ms'] as num? ?? 0;
          _log(
            'Latency — STT: ${stt}ms | LLM(TTFT): ${llmTtft}ms | '
            'LLM(total): ${llmTotal}ms | TTS: ${tts}ms | Total: ${total}ms',
          );
        case 'onboarding.progress':
          // Informational until the deferred status screen consumes this
          // live (docs/api/datachannel.md). Log it so the activity view
          // doesn't treat a known type as unhandled.
          _log(formatOnboardingProgressLog(json));
        default:
          _log('Unhandled data message type: $type');
      }
    } catch (e) {
      _log('Failed to parse data message: $e');
    }
  }

  /// Stops any in-progress/queued TTS playback and discards whatever partial
  /// "tts.audio" reassembly was in flight, so a superseded reply (the user
  /// barged in) doesn't keep playing over them. Safe to call even if nothing
  /// is currently playing/reassembling.
  Future<void> _stopTtsPlayback() async {
    _audioBuf = null;
    _audioExpectedTotal = 0;
    _audioReceived = 0;
    try {
      await _player.stop();
    } catch (e) {
      _log('Error stopping TTS playback: $e');
    }
  }

  /// Accumulates a chunked "tts.audio" data-channel message and plays the WAV
  /// once all chunks have been received.
  ///
  /// Each chunk payload: [uint32 offset BE][uint32 total BE][audio bytes…]
  void _handleTtsChunk(List<int> raw) {
    if (raw.length < 8) {
      _log('TTS chunk too short (${raw.length} bytes) — ignoring.');
      return;
    }
    final bytes = Uint8List.fromList(raw);
    final bd = ByteData.sublistView(bytes);
    final offset = bd.getUint32(0, Endian.big);
    final total = bd.getUint32(4, Endian.big);
    final chunk = bytes.sublist(8);

    if (offset == 0 || _audioBuf == null || _audioExpectedTotal != total) {
      _log('TTS stream start — total=$total bytes.');
      _audioBuf = Uint8List(total);
      _audioExpectedTotal = total;
      _audioReceived = 0;
    }

    if (offset + chunk.length > _audioExpectedTotal) {
      _log('TTS chunk out of range (offset=$offset len=${chunk.length} total=$_audioExpectedTotal) — resetting.');
      _audioBuf = null;
      _audioReceived = 0;
      _audioExpectedTotal = 0;
      return;
    }

    _audioBuf!.setRange(offset, offset + chunk.length, chunk);
    _audioReceived += chunk.length;

    if (_audioReceived >= _audioExpectedTotal) {
      _log('TTS audio assembled ($_audioExpectedTotal bytes) — playing.');
      state = state.copyWith(
        audioPacketsReceived: state.audioPacketsReceived + 1,
        errorMessage: state.errorMessage,
      );
      _playTtsAudio(_audioBuf!);
      _audioBuf = null;
      _audioReceived = 0;
      _audioExpectedTotal = 0;
    }
  }

  Future<void> _playTtsAudio(Uint8List wavBytes) async {
    try {
      // audioplayers BytesSource writes to a temp file with no extension, which
      // causes iOS AVPlayer to fail ("Failed to set playerItem") because it
      // cannot determine the audio format from the filename.  Write to a named
      // .wav file and use DeviceFileSource so AVPlayer sees the correct type.
      final tmpFile = File('${Directory.systemTemp.path}/tts_kodama.wav');
      await tmpFile.writeAsBytes(wavBytes, flush: true);
      await _player.play(DeviceFileSource(tmpFile.path));
    } catch (e) {
      _log('TTS playback error: $e');
    }
  }

  DonorState _parseDonorState(String s) => switch (s) {
        'listening' => DonorState.listening,
        'thinking' => DonorState.thinking,
        'deciding' => DonorState.deciding,
        'heard_but_silent' => DonorState.heardButSilent,
        'speaking' => DonorState.speaking,
        _ => DonorState.listening,
      };
}

/// Formats an `onboarding.progress` data-channel payload for the activity
/// log. Extracted so the wire shape can be unit-tested without a LiveKit
/// connection (see `test/state_model_test.dart`).
String formatOnboardingProgressLog(Map<String, dynamic> json) {
  final complete = json['complete'] == true;
  if (complete) return 'Onboarding — complete';
  final section = json['section'] as String? ?? '';
  final nodeId = json['node_id'] as String? ?? '';
  if (section.isEmpty && nodeId.isEmpty) {
    return 'Onboarding — in progress';
  }
  if (nodeId.isEmpty) return 'Onboarding — $section';
  if (section.isEmpty) return 'Onboarding — $nodeId';
  return 'Onboarding — $section / $nodeId';
}

final donorProvider =
    NotifierProvider<DonorNotifier, DonorSessionState>(DonorNotifier.new);

// ---- Screen ---------------------------------------------------------------

/// Maps the notifier's [DonorState] onto the wordless [SessionMood] grammar.
/// [DonorState.idle] has no mood of its own — it is rendered as
/// [LockScreen] instead, one level up in [DonorScreen.build].
SessionMood _moodFor(DonorState state) => switch (state) {
      DonorState.idle => SessionMood.dormant,
      DonorState.discovering || DonorState.connecting => SessionMood.waking,
      DonorState.listening => SessionMood.listening,
      DonorState.thinking => SessionMood.thinking,
      DonorState.deciding => SessionMood.deciding,
      DonorState.heardButSilent => SessionMood.heardButSilent,
      DonorState.speaking => SessionMood.speaking,
      DonorState.error => SessionMood.error,
    };

class DonorScreen extends ConsumerStatefulWidget {
  const DonorScreen({super.key});

  @override
  ConsumerState<DonorScreen> createState() => _DonorScreenState();
}

class _DonorScreenState extends ConsumerState<DonorScreen> {
  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(donorProvider.notifier).restoreSession());
    Future.microtask(() => ref.read(presenceStyleProvider.notifier).restore());
  }

  Future<void> _openBackendSelector(BuildContext context) async {
    final notifier = ref.read(donorProvider.notifier);
    final selection = await Navigator.of(context).push<BackendSelection>(
      MaterialPageRoute(builder: (_) => const BackendSelectorScreen()),
    );
    if (selection != null) {
      await notifier.setBackend(selection.backend);
      await notifier.setPresenceSlug(selection.profile.slug);
    } else {
      // The user may have only switched to "Local network" (which pops
      // without a BackendSelection) — re-sync in case the selection changed.
      await notifier.restoreSession();
    }
  }

  Future<void> _openDebugDrawer(BuildContext context, DonorSessionState sess) async {
    final fixedBaseUrl = sess.selectedBackend?.kind == BackendKind.fixed
        ? sess.selectedBackend!.baseUrl
        : null;
    final bearerToken = sess.selectedBackend?.effectiveBearerToken ?? KodamaConfig.bearerToken;
    await openDebugDrawer(
      context,
      backend: sess.selectedBackend,
      presenceSlug: sess.activePresenceSlug,
      onOpenBackendSelector: () => _openBackendSelector(context),
      modelOptionsBaseUrl: sess.apiUrl ?? fixedBaseUrl,
      modelOptionsBearerToken: bearerToken,
      activityLog: sess.activityLog,
      transcript: sess.transcript,
    );
  }

  Future<void> _openKnowledgeBase(BuildContext context, DonorSessionState sess) async {
    if (sess.apiUrl == null) return;
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => WikiHubScreen(
        wikiService: WikiService(
          baseUrl: sess.apiUrl!,
          bearerToken: sess.selectedBackend?.effectiveBearerToken ??
              KodamaConfig.bearerToken,
          presenceSlug: sess.activePresenceSlug,
        ),
      ),
    ));
  }

  Future<void> _openProfileSelector(BuildContext context, DonorSessionState sess) async {
    if (sess.apiUrl == null) return;
    final notifier = ref.read(donorProvider.notifier);
    final svc = PresenceService(
      baseUrl: sess.apiUrl!,
      bearerToken: sess.selectedBackend?.effectiveBearerToken ??
          KodamaConfig.bearerToken,
    );
    final profile = await Navigator.of(context).push<PresenceProfile>(
      MaterialPageRoute(builder: (_) => ProfileSelectorScreen(service: svc)),
    );
    if (profile != null && mounted) {
      await notifier.setPresenceSlug(profile.slug);
    }
  }

  Future<void> _showManualHostSheet(BuildContext context) async {
    final notifier = ref.read(donorProvider.notifier);
    await showModalBottomSheet(
      context: context,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (_) => _ManualHostSheet(
        onConnect: (host) => notifier.connect(manualHost: host),
      ),
    );
  }

  Widget _cornerIcons(BuildContext context, DonorSessionState sess, {bool showLockOnly = false}) {
    // Both the lock screen and the session screen now sit on the Kodama
    // forest-deep background, so this shared corner row uses Kodama tones
    // rather than the Aenima theme's, on both call sites.
    final iconColor = KodamaColors.mark.withValues(alpha: 0.5);
    final buttons = <Widget>[];

    if (showLockOnly && sess.apiUrl != null) {
      buttons.add(IconButton(
        icon: Icon(Icons.folder_open, color: iconColor),
        tooltip: 'Knowledge Base',
        onPressed: () => _openKnowledgeBase(context, sess),
      ));
      buttons.add(IconButton(
        icon: Icon(Icons.switch_account, color: iconColor),
        tooltip: 'Switch profile (${sess.activePresenceSlug})',
        onPressed: () => _openProfileSelector(context, sess),
      ));
    }

    // Always present, release builds included — it is the only way to reach
    // the backend selector, and a shipped build starts on "Local network".
    buttons.add(IconButton(
      icon: Icon(Icons.circle, size: 10, color: iconColor.withValues(alpha: 0.6)),
      tooltip: 'Debug',
      onPressed: () => _openDebugDrawer(context, sess),
    ));

    return Row(mainAxisSize: MainAxisSize.min, children: buttons);
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(donorProvider);
    final notifier = ref.read(donorProvider.notifier);

    if (sess.donorState == DonorState.idle) {
      return LockScreen(
        onUnlock: () => notifier.connect(),
        topRight: _cornerIcons(context, sess, showLockOnly: true),
      );
    }

    final mood = _moodFor(sess.donorState);
    final presenceStyle = ref.watch(presenceStyleProvider);
    final showManualHost = sess.donorState == DonorState.error &&
        (sess.errorMessage?.contains('Could not find') ?? false);

    return Scaffold(
      backgroundColor: KodamaColors.background,
      body: SafeArea(
        child: Stack(
          children: [
            // Full bleed: the falling styles use the whole screen, so the
            // hold-to-end gesture covers it rather than a centered object.
            // The corner icons sit above this layer and keep their taps.
            SizedBox.expand(
              child: HoldToTrigger(
                duration: KMotion.draw,
                onComplete: () {
                  if (sess.donorState == DonorState.error) {
                    notifier.clearError();
                  } else {
                    notifier.disconnect();
                  }
                },
                // Debug-only: a stray double-tap must not change what a real
                // donor is looking at mid-conversation. Release builds pick
                // the style from the gallery instead.
                onDoubleTap: kDebugMode
                    ? () => ref.read(presenceStyleProvider.notifier).cycle()
                    : null,
                builder: (context, progress) => PresenceVisual(
                  style: presenceStyle,
                  mood: mood,
                  amplitude: sess.amplitude,
                  errorTint: sess.donorState == DonorState.error,
                  holdProgress: progress,
                ),
              ),
            ),
            if (showManualHost)
              Positioned(
                bottom: 24,
                left: 0,
                right: 0,
                child: Center(
                  child: IconButton(
                    icon: Icon(Icons.wifi_off, color: KodamaColors.mark.withValues(alpha: 0.5)),
                    tooltip: 'Enter server address manually',
                    onPressed: () => _showManualHostSheet(context),
                  ),
                ),
              ),
            Positioned(
              top: 8,
              right: 8,
              child: _cornerIcons(context, sess),
            ),
          ],
        ),
      ),
    );
  }
}

/// A minimal fallback for the rare case where mDNS discovery still fails —
/// e.g. a network that blocks multicast. Owns its own [TextEditingController]
/// and disposes it in [State.dispose], which only ever runs after this sheet
/// is fully unmounted — unlike disposing manually right after the
/// `showModalBottomSheet` future resolves, which can race the sheet's exit
/// animation (see the redesign plan's writeup of the donor screen's old
/// bearer-token dialog for exactly that bug).
class _ManualHostSheet extends StatefulWidget {
  const _ManualHostSheet({required this.onConnect});

  final ValueChanged<String> onConnect;

  @override
  State<_ManualHostSheet> createState() => _ManualHostSheetState();
}

class _ManualHostSheetState extends State<_ManualHostSheet> {
  final _controller = TextEditingController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _submit() {
    final host = _controller.text.trim();
    if (host.isEmpty) return;
    Navigator.of(context).pop();
    widget.onConnect(host);
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: EdgeInsets.only(
          left: 16,
          right: 16,
          top: 8,
          bottom: 16 + MediaQuery.of(context).viewInsets.bottom,
        ),
        child: Row(
          children: [
            Expanded(
              child: TextField(
                controller: _controller,
                autofocus: true,
                decoration: const InputDecoration(hintText: '192.168.1.5'),
                keyboardType: TextInputType.url,
                onSubmitted: (_) => _submit(),
              ),
            ),
            const SizedBox(width: 8),
            IconButton.filled(
              icon: const Icon(Icons.arrow_forward),
              onPressed: _submit,
            ),
          ],
        ),
      ),
    );
  }
}
