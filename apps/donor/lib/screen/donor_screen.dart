import 'dart:async';
import 'dart:convert';
import 'dart:developer' as developer;
import 'dart:io';
import 'wiki/wiki_hub_screen.dart';
import 'profile_selector_screen.dart';
import 'backend_selector_screen.dart';
import 'model_settings_screen.dart';
import '../service/wiki_service.dart';
import '../service/presence_service.dart';
import '../service/backend_profile_service.dart';
import '../service/model_settings_service.dart';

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

/// A single timestamped line in the in-app activity log.
class LogLine {
  final DateTime time;
  final String message;
  const LogLine(this.time, this.message);
}

/// A single turn of the live conversation transcript, as reported by the
/// backend over the "transcript" data-channel message.
class TranscriptLine {
  final DateTime time;
  final String role; // "user" or "agent"
  final String text;
  const TranscriptLine(this.time, this.role, this.text);
}

class DonorSessionState {
  final DonorState donorState;
  final String? errorMessage;

  /// Whether the backend agent participant has joined the room.
  final bool agentJoined;

  /// Count of TTS audio packets received from the backend.
  final int audioPacketsReceived;

  /// Most recent activity-log lines (capped), newest last.
  final List<LogLine> activityLog;

  /// Live conversation transcript (capped), newest last.
  final List<TranscriptLine> transcript;

  /// The resolved API base URL (set after backend discovery).
  final String? apiUrl;

  /// The currently selected presence profile slug.
  final String activePresenceSlug;

  /// The debug-selected backend to connect to (null until the debug store has
  /// finished its initial async load, at which point it is always set — see
  /// [DonorNotifier.loadSavedBackend]). Debug builds only; production builds
  /// always fall through to mDNS discovery regardless of this value's kind.
  final BackendProfile? selectedBackend;

  const DonorSessionState({
    this.donorState = DonorState.idle,
    this.errorMessage,
    this.agentJoined = false,
    this.audioPacketsReceived = 0,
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

  static const _maxLogLines = 50;

  @override
  DonorSessionState build() => const DonorSessionState();

  /// Loads the debug-persisted backend selection (defaults to "Local
  /// network"). Called once from the screen's `initState` — debug builds
  /// only; the value is otherwise ignored by [connect].
  Future<void> loadSavedBackend() async {
    final backend = await _backendStore.selected();
    state = state.copyWith(selectedBackend: backend);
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
      _log('Begin pressed — requesting microphone permission.');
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

      // A debug-selected fixed backend (e.g. a GCP Cloud Run URL) skips
      // mDNS/manual-host discovery entirely — see backend_selector_screen.dart.
      final fixedBackend = state.selectedBackend?.kind == BackendKind.fixed
          ? state.selectedBackend
          : null;

      BackendEndpoints? endpoints;
      String bearerToken = KodamaConfig.bearerToken;

      if (fixedBackend != null) {
        _log('Using debug-selected backend: ${fixedBackend.name} (${fixedBackend.baseUrl})');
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

      // Debug-only per-session model overrides (STT/Reasoning/TTS/VAD) — see
      // model_settings_screen.dart. No-op in release builds since the
      // settings screen is unreachable there and the store defaults to empty.
      final modelSettings = kDebugMode ? await const ModelSettingsStore().load() : null;
      if (modelSettings != null && !modelSettings.isEmpty) {
        _log('Using debug model settings override.');
      }

      _log('Creating session…');
      final session = await ApiService.createSession(
        baseUrl: endpoints.apiUrl,
        bearerToken: bearerToken,
        presenceSlug: state.activePresenceSlug,
        modelSettings: modelSettings,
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
      _log('Ready — listening. Speak naturally.');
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

  /// Switch to a different donor presence profile (only allowed when idle).
  void setPresenceSlug(String slug) {
    if (state.donorState != DonorState.idle) return;
    state = state.copyWith(activePresenceSlug: slug);
  }

  /// Debug-only: switch which backend `connect()` targets, and persist the
  /// choice so it survives app restarts.
  Future<void> setBackend(BackendProfile backend) async {
    await _backendStore.setSelectedId(backend.id);
    // A newly-selected backend invalidates any previously-discovered
    // endpoints (they belonged to whichever backend was active before).
    _knownEndpoints = null;
    state = state.copyWith(selectedBackend: backend);
  }

  Future<void> disconnect() async {
    _log('Ending session…');
    await _room?.localParticipant?.setMicrophoneEnabled(false);
    await _roomListener?.dispose();
    _roomListener = null;
    await _room?.disconnect();
    _room = null;
    await _player.stop();
    // Keep the activity log, presence slug, and debug backend selection so
    // the next Begin can reconnect quickly and the user can still read what
    // happened.
    state = DonorSessionState(
      activityLog: state.activityLog,
      transcript: state.transcript,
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
        default:
          _log('Unhandled data message type: $type');
      }
    } catch (e) {
      _log('Failed to parse data message: $e');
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

final donorProvider =
    NotifierProvider<DonorNotifier, DonorSessionState>(DonorNotifier.new);

// ---- Screen ---------------------------------------------------------------

class DonorScreen extends ConsumerStatefulWidget {
  const DonorScreen({super.key});

  @override
  ConsumerState<DonorScreen> createState() => _DonorScreenState();
}

class _DonorScreenState extends ConsumerState<DonorScreen> {
  final _hostController = TextEditingController();
  bool _showLog = true;

  @override
  void initState() {
    super.initState();
    if (kDebugMode) {
      // Load the persisted debug backend selection (defaults to "Local
      // network"). No-op in release builds, where connect() always uses
      // mDNS/manual-host discovery regardless of this state.
      Future.microtask(() => ref.read(donorProvider.notifier).loadSavedBackend());
    }
  }

  @override
  void dispose() {
    _hostController.dispose();
    super.dispose();
  }

  /// Opens the debug model-settings screen. Requires a known API base URL to
  /// fetch GET /v1/model-options from — either the currently-discovered
  /// backend, or a fixed debug-selected backend's baseUrl (available even
  /// before the first connect). Local-network mode with no prior connection
  /// has no known URL yet; ask the user to connect once first.
  Future<void> _openModelSettings(BuildContext context, DonorSessionState sess) async {
    final fixedBaseUrl = sess.selectedBackend?.kind == BackendKind.fixed
        ? sess.selectedBackend!.baseUrl
        : null;
    final baseUrl = sess.apiUrl ?? fixedBaseUrl;
    if (baseUrl == null) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text('Connect once (or pick a fixed backend) before configuring model settings.'),
        ),
      );
      return;
    }
    final bearerToken = sess.selectedBackend?.effectiveBearerToken ?? KodamaConfig.bearerToken;
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => ModelSettingsScreen(
          optionsService: ModelOptionsService(baseUrl: baseUrl, bearerToken: bearerToken),
        ),
      ),
    );
  }

  Future<void> _openBackendSelector(BuildContext context) async {
    final notifier = ref.read(donorProvider.notifier);
    final selection = await Navigator.of(context).push<BackendSelection>(
      MaterialPageRoute(builder: (_) => const BackendSelectorScreen()),
    );
    if (selection != null) {
      await notifier.setBackend(selection.backend);
      notifier.setPresenceSlug(selection.profile.slug);
    } else {
      // The user may have only switched to "Local network" (which pops
      // without a BackendSelection) — re-sync in case the selection changed.
      await notifier.loadSavedBackend();
    }
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(donorProvider);
    final notifier = ref.read(donorProvider.notifier);
    final colors = context.aColors;
    final showManualEntry = sess.donorState == DonorState.error &&
        sess.errorMessage != null &&
        sess.errorMessage!.contains('Could not find');
    final inSession = sess.donorState != DonorState.idle &&
        sess.donorState != DonorState.discovering &&
        sess.donorState != DonorState.error;

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        backgroundColor: Colors.transparent,
        title: Text(
          'Kodama — Share Your Story',
          style: context.aText.titleMedium?.copyWith(
            color: colors.textSecondary,
            fontWeight: FontWeight.w300,
          ),
        ),
        actions: [
          if (kDebugMode)
            IconButton(
              icon: Icon(Icons.tune, color: colors.textTertiary),
              tooltip: 'Model settings (STT/Reasoning/TTS)',
              onPressed: sess.donorState != DonorState.idle
                  ? null
                  : () => _openModelSettings(context, sess),
            ),
          if (sess.apiUrl != null) ...[
            IconButton(
              icon: Icon(Icons.switch_account, color: colors.textTertiary),
              tooltip: 'Switch profile (${sess.activePresenceSlug})',
              onPressed: () async {
                if (sess.donorState != DonorState.idle) return;
                final svc = PresenceService(
                  baseUrl: sess.apiUrl!,
                  bearerToken: KodamaConfig.bearerToken,
                );
                final profile = await Navigator.of(context).push<PresenceProfile>(
                  MaterialPageRoute(
                    builder: (_) => ProfileSelectorScreen(service: svc),
                  ),
                );
                if (profile != null && mounted) {
                  notifier.setPresenceSlug(profile.slug);
                }
              },
            ),
            IconButton(
              icon: Icon(Icons.folder_open, color: colors.textTertiary),
              tooltip: 'Knowledge Base',
              onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                builder: (_) => WikiHubScreen(
                  wikiService: WikiService(
                    baseUrl: sess.apiUrl!,
                    bearerToken: KodamaConfig.bearerToken,
                    presenceSlug: sess.activePresenceSlug,
                  ),
                ),
              )),
            ),
          ],
          IconButton(
            icon: Icon(
              _showLog ? Icons.bug_report : Icons.bug_report_outlined,
              color: _showLog ? colors.accent : colors.textTertiary,
            ),
            tooltip: _showLog ? 'Hide activity log' : 'Show activity log',
            onPressed: () => setState(() => _showLog = !_showLog),
          ),
          if (inSession)
            IconButton(
              icon: Icon(Icons.close, color: colors.textTertiary),
              tooltip: 'End session',
              onPressed: () => notifier.disconnect(),
            ),
        ],
      ),
      body: Padding(
        padding: const EdgeInsets.all(ASpacing.xl),
        child: Column(
          children: [
            Expanded(
              child: Center(
                child: _DonorStateIndicator(state: sess.donorState),
              ),
            ),
            if (inSession)
              _ConnectionStatusRow(
                agentJoined: sess.agentJoined,
                audioPacketsReceived: sess.audioPacketsReceived,
              ),
            if (sess.errorMessage != null && !showManualEntry)
              _ErrorBanner(
                message: sess.errorMessage!,
                onDismiss: () => notifier.clearError(),
              ),
            if (showManualEntry)
              _ManualHostEntry(
                controller: _hostController,
                onConnect: () {
                  notifier.connect(manualHost: _hostController.text.trim());
                },
                onDismiss: () => notifier.clearError(),
              ),
            if (kDebugMode && sess.donorState == DonorState.idle)
              _DebugBackendBar(
                backend: sess.selectedBackend,
                presenceSlug: sess.activePresenceSlug,
                onTap: () => _openBackendSelector(context),
              ),
            const SizedBox(height: ASpacing.xl),
            if (sess.donorState == DonorState.idle)
              _BeginButton(onTap: () => notifier.connect())
            else if (sess.donorState == DonorState.discovering ||
                sess.donorState == DonorState.connecting)
              _BeginButton(onTap: () {}, loading: true)
            else if (inSession)
              _SessionActiveFooter(
                state: sess.donorState,
                agentJoined: sess.agentJoined,
              ),
            const SizedBox(height: 12),
            if (sess.transcript.isNotEmpty) _TranscriptPanel(lines: sess.transcript),
            const SizedBox(height: 16),
            if (_showLog) _ActivityLogPanel(lines: sess.activityLog),
          ],
        ),
      ),
    );
  }
}

// ---- Widgets ---------------------------------------------------------------

class _DonorStateIndicator extends StatelessWidget {
  final DonorState state;
  const _DonorStateIndicator({required this.state});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    final (icon, label, sublabel, color) = switch (state) {
      DonorState.idle => (
          Icons.favorite_border,
          'Begin sharing your story',
          '',
          colors.textTertiary,
        ),
      DonorState.discovering => (
          Icons.wifi_find,
          'Looking for server…',
          'Searching local network',
          colors.warning,
        ),
      DonorState.connecting => (
          Icons.sync,
          'Connecting…',
          '',
          colors.warning,
        ),
      DonorState.listening => (
          Icons.hearing,
          'I\'m listening',
          'Just speak naturally',
          colors.accent,
        ),
      DonorState.thinking => (
          Icons.psychology,
          'Thinking…',
          '',
          colors.highlight,
        ),
      DonorState.deciding => (
          Icons.hearing_disabled,
          'Deciding whether to respond…',
          '',
          colors.warning,
        ),
      DonorState.heardButSilent => (
          Icons.mic_off,
          'Heard — staying quiet',
          'Ambient conversation',
          colors.textTertiary,
        ),
      DonorState.speaking => (
          Icons.volume_up,
          'Kodama is speaking',
          '',
          colors.accentMuted,
        ),
      DonorState.error => (
          Icons.error_outline,
          'Something went wrong',
          '',
          colors.error,
        ),
    };

    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(icon, size: 72, color: color),
        const SizedBox(height: 16),
        Text(
          label,
          style: context.aText.titleMedium?.copyWith(
            color: color,
            fontWeight: FontWeight.w300,
          ),
          textAlign: TextAlign.center,
        ),
        if (sublabel.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              sublabel,
              style: context.aText.bodySmall?.copyWith(
                color: colors.textTertiary,
              ),
              textAlign: TextAlign.center,
            ),
          ),
      ],
    );
  }
}

class _ErrorBanner extends StatelessWidget {
  final String message;
  final VoidCallback onDismiss;
  const _ErrorBanner({required this.message, required this.onDismiss});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Container(
      margin: const EdgeInsets.symmetric(vertical: 8),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
      decoration: BoxDecoration(
        color: colors.error.withValues(alpha: 0.15),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: colors.error.withValues(alpha: 0.4)),
      ),
      child: Row(
        children: [
          Icon(Icons.warning_amber_rounded, color: colors.error, size: 18),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              message,
              style: context.aText.bodySmall?.copyWith(color: colors.error),
            ),
          ),
          APressable(
            onTap: onDismiss,
            semanticLabel: 'Dismiss error',
            child: Icon(Icons.close, color: colors.error, size: 16),
          ),
        ],
      ),
    );
  }
}

class _ManualHostEntry extends StatelessWidget {
  final TextEditingController controller;
  final VoidCallback onConnect;
  final VoidCallback onDismiss;

  const _ManualHostEntry({
    required this.controller,
    required this.onConnect,
    required this.onDismiss,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Container(
      margin: const EdgeInsets.symmetric(vertical: 8),
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: colors.surface,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: colors.separator),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.wifi_off, color: colors.textTertiary, size: 16),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  'Server not found via Bonjour.\nEnter the host address manually:',
                  style: context.aText.bodySmall?.copyWith(
                    color: colors.textSecondary,
                  ),
                ),
              ),
              APressable(
                onTap: onDismiss,
                semanticLabel: 'Dismiss',
                child: Icon(Icons.close, color: colors.textTertiary, size: 16),
              ),
            ],
          ),
          const SizedBox(height: 12),
          TextField(
            controller: controller,
            style: context.aText.bodyMedium?.copyWith(color: colors.textPrimary),
            decoration: InputDecoration(
              hintText: '192.168.1.5',
              hintStyle: context.aText.bodyMedium?.copyWith(
                color: colors.textTertiary,
              ),
              contentPadding:
                  const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              enabledBorder: OutlineInputBorder(
                borderRadius: BorderRadius.circular(6),
                borderSide: BorderSide(color: colors.separator),
              ),
              focusedBorder: OutlineInputBorder(
                borderRadius: BorderRadius.circular(6),
                borderSide: BorderSide(color: colors.accent),
              ),
            ),
            keyboardType: TextInputType.url,
            onSubmitted: (_) => onConnect(),
          ),
          const SizedBox(height: 8),
          AButton(
            label: 'Connect',
            size: AButtonSize.medium,
            expanded: true,
            onPressed: onConnect,
          ),
        ],
      ),
    );
  }
}

/// Debug-only pre-flight control shown above the Begin button: lets the
/// developer see and change which backend + presence profile will be used
/// *before* starting the conversation. Compiled out of release builds by the
/// `kDebugMode` check at the call site.
class _DebugBackendBar extends StatelessWidget {
  final BackendProfile? backend;
  final String presenceSlug;
  final VoidCallback onTap;

  const _DebugBackendBar({
    required this.backend,
    required this.presenceSlug,
    required this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final backendName = backend?.name ?? 'Local network';

    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: APressable(
        onTap: onTap,
        pressedScale: 0.97,
        semanticLabel: 'Change backend and profile',
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
          decoration: BoxDecoration(
            color: colors.surface,
            borderRadius: BorderRadius.circular(20),
            border: Border.all(color: colors.separator),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(Icons.dns, size: 14, color: colors.textTertiary),
              const SizedBox(width: 6),
              Text(
                'Backend: $backendName · Profile: $presenceSlug',
                style: context.aText.labelMedium
                    ?.copyWith(color: colors.textSecondary),
              ),
              const SizedBox(width: 4),
              Icon(Icons.edit, size: 12, color: colors.textTertiary),
            ],
          ),
        ),
      ),
    );
  }
}

class _BeginButton extends StatelessWidget {
  final VoidCallback onTap;
  final bool loading;
  const _BeginButton({required this.onTap, this.loading = false});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;

    return APressable(
      onTap: onTap,
      loading: loading,
      semanticLabel: 'Begin sharing your story',
      child: DecoratedBox(
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: colors.accent,
          boxShadow: effects.accentGlow,
        ),
        child: SizedBox(
          width: 140,
          height: 140,
          child: Center(
            child: Text(
              'Begin',
              style: context.aText.titleMedium?.copyWith(
                color: colors.textOnAccent,
                fontWeight: FontWeight.w500,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// A non-interactive status indicator shown once a session is active.
///
/// This is intentionally NOT a button: the mic is always open while the session
/// runs and server-side VAD decides when you start/stop talking. There is
/// nothing to tap here — it just reflects whether the mic is currently capturing
/// (listening) or muted (while Kodama is thinking/speaking).
class _SessionActiveFooter extends StatelessWidget {
  final DonorState state;
  final bool agentJoined;
  const _SessionActiveFooter({required this.state, required this.agentJoined});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final active = state == DonorState.listening;

    final String hint;
    if (!agentJoined) {
      hint = 'Waiting for Kodama to join…';
    } else {
      hint = switch (state) {
        DonorState.listening => 'Mic is on — just speak naturally',
        DonorState.thinking => 'Mic paused while Kodama thinks',
        DonorState.deciding => 'Deciding whether to respond…',
        DonorState.heardButSilent => 'Heard — staying quiet',
        DonorState.speaking => 'Mic paused while Kodama speaks',
        DonorState.connecting => 'Connecting…',
        _ => '',
      };
    }

    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        AnimatedContainer(
          duration: const Duration(milliseconds: 300),
          width: active ? 72 : 64,
          height: active ? 72 : 64,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: active
                ? colors.accent.withValues(alpha: 0.6)
                : colors.textTertiary,
          ),
          child: Icon(
            active ? Icons.mic : Icons.mic_off,
            size: 32,
            color: active
                ? colors.textOnAccent
                : colors.textOnAccent.withValues(alpha: 0.5),
          ),
        ),
        const SizedBox(height: 8),
        Text(
          hint,
          style: context.aText.bodySmall?.copyWith(color: colors.textSecondary),
        ),
        Text(
          '(status only — nothing to tap)',
          style: context.aText.labelSmall?.copyWith(color: colors.textTertiary),
        ),
      ],
    );
  }
}

/// Compact row of live connection signals so it is obvious whether the round
/// trip is actually working: whether the agent joined, and how many TTS audio
/// packets have come back.
class _ConnectionStatusRow extends StatelessWidget {
  final bool agentJoined;
  final int audioPacketsReceived;

  const _ConnectionStatusRow({
    required this.agentJoined,
    required this.audioPacketsReceived,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Padding(
      padding: const EdgeInsets.only(bottom: 4),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          _StatusChip(
            icon: agentJoined ? Icons.check_circle : Icons.hourglass_empty,
            label: agentJoined ? 'Kodama connected' : 'Waiting for Kodama',
            color: agentJoined ? colors.success : colors.warning,
          ),
          const SizedBox(width: 8),
          _StatusChip(
            icon: Icons.volume_up,
            label: 'Replies: $audioPacketsReceived',
            color: audioPacketsReceived > 0 ? colors.accent : colors.textTertiary,
          ),
        ],
      ),
    );
  }
}

class _StatusChip extends StatelessWidget {
  final IconData icon;
  final String label;
  final Color color;

  const _StatusChip({
    required this.icon,
    required this.label,
    required this.color,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        color: colors.surface,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: color.withValues(alpha: 0.4)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 14, color: color),
          const SizedBox(width: 6),
          Text(
            label,
            style: context.aText.labelMedium?.copyWith(color: color),
          ),
        ],
      ),
    );
  }
}

/// Scrollable, auto-pinned-to-bottom conversation transcript: what was said,
/// by whom, as reported by the backend's "transcript" data-channel messages.
/// This is the human-readable counterpart to the diagnostic activity log below.
class _TranscriptPanel extends StatelessWidget {
  final List<TranscriptLine> lines;

  const _TranscriptPanel({required this.lines});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Container(
      height: 180,
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
      decoration: BoxDecoration(
        color: colors.surface,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: colors.separator),
      ),
      child: ListView.builder(
        reverse: true,
        itemCount: lines.length,
        itemBuilder: (_, i) {
          final line = lines[lines.length - 1 - i];
          final isUser = line.role == 'user';
          return Padding(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: Align(
              alignment: isUser ? Alignment.centerRight : Alignment.centerLeft,
              child: Container(
                constraints: BoxConstraints(
                  maxWidth: MediaQuery.of(context).size.width * 0.75,
                ),
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                decoration: BoxDecoration(
                  color: isUser
                      ? colors.accent.withValues(alpha: 0.15)
                      : colors.overlay,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: Column(
                  crossAxisAlignment:
                      isUser ? CrossAxisAlignment.end : CrossAxisAlignment.start,
                  children: [
                    Text(
                      isUser ? 'You' : 'Kodama',
                      style: context.aText.labelSmall?.copyWith(
                        color: colors.textTertiary,
                      ),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      line.text,
                      style: context.aText.bodySmall?.copyWith(
                        color: colors.textPrimary,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

/// Scrollable, auto-pinned-to-bottom activity log surfaced directly in the app
/// so issues are visible without attaching a `flutter run` console.
class _ActivityLogPanel extends StatelessWidget {
  final List<LogLine> lines;

  const _ActivityLogPanel({required this.lines});

  String _fmt(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}:${t.second.toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final mono = context.aText.bodySmall?.copyWith(
      color: colors.textSecondary,
      fontFamily: 'monospace',
      height: 1.3,
    );

    return Container(
      height: 150,
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
      decoration: BoxDecoration(
        color: colors.overlay,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: colors.separator),
      ),
      child: lines.isEmpty
          ? Center(
              child: Text(
                'Activity log — events will appear here',
                style: context.aText.bodySmall?.copyWith(
                  color: colors.textTertiary,
                ),
              ),
            )
          : ListView.builder(
              reverse: true,
              itemCount: lines.length,
              itemBuilder: (_, i) {
                final line = lines[lines.length - 1 - i];
                return Padding(
                  padding: const EdgeInsets.symmetric(vertical: 1),
                  child: Text('${_fmt(line.time)}  ${line.message}', style: mono),
                );
              },
            ),
    );
  }
}
