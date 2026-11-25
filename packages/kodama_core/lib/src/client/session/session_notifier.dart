import 'dart:async';
import 'dart:convert';
import 'dart:developer' as developer;

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_permissions/kodama_permissions.dart';

import '../activity_log.dart';
import '../api_service.dart';
import '../app_foreground.dart';
import '../auth/session_token_store.dart';
import '../backend/backend_discovery.dart';
import '../backend/backend_profile.dart';
import '../data_messages.dart';
import '../identity.dart';
import '../listen_mode_service.dart';
import '../presence_service.dart';
import '../screen_awake.dart';
import '../tts/tts_chunk_assembler.dart';
import '../tts/tts_player.dart';
import '../tts/tts_queue.dart';
import '../voice_room.dart';
import '../voice_session_controller.dart';
import '../../config/kodama_config.dart';
import 'agent_state.dart';
import 'session_state.dart';

/// A connect failure whose message is already fit to show the user.
class SessionError implements Exception {
  const SessionError(this.message);
  final String message;

  @override
  String toString() => message;
}

/// A backend-to-app data-channel message the shared session does not handle
/// itself (`onboarding.progress`, `reveal.transcript_clip`, …). Apps listen
/// to [SessionNotifier.messages] for the ones they own.
class SessionMessage {
  const SessionMessage(this.type, this.json);
  final String type;
  final Map<String, dynamic> json;
}

/// The result of choosing a house and a presence in the chooser.
class BackendSelection {
  const BackendSelection({
    required this.backend,
    required this.profile,
    this.apiUrl,
    this.endpoints,
  });

  final BackendProfile backend;
  final PresenceProfile profile;
  final String? apiUrl;
  final BackendEndpoints? endpoints;
}

/// Creates the LiveKit room. Overridden in tests to avoid WebRTC.
final voiceRoomFactoryProvider = Provider<VoiceRoom Function()>(
  (ref) => LiveKitVoiceRoom.new,
);

/// Creates the TTS output. Overridden in tests to avoid the audio plugin.
final ttsPlayerFactoryProvider =
    Provider<TtsPlayer Function(void Function(String message) onLog)>(
      (ref) =>
          (onLog) => TtsPlayer(onLog: onLog),
    );

/// Asks for microphone access. Overridden in tests to avoid the OS dialog.
final microphonePermissionProvider = Provider<MicrophonePermission>(
  (ref) => const MicrophonePermission(),
);

/// The shared voice-session state machine for the donor and listener apps:
/// restore the saved house and presence, find the backend, create a session,
/// own the LiveKit room and the microphone, play TTS, and gate listening.
class SessionNotifier extends Notifier<SessionState> {
  /// Owns the room, the microphone, pause/resume and drop-reconnect. The
  /// agent state below follows its phase rather than driving the mic.
  late VoiceSessionController _voice;
  VoicePhase _lastPhase = VoicePhase.idle;

  /// Bumped by [connect]/[disconnect] so a superseded discovery stops
  /// writing its progress over the current state.
  int _connectGen = 0;

  /// Holds the screen on while the conversation can be heard.
  late ConversationAwake _awake;

  /// From the room's active speakers; cleared whenever the room is not live,
  /// since a gone room sends no "stopped".
  bool _userSpeaking = false;
  bool _agentAudible = false;

  late TtsPlayer _tts;
  late TtsQueue _ttsQueue;
  final _ttsChunks = TtsChunkAssembler();

  /// Endpoints discovered earlier in this app run. Re-used on reconnect so we
  /// skip the mDNS/health-check round trip once the backend has been found.
  BackendEndpoints? _knownEndpoints;

  final _backendStore = const BackendProfileStore();

  final _messages = StreamController<SessionMessage>.broadcast();
  final _roomReady = StreamController<void>.broadcast();

  static const _maxLogLines = 200;

  /// Messages this notifier does not handle itself.
  Stream<SessionMessage> get messages => _messages.stream;

  /// Fires each time the room is up and the agent can receive state (after
  /// the agent joins, and after a transport reconnect). Apps replay any
  /// cached focus here.
  Stream<void> get roomReady => _roomReady.stream;

  bool get hasRoom => _voice.hasRoom;

  bool get _isDonor => KodamaConfig.current.role == KodamaRole.donor;

  String get _tag => KodamaConfig.current.role.wire;

  @override
  SessionState build() {
    // Guarded: stop() in onDispose still reports back synchronously.
    var disposed = false;
    _tts = ref.read(ttsPlayerFactoryProvider)(_log);
    _ttsQueue = TtsQueue(_tts.playToEnd, onLog: _log);
    _voice = VoiceSessionController(
      roomFactory: ref.read(voiceRoomFactoryProvider),
      foreground: ref.read(appForegroundProvider),
      onLog: (message) {
        if (!disposed) _log(message);
      },
      onChanged: () {
        if (!disposed) _onVoiceChanged();
      },
      onRoomEvent: (event) {
        if (!disposed) _onRoomEvent(event);
      },
    );
    _awake = ConversationAwake(
      audible: _conversationAudible,
      apply: ref.read(screenAwakeProvider),
      onLog: (message) {
        if (!disposed) _log(message);
      },
    );
    ref.listen<bool>(
      appForegroundProvider,
      (_, fg) => _voice.setForeground(fg),
    );
    ref.onDispose(() {
      disposed = true;
      _awake.dispose();
      unawaited(_voice.stop());
      unawaited(_tts.dispose());
      unawaited(_messages.close());
      unawaited(_roomReady.close());
    });
    return const SessionState();
  }

  // ---- Persisted choices ----------------------------------------------------

  /// Restores persisted session choices on startup: the selected house and
  /// the last presence on it. A missing presence does **not** fall back to
  /// `donor-elias` — the chooser runs first.
  ///
  /// Called once from the app's first screen, in every build mode, so both
  /// choices survive restarts on release/TestFlight builds too.
  Future<void> restoreSession() async {
    final backend = await _backendStore.selected();
    final last = await _backendStore.lastPresence(backend.id);
    final apiUrl = (last != null && backend.kind == BackendKind.fixed)
        ? backend.baseUrl
        : null;
    state = state.copyWith(
      selectedBackend: backend,
      presenceSlug: last?.slug ?? '',
      presenceName: last?.visibleName ?? '',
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
      if (match.displayName == state.presenceName) return;
      await _backendStore.setLastPresence(
        backend.id,
        LastPresence(slug: slug, displayName: match.displayName),
      );
      if (state.presenceSlug == slug) {
        state = state.copyWith(presenceName: match.displayName);
      }
    } catch (_) {}
  }

  /// Commit a house + presence pair from the chooser. This is the only path
  /// that makes [SessionState.hasPresence] true.
  Future<void> applySelection(BackendSelection selection) async {
    if (state.agentState != AgentState.idle) return;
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
    final apiUrl =
        selection.apiUrl ??
        (backend.kind == BackendKind.fixed ? backend.baseUrl : null);
    state = state.copyWith(
      selectedBackend: backend,
      presenceSlug: person.slug,
      presenceName: person.displayName.isNotEmpty
          ? person.displayName
          : person.slug,
      apiUrl: apiUrl,
      sessionReady: true,
    );
  }

  // ---- Logging --------------------------------------------------------------

  /// Append a line to the activity log. For app-specific handlers of
  /// [messages].
  void log(String message) => _log(message);

  /// Append a timestamped line to the activity log, mirror it to the dev
  /// console (`flutter run` / DevTools), and preserve the current error.
  void _log(String message) {
    developer.log(message, name: _tag);
    debugPrint('[$_tag] $message');
    final next = [...state.activityLog, LogLine(DateTime.now(), message)];
    if (next.length > _maxLogLines) {
      next.removeRange(0, next.length - _maxLogLines);
    }
    state = state.copyWith(activityLog: next, errorMessage: state.errorMessage);
  }

  /// Append a line to the conversation transcript (separate from the
  /// diagnostic activity log).
  void _logTranscript(String role, String text) {
    final next = [
      ...state.transcript,
      TranscriptLine(DateTime.now(), role, text),
    ];
    if (next.length > _maxLogLines) {
      next.removeRange(0, next.length - _maxLogLines);
    }
    state = state.copyWith(transcript: next, errorMessage: state.errorMessage);
  }

  // ---- Connect --------------------------------------------------------------

  Future<void> connect({String? manualHost}) async {
    state = state.copyWith(
      agentState: AgentState.discovering,
      errorMessage: null,
      showOpenSettings: false,
      agentJoined: false,
      audioPacketsReceived: 0,
    );
    try {
      _log('Requesting microphone permission.');
      final micStatus = await ref.read(microphonePermissionProvider).request();
      if (!micStatus.isGranted) {
        _log('Microphone permission denied (${micStatus.name}).');
        state = state.copyWith(
          agentState: AgentState.error,
          errorMessage: micStatus.userMessage,
          showOpenSettings: micStatus.needsSettings,
        );
        return;
      }
      _log('Microphone permission granted.');
    } catch (e) {
      _log('Microphone permission error: $e');
      state = state.copyWith(
        agentState: AgentState.error,
        errorMessage: e.toString(),
        showOpenSettings: false,
      );
      return;
    }
    final gen = ++_connectGen;
    await _voice.start(
      ({required reconnect}) => _prepareSession(
        gen,
        manualHost: reconnect ? null : manualHost,
        quiet: reconnect,
      ),
    );
  }

  /// Discovers the backend and creates a session on it. Runs for the first
  /// connect and again, quietly, for each reconnect after a drop.
  Future<VoiceCredentials> _prepareSession(
    int gen, {
    String? manualHost,
    required bool quiet,
  }) async {
    void ensureCurrent() {
      if (gen != _connectGen) throw const SessionError('Session ended.');
    }

    ensureCurrent();
    state = state.copyWith(agentState: AgentState.discovering);
    // A selected fixed backend (e.g. a GCP Cloud Run URL) skips
    // mDNS/manual-host discovery entirely.
    final fixedBackend = state.selectedBackend?.kind == BackendKind.fixed
        ? state.selectedBackend
        : null;

    BackendEndpoints? endpoints;
    final bearerToken = resolvedBearerToken(
      state.selectedBackend,
      ref.read(sessionTokenProvider),
    );

    if (fixedBackend != null) {
      _log(
        'Using selected backend: ${fixedBackend.name} (${fixedBackend.baseUrl})',
      );
      // livekitUrl is unknown ahead of time for hosted backends — the
      // session response below carries the authoritative LiveKit URL
      // (e.g. LiveKit Cloud), so this is only a placeholder.
      endpoints = BackendEndpoints(
        apiUrl: fixedBackend.baseUrl,
        livekitUrl: '',
      );
    } else {
      // Resolve host via Bonjour, cache, or manual override.
      final configured = KodamaConfig.current.manualHostOverride;
      final overrideHost = (manualHost != null && manualHost.isNotEmpty)
          ? manualHost
          : configured.isNotEmpty
          ? configured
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
      endpoints ??= await discoverBackend(
        manualHost: overrideHost,
        onLog: _log,
      );

      if (endpoints == null) {
        _log('Discovery failed — no backend found.');
        throw const SessionError(
          'Could not find the Kodama server on this network.',
        );
      }
      _knownEndpoints = endpoints;
    }

    ensureCurrent();
    _log('Backend resolved: api=${endpoints.apiUrl}');
    state = state.copyWith(
      apiUrl: endpoints.apiUrl,
      agentState: AgentState.connecting,
    );
    await _tts.configureAudioSession();

    // Model settings (STT/Reasoning/TTS/VAD, plus the memorizer) are resolved
    // entirely server-side from the profile's persisted settings, so nothing
    // is sent here.
    _log(
      'Creating session on ${fixedBackend?.id ?? localBackendId} '
      'as ${state.presenceSlug} '
      '(token length ${bearerToken.length})…',
    );
    if (state.presenceSlug.isEmpty) {
      throw Exception(
        _isDonor
            ? 'Choose who to wake before unlocking.'
            : 'Choose who to visit before connecting.',
      );
    }
    if (bearerToken.isEmpty) {
      throw Exception(
        'No bearer token configured for this backend. '
        'GCP profiles need their token baked in at build time.',
      );
    }
    late final SessionResponse session;
    try {
      session = await ApiService.createSession(
        baseUrl: endpoints.apiUrl,
        bearerToken: bearerToken,
        identity: await getListenerIdentity(),
        presenceSlug: state.presenceSlug,
        quiet: quiet,
      );
    } catch (e) {
      // A paired browser whose token was rejected goes back to login.
      if (e.toString().contains('401')) {
        await ref.read(sessionTokenProvider.notifier).signOut();
      }
      rethrow;
    }
    _log('Session created: ${session.sessionId}');

    // For a fixed/hosted backend there is no local-network LiveKit endpoint
    // to discover — use the server-provided URL (e.g. LiveKit Cloud). For
    // local discovery, the discovered URL is used instead because Docker
    // returns a localhost URL that's unreachable from a device.
    final livekitUrl = fixedBackend != null
        ? session.livekitUrl
        : endpoints.livekitUrl;
    _log('Connecting to LiveKit at $livekitUrl…');
    return VoiceCredentials(url: livekitUrl, token: session.livekitToken);
  }

  // ---- Voice phase and room events -------------------------------------------

  /// Maps the voice session's phase onto [AgentState]. The phase is the
  /// source of truth for whether the user is heard; `agent.state` only
  /// refines it while live.
  void _onVoiceChanged() {
    if (_voice.agentPresent != state.agentJoined) {
      state = state.copyWith(
        agentJoined: _voice.agentPresent,
        errorMessage: state.errorMessage,
      );
    }
    final phase = _voice.phase;
    _awake.setActive(switch (phase) {
      VoicePhase.connecting ||
      VoicePhase.live ||
      VoicePhase.reconnecting => true,
      VoicePhase.idle || VoicePhase.paused || VoicePhase.error => false,
    });
    if (phase == _lastPhase) return;
    _lastPhase = phase;
    if (phase != VoicePhase.live) {
      _userSpeaking = false;
      _agentAudible = false;
    }
    switch (phase) {
      case VoicePhase.idle:
        break;
      case VoicePhase.connecting:
      case VoicePhase.reconnecting:
        if (state.agentState != AgentState.discovering) {
          state = state.copyWith(
            agentState: AgentState.connecting,
            errorMessage: state.errorMessage,
          );
        }
      case VoicePhase.live:
        state = state.copyWith(agentState: AgentState.listening);
        _log('Ready — listening.');
        unawaited(_syncListenGate());
      case VoicePhase.paused:
        _log('Session paused — microphone and TTS stopped.');
        state = state.copyWith(
          agentState: AgentState.interrupted,
          amplitude: 0,
          errorMessage: state.errorMessage,
        );
        unawaited(_stopTtsPlayback());
        // A held or toggled gate cannot survive leaving the app.
        if (state.listenArmed) {
          setListenArmed(false);
          unawaited(sendListenEnd());
        }
      case VoicePhase.error:
        final error = _voice.error;
        if (error.toString().contains('Failed host lookup')) {
          _knownEndpoints = null;
        }
        unawaited(_stopTtsPlayback());
        state = state.copyWith(
          agentState: AgentState.error,
          errorMessage: switch (error) {
            SessionError(:final message) => message,
            VoiceReconnectExhausted() =>
              _isDonor
                  ? 'Kodama left the session. Hold to end, then unlock to try again.'
                  : 'Kodama left the session. Tap to try again.',
            _ => error.toString(),
          },
          showOpenSettings: false,
          listenArmed: false,
        );
    }
  }

  void _onRoomEvent(VoiceRoomEvent event) {
    switch (event) {
      case VoiceDataReceived(:final data, :final topic):
        if (topic == 'kodama.session') return;
        _log('Data received (topic=${topic ?? '-'}, ${data.length} bytes).');
        _handleDataMessage(data, topic);
      case VoiceParticipantJoined(:final identity):
        _log('Agent joined room: $identity');
        // listen.mode is a live data packet, not queued for late joiners.
        // The agent worker joins after building STT/TTS, so the connect-time
        // publish is usually lost; this is the one that actually gates VAD.
        unawaited(_syncListenGate());
      case VoiceParticipantLeft(:final identity):
        _log('Participant left: $identity');
      case VoiceTrackSubscribed(:final identity, :final kind):
        _log('Track subscribed from $identity ($kind).');
      case VoiceAgentLevel(:final level):
        _agentAudible = level > 0;
        if (_agentAudible) _awake.heard();
        final gated = state.agentState == AgentState.speaking ? level : 0.0;
        if ((gated - state.amplitude).abs() < 0.001) return;
        state = state.copyWith(
          amplitude: gated,
          errorMessage: state.errorMessage,
        );
      case VoiceRoomReconnecting():
        _log('LiveKit reconnecting…');
      case VoiceRoomReconnected():
        _log('LiveKit reconnected.');
        if (_voice.phase == VoicePhase.live) unawaited(_syncListenGate());
      case VoiceUserSpeaking(:final speaking):
        _userSpeaking = speaking;
        if (speaking) _awake.heard();
      case VoiceRoomDropped() || VoiceMicLost():
        break;
    }
  }

  /// Whether either side is talking, or Kodama is working on a reply. The
  /// screen stays on while this has been true recently.
  bool _conversationAudible() =>
      _userSpeaking ||
      _agentAudible ||
      _ttsQueue.busy ||
      state.listenArmed ||
      switch (state.agentState) {
        AgentState.thinking ||
        AgentState.deciding ||
        AgentState.speaking => true,
        _ => false,
      };

  // ---- Lifecycle ------------------------------------------------------------

  void clearError() {
    unawaited(_voice.stop());
    state = state.copyWith(
      agentState: AgentState.idle,
      errorMessage: null,
      showOpenSettings: false,
    );
  }

  Future<void> disconnect() async {
    _connectGen++;
    _log('Ending session…');
    // Keep the activity log, presence, and backend selection so the next
    // connect can reuse them and the user can still read what happened.
    state = SessionState(
      activityLog: state.activityLog,
      transcript: state.transcript,
      apiUrl: state.apiUrl,
      presenceSlug: state.presenceSlug,
      presenceName: state.presenceName,
      selectedBackend: state.selectedBackend,
      sessionReady: true,
    );
    await _voice.stop();
    await _stopTtsPlayback();
    _log('Session ended. Backend stays discovered for a quick reconnect.');
  }

  // ---- Listen gate ------------------------------------------------------------

  /// Publish a data-channel message to the agent. No-op without a room.
  Future<void> publishData(String topic, Map<String, dynamic> payload) async {
    if (!_voice.hasRoom) return;
    try {
      await _voice.publish(topic, payload);
    } catch (e) {
      _log('Failed to publish $topic: $e');
    }
  }

  Future<void> publishListenMode(ListenMode mode) async {
    if (!_voice.hasRoom) return;
    try {
      await _voice.publish('listen', listenModeWireMessage(mode));
      _log('Listen mode → ${mode.wireMode}.');
    } catch (e) {
      _log('Failed to publish listen.mode: $e');
    }
  }

  /// Push the current listen mode, then re-arm if the button is already down.
  Future<void> _syncListenGate() async {
    await publishListenMode(ref.read(listenModeProvider));
    if (state.listenArmed) await sendListenStart();
    if (!_roomReady.isClosed) _roomReady.add(null);
  }

  /// Records whether the listen button is currently held/toggled on. The
  /// single armed flag: [_syncListenGate] republishes listen start from it
  /// after the agent joins, so a press that beat the worker is not lost.
  void setListenArmed(bool armed) {
    if (state.listenArmed == armed) return;
    state = state.copyWith(
      listenArmed: armed,
      errorMessage: state.errorMessage,
    );
  }

  Future<void> sendListenStart() async {
    try {
      await _voice.publish('listen', {'type': 'listen', 'state': 'start'});
      _log('Listen start.');
    } catch (e) {
      _log('Failed to publish listen start: $e');
    }
  }

  Future<void> sendListenEnd() async {
    try {
      await _voice.publish('listen', {'type': 'listen', 'state': 'end'});
      _log('Listen end.');
    } catch (e) {
      _log('Failed to publish listen end: $e');
    }
  }

  // ---- Data channel -------------------------------------------------------------

  void _handleDataMessage(List<int> data, String? topic) {
    try {
      if (topic == 'tts.audio') {
        if (_voice.phase != VoicePhase.live) return;
        _handleTtsChunk(data);
        return;
      }

      final json = jsonDecode(utf8.decode(data)) as Map<String, dynamic>;
      final type = json['type'] as String?;
      if (shouldIgnoreDataMessage(topic: topic, type: type)) return;

      switch (type) {
        case 'transcript':
          final role = json['role'] as String? ?? 'agent';
          final text = json['text'] as String? ?? '';
          if (text.isNotEmpty) {
            _log('${role == 'user' ? 'You' : 'Kodama'}: $text');
            _logTranscript(role, text);
            _awake.heard();
          }
        case 'agent.state':
          final s = json['state'] as String? ?? 'listening';
          // The agent says "listening" only after the reply's last chunk,
          // so a reply still in flight here lost a chunk on the way.
          if (s == 'listening' && _ttsChunks.inFlight) _playPartialTts();
          if (_voice.phase != VoicePhase.live) {
            _log('Agent state → $s (ignored while ${_voice.phase.name})');
            return;
          }
          _log('Agent state → $s');
          state = state.copyWith(
            agentState: parseAgentState(s),
            // Clear error when state transitions to a non-error state.
            errorMessage: null,
          );
        case 'agent.error':
          final msg = json['message'] as String? ?? 'An error occurred';
          // Activity only. A synthesis failure is not something Kodama said.
          _log('Agent error: $msg');
          state = state.copyWith(errorMessage: msg);
        case 'agent.notice':
          final msg = json['message'] as String? ?? '';
          if (msg.isNotEmpty) {
            _log(msg);
          }
        case 'settings.apply':
          final mode = listenModeFromSettingsApply(
            setting: json['setting'] as String?,
            value: json['value'] as String?,
          );
          if (mode == null) {
            _log('Settings apply ignored.');
          } else {
            _log('Settings apply → ${mode.label}.');
            unawaited(ref.read(listenModeProvider.notifier).select(mode));
          }
        case 'tts.stop':
          // The backend detected the user talking over Kodama (barge-in) and
          // wants us to stop immediately, instead of finishing a reply the
          // user has already interrupted.
          _log('Barge-in — stopping TTS playback.');
          unawaited(_stopTtsPlayback());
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
          if (type != null && _messages.hasListener) {
            _messages.add(SessionMessage(type, json));
          } else {
            _log('Unhandled data message type: $type');
          }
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
    _ttsQueue.clear();
    _ttsChunks.reset();
    await _tts.stop();
  }

  /// Queues a clip that lost a chunk, with that gap silent, when most of it
  /// arrived; see [TtsChunkAssembler.takePartial]. Called when the agent
  /// goes back to listening, and when the next clip of the turn starts
  /// while this one is still incomplete.
  void _playPartialTts() {
    final audio = _ttsChunks.takePartial();
    if (audio == null) {
      _log('TTS audio incomplete — dropped.');
      return;
    }
    _log('TTS audio incomplete (${audio.length} bytes) — playing with gaps.');
    if (_voice.phase == VoicePhase.live) {
      _ttsQueue.add(audio);
    }
  }

  /// Accumulates a chunked "tts.audio" data-channel message and queues the
  /// clip once all chunks have been received. Clips play in arrival order:
  /// a filler, then the reply sentence by sentence (see [TtsQueue]).
  void _handleTtsChunk(List<int> raw) {
    if (_ttsChunks.startsNewClip(raw)) _playPartialTts();
    final result = _ttsChunks.add(raw);
    switch (result.outcome) {
      case TtsChunkOutcome.tooShort:
        _log('TTS chunk too short (${raw.length} bytes) — ignoring.');
      case TtsChunkOutcome.started:
        _log('TTS stream start — total=${result.total} bytes.');
      case TtsChunkOutcome.outOfRange:
        _log('TTS chunk out of range (total=${result.total}) — resetting.');
      case TtsChunkOutcome.duplicate || TtsChunkOutcome.partial:
        break;
      case TtsChunkOutcome.complete:
        _log('TTS audio assembled (${result.total} bytes) — playing.');
        state = state.copyWith(
          audioPacketsReceived: state.audioPacketsReceived + 1,
          errorMessage: state.errorMessage,
        );
        if (_voice.phase == VoicePhase.live) {
          _ttsQueue.add(result.audio!);
        }
    }
  }
}

final sessionProvider = NotifierProvider<SessionNotifier, SessionState>(
  SessionNotifier.new,
);
