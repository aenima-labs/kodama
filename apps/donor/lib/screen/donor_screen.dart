import 'dart:async';
import 'dart:convert';
import 'dart:developer' as developer;

import 'wiki/wiki_hub_screen.dart';
import 'presence_chooser_screen.dart';
import 'debug/debug_drawer.dart';
import 'lock_screen.dart';
import 'onboarding/onboarding_status_screen.dart';
import 'onboarding/ask_form_screen.dart';
import '../service/activity_log.dart';
import '../service/wiki_service.dart';
import '../service/presence_service.dart';
import '../service/backend_profile_service.dart';
import '../service/listen_mode_service.dart';
import '../service/presence_style_service.dart';
import '../service/onboarding_service.dart';
import '../ui/hold_gesture.dart';
import '../ui/listen_button.dart';
import '../ui/motion.dart';
import '../ui/presence/presence_mood.dart';
import '../ui/presence/presence_visual.dart';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:audioplayers/audioplayers.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart' hide ConnectionState;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_permissions/kodama_permissions.dart';
import 'package:livekit_client/livekit_client.dart';

import '../generated/config.dart';
import '../service/api_service.dart';
import '../service/backend_discovery.dart';
import '../service/session_token_store.dart';
import '../service/tts_playback.dart';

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
  interrupted,
  error,
}

class DonorSessionState {
  final DonorState donorState;
  final String? errorMessage;

  /// True when the current error requires the user to grant microphone
  /// access in the OS Settings app (permanently denied or restricted).
  final bool showOpenSettings;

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

  /// The currently selected presence slug. Empty until the chooser commits
  /// a person — there is no `donor-elias` fallback for the unlock gate.
  final String activePresenceSlug;

  /// Display name for the lock-screen identity cluster.
  final String activePresenceName;

  /// Latest onboarding.progress payload (null until the first message).
  final OnboardingProgress? onboardingProgress;

  /// The backend to connect to (null until the store has finished its initial
  /// async load, at which point it is always set — see
  /// [DonorNotifier.restoreSession]). A `local` backend falls through to mDNS
  /// discovery; a `fixed` one is used directly.
  final BackendProfile? selectedBackend;

  /// False until [DonorNotifier.restoreSession] finishes, so the first
  /// frame does not flash the chooser in front of a saved presence.
  final bool sessionReady;

  bool get hasPresence => activePresenceSlug.isNotEmpty;

  const DonorSessionState({
    this.donorState = DonorState.idle,
    this.errorMessage,
    this.showOpenSettings = false,
    this.agentJoined = false,
    this.audioPacketsReceived = 0,
    this.amplitude = 0,
    this.activityLog = const [],
    this.transcript = const [],
    this.apiUrl,
    this.activePresenceSlug = '',
    this.activePresenceName = '',
    this.onboardingProgress,
    this.selectedBackend,
    this.sessionReady = false,
  });

  DonorSessionState copyWith({
    DonorState? donorState,
    String? errorMessage,
    bool? showOpenSettings,
    bool? agentJoined,
    int? audioPacketsReceived,
    double? amplitude,
    List<LogLine>? activityLog,
    List<TranscriptLine>? transcript,
    String? apiUrl,
    String? activePresenceSlug,
    String? activePresenceName,
    OnboardingProgress? onboardingProgress,
    BackendProfile? selectedBackend,
    bool? sessionReady,
  }) =>
      DonorSessionState(
        donorState: donorState ?? this.donorState,
        errorMessage: errorMessage,
        showOpenSettings: showOpenSettings ?? this.showOpenSettings,
        agentJoined: agentJoined ?? this.agentJoined,
        audioPacketsReceived: audioPacketsReceived ?? this.audioPacketsReceived,
        amplitude: amplitude ?? this.amplitude,
        activityLog: activityLog ?? this.activityLog,
        transcript: transcript ?? this.transcript,
        apiUrl: apiUrl ?? this.apiUrl,
        activePresenceSlug: activePresenceSlug ?? this.activePresenceSlug,
        activePresenceName: activePresenceName ?? this.activePresenceName,
        onboardingProgress: onboardingProgress ?? this.onboardingProgress,
        selectedBackend: selectedBackend ?? this.selectedBackend,
        sessionReady: sessionReady ?? this.sessionReady,
      );
}

// ---- Notifier -------------------------------------------------------------

class DonorNotifier extends Notifier<DonorSessionState> {
  Room? _room;
  EventsListener<RoomEvent>? _roomListener;
  AudioPlayer _player = AudioPlayer();
  bool _audioContextSet = false;

  /// Bumped on every pause/resume so an in-flight mute cannot overwrite a
  /// resume that already started (the OS can bounce inactive→resumed quickly).
  int _interruptGen = 0;

  /// Set when LiveKit reports a hard disconnect so [onResumed] can reconnect
  /// instead of unmuting a dead room.
  bool _roomDropped = false;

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

  /// True while the session-screen hold/tap gate is down. Republished as
  /// listen start after the agent joins so a press that beat the worker is
  /// not lost when listen.mode finally arrives.
  bool _listenGateArmed = false;

  static const _maxLogLines = 200;

  @override
  DonorSessionState build() => const DonorSessionState();

  /// Restores persisted session choices on startup: the selected house and
  /// the last presence woken on it. A missing presence does **not** fall
  /// back to `donor-elias` — the chooser runs first.
  ///
  /// Called once from the screen's `initState`, in every build mode, so both
  /// choices survive restarts on release/TestFlight builds too.
  Future<void> restoreSession() async {
    final backend = await _backendStore.selected();
    final last = await _backendStore.lastPresence(backend.id);
    final apiUrl = (last != null && backend.kind == BackendKind.fixed)
        ? backend.baseUrl
        : null;
    state = state.copyWith(
      selectedBackend: backend,
      activePresenceSlug: last?.slug ?? '',
      activePresenceName: last?.visibleName ?? '',
      apiUrl: apiUrl,
      sessionReady: true,
    );
    if (last != null) {
      unawaited(_refreshPresenceName(backend, last.slug));
    }
  }

  /// Best-effort display-name refresh. Never blocks the lock.
  Future<void> _refreshPresenceName(BackendProfile backend, String slug) async {
    final url = backend.kind == BackendKind.fixed
        ? backend.baseUrl
        : state.apiUrl;
    if (url == null || url.isEmpty) return;
    try {
      final list = await PresenceService(
        baseUrl: url,
        bearerToken: resolvedBearerToken(
          backend,
          ref.read(sessionTokenProvider),
        ),
      ).list();
      PresenceProfile? match;
      for (final p in list) {
        if (p.slug == slug) {
          match = p;
          break;
        }
      }
      if (match == null || match.displayName.isEmpty) return;
      if (match.displayName == state.activePresenceName) return;
      await _backendStore.setLastPresence(
        backend.id,
        LastPresence(slug: slug, displayName: match.displayName),
      );
      if (state.activePresenceSlug == slug) {
        state = state.copyWith(activePresenceName: match.displayName);
      }
    } catch (_) {}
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
      showOpenSettings: false,
      agentJoined: false,
      audioPacketsReceived: 0,
    );
    try {
      _log('Unlock gesture completed — requesting microphone permission.');
      final micStatus = await const MicrophonePermission().request();
      if (!micStatus.isGranted) {
        _log('Microphone permission denied (${micStatus.name}).');
        state = state.copyWith(
          donorState: DonorState.error,
          errorMessage: micStatus.userMessage,
          showOpenSettings: micStatus.needsSettings,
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
      String bearerToken = resolvedBearerToken(
        state.selectedBackend,
        ref.read(sessionTokenProvider),
      );

      if (fixedBackend != null) {
        _log('Using selected backend: ${fixedBackend.name} (${fixedBackend.baseUrl})');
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
          endpoints = await ensureConnectableEndpoints(
            _knownEndpoints!,
            onLog: _log,
          );
          if (endpoints != null) {
            _log('Reusing already-discovered backend: ${endpoints.apiUrl}');
          }
        }
        endpoints ??=
            await discoverBackend(manualHost: overrideHost, onLog: _log);

        if (endpoints == null) {
          _log('Discovery failed — no backend found.');
          state = state.copyWith(
            donorState: DonorState.error,
            errorMessage: 'Could not find the Kodama server on this network.',
            showOpenSettings: false,
          );
          return;
        }
        _knownEndpoints = endpoints;
      }

      _log('Backend resolved: api=${endpoints.apiUrl}');
      state = state.copyWith(apiUrl: endpoints.apiUrl);

      state = state.copyWith(donorState: DonorState.connecting);
      await _configureAudioSession();

      // Model settings (STT/Reasoning/TTS/VAD, plus the memorizer)
      // are resolved entirely server-side from the profile's persisted
      // settings — see model_settings_screen.dart and
      // provider.ProfileSettings on the backend — so nothing is sent here.
      _log('Creating session on ${fixedBackend?.id ?? localBackendId} '
          'as ${state.activePresenceSlug} '
          '(token length ${bearerToken.length})…');
      if (state.activePresenceSlug.isEmpty) {
        throw Exception('Choose who to wake before unlocking.');
      }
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
      _roomDropped = false;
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
      if (state.agentJoined) {
        await _syncListenGate();
      }
      _log('Ready — listening.');
    } catch (e) {
      _log('Connection error: $e');
      if (e.toString().contains('Failed host lookup')) {
        _knownEndpoints = null;
      }
      state = state.copyWith(
        donorState: DonorState.error,
        errorMessage: e.toString(),
        showOpenSettings: false,
      );
    }
  }

  void _attachRoomListeners(EventsListener<RoomEvent> listener) {
    listener
      ..on<DataReceivedEvent>((event) {
        if (event.topic == 'kodama.session') return;
        _log('Data received (topic=${event.topic ?? '-'}, ${event.data.length} bytes).');
        _handleDataMessage(event.data, event.topic);
      })
      ..on<ParticipantConnectedEvent>((event) {
        _log('Agent joined room: ${event.participant.identity}');
        state = state.copyWith(agentJoined: true);
        // listen.mode is a live data packet, not queued for late joiners.
        // The agent worker joins after building STT/TTS, so the connect-time
        // publish is usually lost; this is the one that actually gates VAD.
        unawaited(_syncListenGate());
      })
      ..on<ParticipantDisconnectedEvent>((event) {
        _log('Participant left: ${event.participant.identity}');
        state = state.copyWith(agentJoined: false, errorMessage: state.errorMessage);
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
        _roomDropped = false;
        if (state.donorState == DonorState.interrupted) {
          _publishSessionControl('session.pause');
        } else {
          _publishSessionControl('session.resume');
          unawaited(_syncListenGate());
        }
      })
      ..on<RoomDisconnectedEvent>((event) {
        _log('LiveKit disconnected (reason=${event.reason}).');
        _roomDropped = true;
      });
  }

  void clearError() {
    state = state.copyWith(
      donorState: DonorState.idle,
      errorMessage: null,
      showOpenSettings: false,
    );
  }

  /// Commit a house + presence pair from the chooser. This is the only path
  /// that makes [DonorSessionState.hasPresence] true.
  Future<void> applySelection(BackendSelection selection) async {
    if (state.donorState != DonorState.idle) return;
    final backend = selection.backend;
    final person = selection.profile;
    await _backendStore.setSelectedId(backend.id);
    await _backendStore.setLastPresence(
      backend.id,
      LastPresence(slug: person.slug, displayName: person.displayName),
    );
    // A newly-selected house invalidates endpoints from the previous one,
    // unless the chooser already discovered this house (local).
    _knownEndpoints = selection.endpoints;
    final apiUrl = selection.apiUrl ??
        (backend.kind == BackendKind.fixed ? backend.baseUrl : null);
    state = state.copyWith(
      selectedBackend: backend,
      activePresenceSlug: person.slug,
      activePresenceName:
          person.displayName.isNotEmpty ? person.displayName : person.slug,
      apiUrl: apiUrl,
      sessionReady: true,
    );
  }

  Future<void> disconnect() async {
    _log('Ending session…');
    await _teardownRoom();
    // Keep the activity log, presence slug, and backend selection so the next
    // unlock can reconnect quickly and the user can still read what happened.
    state = DonorSessionState(
      activityLog: state.activityLog,
      transcript: state.transcript,
      apiUrl: state.apiUrl,
      activePresenceSlug: state.activePresenceSlug,
      activePresenceName: state.activePresenceName,
      selectedBackend: state.selectedBackend,
      sessionReady: true,
    );
    _log('Session ended. Backend stays discovered for a quick reconnect.');
  }

  Future<void> _teardownRoom() async {
    _interruptGen++;
    _roomDropped = false;
    _listenGateArmed = false;
    try {
      await _room?.localParticipant?.setMicrophoneEnabled(false);
    } catch (_) {}
    await _roomListener?.dispose();
    _roomListener = null;
    try {
      await _room?.disconnect();
    } catch (_) {}
    _room = null;
    await _stopTtsPlayback();
  }

  /// Pause a live session because the OS took the audio session (incoming
  /// call, app switch, lock screen). No-op when idle/connecting/error or
  /// already paused.
  Future<void> onInterrupted() async {
    switch (state.donorState) {
      case DonorState.idle:
      case DonorState.discovering:
      case DonorState.connecting:
      case DonorState.error:
      case DonorState.interrupted:
        return;
      case DonorState.listening:
      case DonorState.thinking:
      case DonorState.deciding:
      case DonorState.heardButSilent:
      case DonorState.speaking:
        break;
    }
    final gen = ++_interruptGen;
    _log('Session interrupted — pausing mic and TTS.');
    state = state.copyWith(donorState: DonorState.interrupted);
    await _stopTtsPlayback();
    try {
      await _room?.localParticipant?.setMicrophoneEnabled(false);
    } catch (e) {
      _log('Failed to mute microphone: $e');
    }
    if (gen != _interruptGen) return;
    await _publishSessionControl('session.pause');
  }

  /// Restore mic, audio session, and TTS after [onInterrupted]. Reconnects
  /// the LiveKit session if the room or agent dropped during the call.
  Future<void> onResumed() async {
    if (state.donorState != DonorState.interrupted) return;
    final gen = ++_interruptGen;
    _log('Resuming after interruption.');
    await _configureAudioSession(force: true);
    await _recreatePlayer();
    if (gen != _interruptGen) return;

    final roomDead = _room == null ||
        _roomDropped ||
        _room!.connectionState != ConnectionState.connected ||
        !state.agentJoined;
    if (roomDead) {
      _log('Room or agent gone — reconnecting session.');
      await _teardownRoom();
      if (gen != _interruptGen) return;
      await connect();
      return;
    }

    await _publishSessionControl('session.resume');
    try {
      await _room?.localParticipant?.setMicrophoneEnabled(true);
    } catch (e) {
      _log('Failed to unmute microphone: $e');
    }
    if (gen != _interruptGen) return;
    state = state.copyWith(donorState: DonorState.listening);
    _log('Ready — listening.');
  }

  Future<void> _publishSessionControl(String type) async {
    try {
      await _room?.localParticipant?.publishData(
        utf8.encode(jsonEncode({'type': type})),
        reliable: true,
        topic: 'session',
      );
    } catch (e) {
      _log('Failed to publish $type: $e');
    }
  }

  Future<void> publishListenMode(ListenMode mode) async {
    if (_room == null) return;
    try {
      await _room!.localParticipant?.publishData(
        utf8.encode(jsonEncode({'type': 'listen.mode', 'mode': mode.wireMode})),
        reliable: true,
        topic: 'listen',
      );
      _log('Listen mode → ${mode.wireMode}.');
    } catch (e) {
      _log('Failed to publish listen.mode: $e');
    }
  }

  /// Push the current listen mode, then re-arm if the button is already down.
  Future<void> _syncListenGate() async {
    await publishListenMode(ref.read(listenModeProvider));
    if (_listenGateArmed) await sendListenStart();
  }

  Future<void> sendListenStart() async {
    _listenGateArmed = true;
    try {
      await _room?.localParticipant?.publishData(
        utf8.encode(jsonEncode({'type': 'listen', 'state': 'start'})),
        reliable: true,
        topic: 'listen',
      );
      _log('Listen start.');
    } catch (e) {
      _log('Failed to publish listen start: $e');
    }
  }

  Future<void> sendListenEnd() async {
    _listenGateArmed = false;
    try {
      await _room?.localParticipant?.publishData(
        utf8.encode(jsonEncode({'type': 'listen', 'state': 'end'})),
        reliable: true,
        topic: 'listen',
      );
      _log('Listen end.');
    } catch (e) {
      _log('Failed to publish listen end: $e');
    }
  }

  Future<void> _recreatePlayer() async {
    try {
      await _player.dispose();
    } catch (_) {}
    _player = AudioPlayer();
  }

  Future<void> _configureAudioSession({bool force = false}) async {
    if (_audioContextSet && !force) return;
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
        if (state.donorState == DonorState.interrupted) return;
        _handleTtsChunk(data);
        return;
      }

      final jsonStr = utf8.decode(data);
      final json = jsonDecode(jsonStr) as Map<String, dynamic>;
      final type = json['type'] as String?;
      if (shouldIgnoreDataMessage(topic: topic, type: type)) {
        return;
      }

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
          if (state.donorState == DonorState.interrupted) {
            _log('Agent state → $s (ignored while interrupted)');
            return;
          }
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
          final progress = OnboardingProgress.fromJson(json);
          _log(formatOnboardingProgressLog(json));
          state = state.copyWith(onboardingProgress: progress);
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
    if (state.donorState == DonorState.interrupted) return;
    try {
      await playWav(_player, wavBytes);
    } catch (e) {
      _log('TTS playback error: $e — recreating player.');
      await _configureAudioSession(force: true);
      await _recreatePlayer();
      try {
        await playWav(_player, wavBytes);
      } catch (e2) {
        _log('TTS playback error after recreate: $e2');
      }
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

/// Eval-harness events on topic `kodama.session`. The voice client does not
/// consume them; they must not log as "Unhandled data message type".
bool shouldIgnoreDataMessage({String? topic, String? type}) {
  if (topic == 'kodama.session') return true;
  const ignored = {
    'session.ready',
    'turn.started',
    'tool.called',
    'turn.completed',
    'turn.failed',
  };
  return type != null && ignored.contains(type);
}

/// Formats an `onboarding.progress` data-channel payload for the activity
/// log. Extracted so the wire shape can be unit-tested without a LiveKit
/// connection (see `test/state_model_test.dart`).
String formatOnboardingProgressLog(Map<String, dynamic> json) {
  final complete = json['complete'] == true;
  if (complete) return 'Onboarding — complete';
  final section = json['section'] as String? ?? '';
  final nodeId = json['node_id'] as String? ?? '';
  final ref = json['ref'] as String? ?? '';
  final answered = json['answered'];
  final total = json['total'];
  if (section.isEmpty && nodeId.isEmpty) {
    return 'Onboarding — in progress';
  }
  final loc = [
    if (section.isNotEmpty) section,
    if (nodeId.isNotEmpty) nodeId,
  ].join(' / ');
  final bits = <String>[if (loc.isNotEmpty) loc];
  if (ref.isNotEmpty) bits.add(ref);
  if (answered != null && total != null) bits.add('$answered/$total');
  return 'Onboarding — ${bits.join(' · ')}';
}

final donorProvider =
    NotifierProvider<DonorNotifier, DonorSessionState>(DonorNotifier.new);

// ---- Screen ---------------------------------------------------------------

/// Maps the notifier's [DonorState] onto the wordless [SessionMood] grammar.
/// [DonorState.idle] has no mood of its own — it is rendered as
/// [LockScreen] instead, one level up in [DonorScreen.build].
SessionMood _moodFor(
  DonorState state, {
  ListenMode listenMode = ListenMode.auto,
  bool listenArmed = false,
}) {
  if (listenMode.isManual && !listenArmed && state == DonorState.listening) {
    return SessionMood.idle;
  }
  return switch (state) {
    DonorState.idle => SessionMood.dormant,
    DonorState.discovering || DonorState.connecting => SessionMood.waking,
    DonorState.listening => SessionMood.listening,
    DonorState.thinking => SessionMood.thinking,
    DonorState.deciding => SessionMood.deciding,
    DonorState.heardButSilent => SessionMood.heardButSilent,
    DonorState.speaking => SessionMood.speaking,
    DonorState.interrupted => SessionMood.interrupted,
    DonorState.error => SessionMood.error,
  };
}

class DonorScreen extends ConsumerStatefulWidget {
  const DonorScreen({super.key});

  @override
  ConsumerState<DonorScreen> createState() => _DonorScreenState();
}

class _DonorScreenState extends ConsumerState<DonorScreen> {
  bool _listenArmed = false;
  AppLifecycleListener? _lifecycle;
  Timer? _interruptDebounce;

  static const _interruptDebounceDuration = Duration(milliseconds: 400);

  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(donorProvider.notifier).restoreSession());
    Future.microtask(() => ref.read(presenceStyleProvider.notifier).restore());
    Future.microtask(() => ref.read(listenModeProvider.notifier).restore());
    _lifecycle = AppLifecycleListener(onStateChange: _onLifecycle);
  }

  void _onLifecycle(AppLifecycleState state) {
    switch (state) {
      case AppLifecycleState.inactive:
      case AppLifecycleState.hidden:
      case AppLifecycleState.paused:
        _interruptDebounce?.cancel();
        _interruptDebounce = Timer(_interruptDebounceDuration, () {
          ref.read(donorProvider.notifier).onInterrupted();
        });
      case AppLifecycleState.resumed:
        _interruptDebounce?.cancel();
        ref.read(donorProvider.notifier).onResumed();
      default:
        break;
    }
  }

  @override
  void dispose() {
    _interruptDebounce?.cancel();
    _lifecycle?.dispose();
    super.dispose();
  }

  Future<void> _openChooser(BuildContext context) async {
    final notifier = ref.read(donorProvider.notifier);
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => PresenceChooserScreen(
          allowDismiss: true,
          onSelected: (selection) {
            Navigator.of(context).pop();
            notifier.applySelection(selection);
          },
        ),
      ),
    );
  }

  Future<void> _openDebugDrawer(BuildContext context, DonorSessionState sess) async {
    final fixedBaseUrl = sess.selectedBackend?.kind == BackendKind.fixed
        ? sess.selectedBackend!.baseUrl
        : null;
    await openDebugDrawer(
      context,
      modelOptionsBaseUrl: sess.apiUrl ?? fixedBaseUrl,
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
          bearerToken: resolvedBearerToken(sess.selectedBackend, ref.read(sessionTokenProvider)),
          presenceSlug: sess.activePresenceSlug,
        ),
      ),
    ));
  }

  OnboardingService? _onboardingService(DonorSessionState sess) {
    if (sess.apiUrl == null || !sess.hasPresence) return null;
    return OnboardingService(
      baseUrl: sess.apiUrl!,
      bearerToken: resolvedBearerToken(
          sess.selectedBackend, ref.read(sessionTokenProvider)),
      presenceSlug: sess.activePresenceSlug,
    );
  }

  /// Opens the self-portrait task list. Pushed as a route on top of the
  /// current screen so a live LiveKit session (owned by [DonorNotifier])
  /// stays connected underneath.
  Future<void> _openOnboarding(BuildContext context, DonorSessionState sess) async {
    final service = _onboardingService(sess);
    if (service == null) return;
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => Consumer(
        builder: (context, ref, _) {
          final live = ref.watch(donorProvider).onboardingProgress;
          return OnboardingStatusScreen(
            service: service,
            liveProgress: live,
          );
        },
      ),
    ));
  }

  Future<void> _openAskForm(BuildContext context, DonorSessionState sess) async {
    final service = _onboardingService(sess);
    if (service == null) return;
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => AskFormScreen(service: service),
    ));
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

    if (sess.apiUrl != null && sess.hasPresence) {
      buttons.add(IconButton(
        icon: Icon(Icons.portrait, color: iconColor),
        tooltip: 'Self-portrait',
        onPressed: () => _openOnboarding(context, sess),
      ));
    }

    if (showLockOnly && sess.apiUrl != null && sess.hasPresence) {
      buttons.add(IconButton(
        icon: Icon(Icons.folder_open, color: iconColor),
        tooltip: 'Knowledge Base',
        onPressed: () => _openKnowledgeBase(context, sess),
      ));
    }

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
    final listenMode = ref.watch(listenModeProvider);

    ref.listen<ListenMode>(listenModeProvider, (prev, next) {
      notifier.publishListenMode(next);
      if (!next.isManual && _listenArmed) {
        setState(() => _listenArmed = false);
      }
    });
    ref.listen<DonorState>(donorProvider.select((s) => s.donorState), (prev, next) {
      if (next == DonorState.listening && prev != DonorState.listening) {
        notifier.publishListenMode(ref.read(listenModeProvider));
      }
      if (next == DonorState.idle || next == DonorState.error) {
        _listenArmed = false;
      }
    });

    if (sess.donorState == DonorState.idle) {
      if (!sess.sessionReady) {
        return const Scaffold(
          backgroundColor: KodamaColors.background,
          body: SizedBox.expand(),
        );
      }
      if (!sess.hasPresence) {
        return PresenceChooserScreen(
          onSelected: (selection) => notifier.applySelection(selection),
        );
      }
      return LockScreen(
        onUnlock: () => notifier.connect(),
        presenceName: sess.activePresenceName.isNotEmpty
            ? sess.activePresenceName
            : sess.activePresenceSlug,
        houseLabel: sess.selectedBackend?.houseLabel,
        onChangePresence: () => _openChooser(context),
        topRight: _cornerIcons(context, sess, showLockOnly: true),
      );
    }

    final mood = _moodFor(
      sess.donorState,
      listenMode: listenMode,
      listenArmed: _listenArmed,
    );
    final presenceStyle = ref.watch(presenceStyleProvider);
    final gatedAmplitude =
        listenMode.isManual && !_listenArmed ? 0.0 : sess.amplitude;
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
                  amplitude: gatedAmplitude,
                  errorTint: sess.donorState == DonorState.error,
                  holdProgress: progress,
                ),
              ),
            ),
            if (sess.donorState == DonorState.interrupted)
              Positioned.fill(
                child: IgnorePointer(
                  child: ColoredBox(
                    color: KodamaColors.background.withValues(alpha: 0.72),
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
            if (sess.showOpenSettings)
              Positioned(
                bottom: 24,
                left: 24,
                right: 24,
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      sess.errorMessage ??
                          'Microphone access is needed to continue.',
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        color: KodamaColors.mark.withValues(alpha: 0.8),
                      ),
                    ),
                    IconButton(
                      icon: Icon(
                        Icons.settings,
                        color: KodamaColors.mark.withValues(alpha: 0.7),
                      ),
                      tooltip: 'Open Settings',
                      onPressed: () =>
                          const MicrophonePermission().openSettings(),
                    ),
                  ],
                ),
              ),
            Positioned(
              top: 8,
              right: 8,
              child: _cornerIcons(context, sess),
            ),
            if (sess.onboardingProgress != null &&
                sess.onboardingProgress!.isAsk &&
                !sess.onboardingProgress!.complete)
              Positioned(
                top: 8,
                left: 8,
                right: 64,
                child: _AskFillCard(
                  progress: sess.onboardingProgress!,
                  onTap: () => _openAskForm(context, sess),
                ),
              ),
            if (listenMode.isManual &&
                sess.donorState != DonorState.idle &&
                sess.donorState != DonorState.discovering &&
                sess.donorState != DonorState.connecting &&
                sess.donorState != DonorState.error)
              Positioned(
                bottom: 28,
                left: 0,
                right: 0,
                child: Center(
                  child: ListenButton(
                    mode: listenMode,
                    armed: _listenArmed,
                    enabled: sess.donorState == DonorState.listening ||
                        sess.donorState == DonorState.speaking,
                    onStart: () {
                      setState(() => _listenArmed = true);
                      notifier.sendListenStart();
                    },
                    onEnd: () {
                      setState(() => _listenArmed = false);
                      notifier.sendListenEnd();
                    },
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _AskFillCard extends StatelessWidget {
  final OnboardingProgress progress;
  final VoidCallback onTap;

  const _AskFillCard({required this.progress, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final label = progress.nodeId.replaceAll('_', ' ');
    return Material(
      color: KodamaColors.mark.withValues(alpha: 0.12),
      borderRadius: BorderRadius.circular(12),
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(12),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          child: Row(
            children: [
              const Icon(Icons.edit_outlined, size: 18, color: KodamaColors.mark),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  'Fill this in — $label',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(color: KodamaColors.mark, fontSize: 13),
                ),
              ),
            ],
          ),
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
