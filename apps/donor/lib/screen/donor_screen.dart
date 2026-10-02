import 'dart:async';
import 'dart:convert';
import 'dart:developer' as developer;

import 'package:audioplayers/audioplayers.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart' hide getListenerIdentity;
import 'package:kodama_core/ui.dart';
import 'package:kodama_permissions/kodama_permissions.dart';

import '../generated/config.dart';
import '../service/backend_discovery.dart';
import '../service/backend_profile_service.dart';
import '../service/identity.dart';
import '../service/memorome_service.dart';
import '../service/onboarding_service.dart';
import '../service/session_token_store.dart';
import '../service/tts_playback.dart';
import '../ui/donor_pane_shell.dart';
import '../ui/donor_paper.dart';
import 'presence_chooser_screen.dart';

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

  /// Live voice-energy level (0..1) of the speaking agent. Stays 0 in every
  /// other mood so the donor's microphone does not gust the dust.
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

  /// True while the listen button (hosted in `GlobalSessionOverlay`, so it
  /// can render above every route) is held/toggled on. Lives here rather
  /// than as screen-local state so the overlay and `DonorScreen` (which
  /// gates the presence visual's mood/amplitude on it) agree on one value.
  final bool listenArmed;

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
    this.listenArmed = false,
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
    bool? listenArmed,
  }) => DonorSessionState(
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
    listenArmed: listenArmed ?? this.listenArmed,
  );
}

// ---- Notifier -------------------------------------------------------------

class DonorNotifier extends Notifier<DonorSessionState> {
  /// Owns the room, the microphone, pause/resume and drop-reconnect. The
  /// donor state below follows its phase rather than driving the mic.
  late VoiceSessionController _voice;
  VoicePhase _lastPhase = VoicePhase.idle;

  /// Bumped by [connect]/[disconnect] so a superseded discovery stops
  /// writing its progress over the current state.
  int _connectGen = 0;

  AudioPlayer _player = AudioPlayer();
  bool _audioContextSet = false;

  // TTS chunk-reassembly state.
  // The backend splits each WAV blob into ≤15 KB "tts.audio" messages, each
  // prefixed with [uint32 offset BE][uint32 total BE].  We accumulate chunks
  // here and play the audio only when all bytes have arrived.
  Uint8List? _audioBuf;
  int _audioExpectedTotal = 0;
  int _audioReceived = 0;

  /// Offsets already copied into [_audioBuf]. A reliable-channel retransmission
  /// of the same chunk must not count twice: that marks the buffer complete
  /// while a later region is still zeros, which plays as a click or a burst
  /// of silence mid-word.
  final Set<int> _audioSeenOffsets = {};

  /// Endpoints discovered earlier in this app run. Re-used on reconnect so we
  /// skip the mDNS/health-check round trip (and the "Looking for server…"
  /// screen) once the backend has already been found.
  BackendEndpoints? _knownEndpoints;

  final _backendStore = const BackendProfileStore();

  /// Last self-portrait item the form reported, replayed when the room or
  /// agent appears so idle nudges stay suppressed after a race or reconnect.
  final _questionnaireFocus = QuestionnaireFocusCache();

  /// Last media-staging overlay payload, flushed on connect like the form.
  final _mediaFocus = MediaFocusCache();

  static const _maxLogLines = 200;

  @override
  DonorSessionState build() {
    // Guarded: stop() in onDispose still reports back synchronously.
    var disposed = false;
    _voice = VoiceSessionController(
      roomFactory: LiveKitVoiceRoom.new,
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
    ref.listen<bool>(
      appForegroundProvider,
      (_, fg) => _voice.setForeground(fg),
    );
    ref.onDispose(() {
      disposed = true;
      unawaited(_voice.stop());
    });
    return const DonorSessionState();
  }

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
    final next = [
      ...state.transcript,
      TranscriptLine(DateTime.now(), role, text),
    ];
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
    } catch (e) {
      _log('Microphone permission error: $e');
      state = state.copyWith(
        donorState: DonorState.error,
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
      if (gen != _connectGen) throw const _UserFacingError('Session ended.');
    }

    ensureCurrent();
    state = state.copyWith(donorState: DonorState.discovering);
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
      endpoints ??= await discoverBackend(
        manualHost: overrideHost,
        onLog: _log,
      );

      if (endpoints == null) {
        _log('Discovery failed — no backend found.');
        throw const _UserFacingError(
          'Could not find the Kodama server on this network.',
        );
      }
      _knownEndpoints = endpoints;
    }

    ensureCurrent();
    _log('Backend resolved: api=${endpoints.apiUrl}');
    state = state.copyWith(
      apiUrl: endpoints.apiUrl,
      donorState: DonorState.connecting,
    );
    await _configureAudioSession();

    // Model settings (STT/Reasoning/TTS/VAD, plus the memorizer)
    // are resolved entirely server-side from the profile's persisted
    // settings — see model_settings_screen.dart and
    // provider.ProfileSettings on the backend — so nothing is sent here.
    _log(
      'Creating session on ${fixedBackend?.id ?? localBackendId} '
      'as ${state.activePresenceSlug} '
      '(token length ${bearerToken.length})…',
    );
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
      identity: await getListenerIdentity(),
      presenceSlug: state.activePresenceSlug,
      quiet: quiet,
    );
    _log('Session created: ${session.sessionId}');

    // For a fixed/hosted backend there is no local-network LiveKit
    // endpoint to discover — use the server-provided URL (e.g. LiveKit
    // Cloud). For local discovery, the discovered URL is used instead
    // because Docker returns a localhost URL that's unreachable from a
    // device.
    final livekitUrl = fixedBackend != null
        ? session.livekitUrl
        : endpoints.livekitUrl;
    _log('Connecting to LiveKit at $livekitUrl…');
    return VoiceCredentials(url: livekitUrl, token: session.livekitToken);
  }

  /// Maps the voice session's phase onto [DonorState]. The phase is the
  /// source of truth for whether the donor is heard; `agent.state` only
  /// refines it while live.
  void _onVoiceChanged() {
    if (_voice.agentPresent != state.agentJoined) {
      state = state.copyWith(
        agentJoined: _voice.agentPresent,
        errorMessage: state.errorMessage,
      );
    }
    final phase = _voice.phase;
    if (phase == _lastPhase) return;
    _lastPhase = phase;
    switch (phase) {
      case VoicePhase.idle:
        break;
      case VoicePhase.connecting:
      case VoicePhase.reconnecting:
        if (state.donorState != DonorState.discovering) {
          state = state.copyWith(
            donorState: DonorState.connecting,
            errorMessage: state.errorMessage,
          );
        }
      case VoicePhase.live:
        state = state.copyWith(donorState: DonorState.listening);
        _log('Ready — listening.');
        unawaited(_syncListenGate());
      case VoicePhase.paused:
        _log('Session paused — microphone and TTS stopped.');
        state = state.copyWith(
          donorState: DonorState.interrupted,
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
          donorState: DonorState.error,
          errorMessage: switch (error) {
            _UserFacingError(:final message) => message,
            VoiceReconnectExhausted() =>
              'Kodama left the session. Hold to end, then unlock to try again.',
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
        final gated = state.donorState == DonorState.speaking ? level : 0.0;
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
      case VoiceRoomDropped() || VoiceMicLost():
        break;
    }
  }

  void clearError() {
    unawaited(_voice.stop());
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
    final apiUrl =
        selection.apiUrl ??
        (backend.kind == BackendKind.fixed ? backend.baseUrl : null);
    state = state.copyWith(
      selectedBackend: backend,
      activePresenceSlug: person.slug,
      activePresenceName: person.displayName.isNotEmpty
          ? person.displayName
          : person.slug,
      apiUrl: apiUrl,
      sessionReady: true,
    );
  }

  Future<void> disconnect() async {
    _connectGen++;
    _log('Ending session…');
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
    await _voice.stop();
    await _stopTtsPlayback();
    _log('Session ended. Backend stays discovered for a quick reconnect.');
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
    await _flushQuestionnaireFocus();
    await _flushMediaFocus();
  }

  /// Records whether the listen button is currently held/toggled on. The
  /// single armed flag: [_syncListenGate] republishes listen start from it
  /// after the agent joins, so a press that beat the worker is not lost.
  /// Called by `GlobalSessionOverlay` (which owns the button) rather than
  /// [sendListenStart]/[sendListenEnd] themselves, so tests and other
  /// callers can drive the two independently.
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

  /// Tells the backend which self-portrait questionnaire item (if any) is
  /// currently on screen, so the live voice agent — which stays connected
  /// underneath the self-portrait flow — doesn't compete with the donor's
  /// own on-screen progress by proactively raising a new topic, and has
  /// the right context if the donor does speak. See
  /// `docs/api/datachannel.md`'s `questionnaire.focus` entry.
  Future<void> publishQuestionnaireFocus({
    required String ref,
    required String itemId,
    required String text,
  }) async {
    _questionnaireFocus.set(ref: ref, itemId: itemId, text: text);
    await _flushQuestionnaireFocus();
  }

  /// Sent when the donor leaves the self-portrait form (or it has nothing
  /// left to show), so the agent resumes its normal proactive behavior.
  Future<void> clearQuestionnaireFocus() async {
    _questionnaireFocus.clear();
    if (!_voice.hasRoom) return;
    try {
      await _voice.publish('questionnaire', {'type': 'questionnaire.clear'});
    } catch (e) {
      _log('Failed to publish questionnaire.clear: $e');
    }
  }

  Future<void> _flushQuestionnaireFocus() async {
    final payload = _questionnaireFocus.payload();
    if (payload == null || !_voice.hasRoom) return;
    try {
      await _voice.publish('questionnaire', payload);
    } catch (e) {
      _log('Failed to publish questionnaire.focus: $e');
    }
  }

  Future<void> publishMediaFocus({
    required List<String> filenames,
    String text = '',
    String analysis = '',
    bool nudge = false,
  }) async {
    _mediaFocus.set(
      filenames: filenames,
      text: text,
      analysis: analysis,
      nudge: nudge,
    );
    await _flushMediaFocus();
  }

  Future<void> clearMediaFocus() async {
    _mediaFocus.clear();
    if (!_voice.hasRoom) return;
    try {
      await _voice.publish('media', {'type': 'media.clear'});
    } catch (e) {
      _log('Failed to publish media.clear: $e');
    }
  }

  Future<void> _flushMediaFocus() async {
    final payload = _mediaFocus.payload();
    if (payload == null || !_voice.hasRoom) return;
    try {
      await _voice.publish('media', payload);
    } catch (e) {
      _log('Failed to publish media.focus: $e');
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
        if (_voice.phase != VoicePhase.live) return;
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
          if (_voice.phase != VoicePhase.live) {
            _log('Agent state → $s (ignored while ${_voice.phase.name})');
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
    _audioSeenOffsets.clear();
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
      _audioSeenOffsets.clear();
    }

    if (_audioSeenOffsets.contains(offset)) {
      return;
    }

    if (offset + chunk.length > _audioExpectedTotal) {
      _log(
        'TTS chunk out of range (offset=$offset len=${chunk.length} total=$_audioExpectedTotal) — resetting.',
      );
      _audioBuf = null;
      _audioReceived = 0;
      _audioExpectedTotal = 0;
      _audioSeenOffsets.clear();
      return;
    }

    _audioBuf!.setRange(offset, offset + chunk.length, chunk);
    _audioSeenOffsets.add(offset);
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
      _audioSeenOffsets.clear();
    }
  }

  Future<void> _playTtsAudio(Uint8List wavBytes) async {
    if (_voice.phase != VoicePhase.live) return;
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

/// A connect failure whose message is already fit to show the donor.
class _UserFacingError implements Exception {
  const _UserFacingError(this.message);
  final String message;

  @override
  String toString() => message;
}

/// Last self-portrait item the donor form reported. Cached even when the
/// LiveKit room is not yet up, then flushed on connect / agent join so idle
/// nudges stay suppressed.
class QuestionnaireFocusCache {
  String? _ref;
  String? _itemId;
  String? _text;

  bool get hasFocus => _ref != null;

  void set({
    required String ref,
    required String itemId,
    required String text,
  }) {
    _ref = ref;
    _itemId = itemId;
    _text = text;
  }

  void clear() {
    _ref = null;
    _itemId = null;
    _text = null;
  }

  Map<String, dynamic>? payload() {
    final ref = _ref;
    if (ref == null) return null;
    return {
      'type': 'questionnaire.focus',
      'ref': ref,
      'item_id': _itemId ?? '',
      'text': _text ?? '',
    };
  }
}

class MediaFocusCache {
  List<String>? _filenames;
  String _text = '';
  String _analysis = '';
  bool _nudge = false;

  bool get hasFocus => _filenames != null;

  void set({
    required List<String> filenames,
    String text = '',
    String analysis = '',
    bool nudge = false,
  }) {
    _filenames = List<String>.from(filenames);
    _text = text;
    _analysis = analysis;
    _nudge = nudge;
  }

  void clear() {
    _filenames = null;
    _text = '';
    _analysis = '';
    _nudge = false;
  }

  Map<String, dynamic>? payload() {
    final names = _filenames;
    if (names == null) return null;
    return {
      'type': 'media.focus',
      'filenames': names,
      'text': _text,
      'analysis': _analysis,
      'nudge': _nudge,
    };
  }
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

final donorProvider = NotifierProvider<DonorNotifier, DonorSessionState>(
  DonorNotifier.new,
);

/// Builds an [OnboardingService] for the active session, or null if there is
/// no backend/presence to talk to yet. A top-level function (rather than a
/// private method) so both `_DonorScreenState` and `GlobalSessionOverlay`
/// (which needs one to open the self-portrait flow from its progress pill,
/// without going through `DonorScreen`'s widget state) can build one.
OnboardingService? buildOnboardingService(
  DonorSessionState sess,
  WidgetRef ref,
) {
  if (sess.apiUrl == null || !sess.hasPresence) return null;
  return OnboardingService(
    baseUrl: sess.apiUrl!,
    bearerToken: resolvedBearerToken(
      sess.selectedBackend,
      ref.read(sessionTokenProvider),
    ),
    presenceSlug: sess.activePresenceSlug,
  );
}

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
  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(donorProvider.notifier).restoreSession());
    Future.microtask(() => ref.read(presenceStyleProvider.notifier).restore());
    Future.microtask(() => ref.read(paperModeProvider.notifier).restore());
    Future.microtask(() => ref.read(listenModeProvider.notifier).restore());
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

  MemoromeService? _memoromeService(DonorSessionState sess) {
    if (sess.apiUrl == null || !sess.hasPresence) return null;
    return MemoromeService(
      baseUrl: sess.apiUrl!,
      bearerToken: resolvedBearerToken(
        sess.selectedBackend,
        ref.read(sessionTokenProvider),
      ),
      presenceSlug: sess.activePresenceSlug,
    );
  }

  /// Every pane shares the sheet from [DonorPaper].
  Widget _shell({required Widget presence, required DonorSessionState sess}) {
    return Scaffold(
      backgroundColor: Colors.transparent,
      body: DonorPaneShell(
        presence: presence,
        onboardingService: buildOnboardingService(sess, ref),
        memoromeService: _memoromeService(sess),
        liveProgress: sess.onboardingProgress,
        sessionUnlocked: sess.donorState != DonorState.idle,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return DonorPaper(child: _session(context));
  }

  Widget _session(BuildContext context) {
    final sess = ref.watch(donorProvider);
    final notifier = ref.read(donorProvider.notifier);
    final listenMode = ref.watch(listenModeProvider);

    // Listen-mode publishing, and the armed/enabled state machine for the
    // listen button itself, now live in GlobalSessionOverlay (which hosts
    // the button so it can render above every route, not just this one).

    if (sess.donorState == DonorState.idle) {
      if (!sess.sessionReady) {
        return const Scaffold(backgroundColor: Colors.transparent);
      }
      if (!sess.hasPresence) {
        return PresenceChooserScreen(
          onSelected: (selection) => notifier.applySelection(selection),
        );
      }
      return _shell(
        sess: sess,
        presence: LockScreen(
          onUnlock: () => notifier.connect(),
          presenceName: sess.activePresenceName.isNotEmpty
              ? sess.activePresenceName
              : sess.activePresenceSlug,
          houseLabel: sess.selectedBackend?.houseLabel,
          onChangePresence: () => _openChooser(context),
        ),
      );
    }

    final mood = _moodFor(
      sess.donorState,
      listenMode: listenMode,
      listenArmed: sess.listenArmed,
    );
    final presenceStyle = ref.watch(presenceStyleProvider);
    final gatedAmplitude = mood == SessionMood.speaking ? sess.amplitude : 0.0;
    final showManualHost =
        sess.donorState == DonorState.error &&
        (sess.errorMessage?.contains('Could not find') ?? false);

    final paper = PaperPalette.resolve(
      ref.watch(paperModeProvider),
      MediaQuery.platformBrightnessOf(context),
    );

    return _shell(
      sess: sess,
      presence: PaperSurface(
        child: SafeArea(
          child: Stack(
            children: [
              // Full bleed: the falling styles use the whole screen, so the
              // hold-to-end gesture covers it rather than a centered object.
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
                      color: paper.ground.withValues(alpha: 0.72),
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
                      icon: Icon(
                        Icons.wifi_off,
                        color: paper.text.withValues(alpha: 0.5),
                      ),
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
                          color: paper.text.withValues(alpha: 0.8),
                        ),
                      ),
                      IconButton(
                        icon: Icon(
                          Icons.settings,
                          color: paper.text.withValues(alpha: 0.7),
                        ),
                        tooltip: 'Open Settings',
                        onPressed: () =>
                            const MicrophonePermission().openSettings(),
                      ),
                    ],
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
