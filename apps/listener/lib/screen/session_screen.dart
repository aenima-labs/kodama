import 'dart:async';
import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart' hide ConnectionState;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:kodama_core/ui.dart' hide ListenButton;
import 'package:kodama_permissions/kodama_permissions.dart';
import 'package:livekit_client/livekit_client.dart';

import '../service/activity_log.dart';
import '../service/api_service.dart';
import '../service/backend_profile_service.dart';
import '../service/listen_mode_service.dart';
import '../service/presence_service.dart';
import 'presence_chooser_screen.dart';
import 'debug/debug_drawer.dart';
import '../ui/listen_button.dart';

// ---- State ----------------------------------------------------------------

enum AgentState {
  idle,
  connecting,
  listening,
  thinking,
  deciding,
  heardButSilent,
  speaking,
  interrupted,
  error,
}

/// The wordless mood the shared stardust widget reads.
SessionMood sessionMoodFor(AgentState state) => switch (state) {
  AgentState.idle => SessionMood.dormant,
  AgentState.connecting => SessionMood.waking,
  AgentState.listening => SessionMood.listening,
  AgentState.thinking => SessionMood.thinking,
  AgentState.deciding => SessionMood.deciding,
  AgentState.heardButSilent => SessionMood.heardButSilent,
  AgentState.speaking => SessionMood.speaking,
  AgentState.interrupted => SessionMood.interrupted,
  AgentState.error => SessionMood.error,
};

/// 0..1 level of the agent in [speakers], or 0 when the agent is quiet.
double _agentSpeechLevel(List<Participant> speakers) {
  for (final speaker in speakers) {
    if (!speaker.identity.startsWith('agent-')) continue;
    return speaker.audioLevel.toDouble().clamp(0.0, 1.0);
  }
  return 0;
}

class RevealCard {
  final String path;
  final String caption;
  final String sourceLabel;

  const RevealCard({
    required this.path,
    required this.caption,
    this.sourceLabel = '',
  });
}

class SessionState {
  final AgentState agentState;

  /// 0..1 level of the speaking agent. Stays 0 in every other mood.
  final double amplitude;

  final List<RevealCard> revealCards;
  final String? errorMessage;

  /// True when the current error requires the user to grant microphone
  /// access in the OS Settings app (permanently denied or restricted).
  final bool showOpenSettings;
  final String presenceSlug;
  final String presenceName;

  /// Most recent activity-log lines (capped), newest last. Surfaced through the
  /// debug drawer, which is the only diagnostic channel on a release build.
  final List<LogLine> activityLog;

  /// The backend to create sessions against (null until the store has finished
  /// its initial async load, at which point it is always set — see
  /// [SessionNotifier.restoreSession]).
  final BackendProfile? selectedBackend;

  /// False until [SessionNotifier.restoreSession] finishes, so the first
  /// frame does not flash the chooser in front of a saved presence.
  final bool sessionReady;

  bool get hasPresence => presenceSlug.isNotEmpty;

  const SessionState({
    this.agentState = AgentState.idle,
    this.amplitude = 0,
    this.revealCards = const [],
    this.errorMessage,
    this.showOpenSettings = false,
    this.presenceSlug = '',
    this.presenceName = '',
    this.activityLog = const [],
    this.selectedBackend,
    this.sessionReady = false,
  });

  SessionState copyWith({
    AgentState? agentState,
    double? amplitude,
    List<RevealCard>? revealCards,
    String? errorMessage,
    bool? showOpenSettings,
    String? presenceSlug,
    String? presenceName,
    List<LogLine>? activityLog,
    BackendProfile? selectedBackend,
    bool? sessionReady,
  }) => SessionState(
    agentState: agentState ?? this.agentState,
    amplitude: amplitude ?? this.amplitude,
    revealCards: revealCards ?? this.revealCards,
    errorMessage: errorMessage,
    showOpenSettings: showOpenSettings ?? this.showOpenSettings,
    presenceSlug: presenceSlug ?? this.presenceSlug,
    presenceName: presenceName ?? this.presenceName,
    activityLog: activityLog ?? this.activityLog,
    selectedBackend: selectedBackend ?? this.selectedBackend,
    sessionReady: sessionReady ?? this.sessionReady,
  );
}

// ---- Notifier (Riverpod 3) -----------------------------------------------

class SessionNotifier extends Notifier<SessionState> {
  Room? _room;
  EventsListener<RoomEvent>? _roomListener;

  final _backendStore = const BackendProfileStore();

  static const _maxLogLines = 200;

  /// Bumped on every pause/resume so an in-flight mute cannot overwrite a
  /// resume that already started.
  int _interruptGen = 0;

  /// Set when LiveKit reports a hard disconnect so [onResumed] can reconnect
  /// instead of unmuting a dead room.
  bool _roomDropped = false;
  bool _agentJoined = false;
  bool _listenGateArmed = false;

  @override
  SessionState build() => const SessionState();

  /// Restores persisted choices on startup: the selected house and the last
  /// presence visited on it. A missing presence does **not** fall back to
  /// `donor-elias` — the chooser runs first.
  Future<void> restoreSession() async {
    final backend = await _backendStore.selected();
    final last = await _backendStore.lastPresence(backend.id);
    state = state.copyWith(
      selectedBackend: backend,
      presenceSlug: last?.slug ?? '',
      presenceName: last?.visibleName ?? '',
      sessionReady: true,
    );
    if (last != null) {
      unawaited(_refreshPresenceName(backend, last.slug));
    }
  }

  Future<void> _refreshPresenceName(BackendProfile backend, String slug) async {
    if (backend.baseUrl.isEmpty) return;
    try {
      final list = await PresenceService(
        baseUrl: backend.baseUrl,
        bearerToken: backend.effectiveBearerToken,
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

  /// Commit a house + presence pair from the chooser.
  Future<void> applySelection(BackendSelection selection) async {
    final backend = selection.backend;
    final person = selection.profile;
    await _backendStore.setSelectedId(backend.id);
    await _backendStore.setLastPresence(
      backend.id,
      LastPresence(slug: person.slug, displayName: person.displayName),
    );
    state = state.copyWith(
      selectedBackend: backend,
      presenceSlug: person.slug,
      presenceName: person.displayName.isNotEmpty
          ? person.displayName
          : person.slug,
      sessionReady: true,
    );
    _log('Presence set to ${person.slug} on ${backend.name}.');
  }

  /// Append a timestamped line to the activity log, mirror it to the dev
  /// console, and preserve the current error.
  void _log(String message) {
    debugPrint('[listener] $message');
    final next = [...state.activityLog, LogLine(DateTime.now(), message)];
    if (next.length > _maxLogLines) {
      next.removeRange(0, next.length - _maxLogLines);
    }
    state = state.copyWith(activityLog: next, errorMessage: state.errorMessage);
  }

  Future<void> connect() async {
    state = state.copyWith(
      agentState: AgentState.connecting,
      errorMessage: null,
      showOpenSettings: false,
    );
    try {
      final micStatus = await const MicrophonePermission().request();
      if (!micStatus.isGranted) {
        _log('Microphone permission denied (${micStatus.name}).');
        state = state.copyWith(
          agentState: AgentState.error,
          errorMessage: micStatus.userMessage,
          showOpenSettings: micStatus.needsSettings,
        );
        return;
      }

      // restoreSession() normally populates this before the first connect, but
      // fall back to the store so a very fast tap can't slip through with no
      // backend resolved.
      final backend = state.selectedBackend ?? await _backendStore.selected();
      if (state.presenceSlug.isEmpty) {
        throw Exception('Choose who to visit before connecting.');
      }
      _log(
        'Creating session on ${backend.name} (${backend.baseUrl}) '
        'as ${state.presenceSlug} '
        '(token length ${backend.effectiveBearerToken.length})…',
      );
      if (backend.effectiveBearerToken.isEmpty) {
        throw Exception(
          'No bearer token configured for ${backend.name}. '
          'GCP profiles need their token baked in at build time.',
        );
      }
      final session = await ApiService.createSession(
        baseUrl: backend.baseUrl,
        bearerToken: backend.effectiveBearerToken,
        presenceSlug: state.presenceSlug,
      );
      _log('Session created: ${session.sessionId}');

      // Mute mode is LiveKit engine-wide native state. The audio device
      // module only exists after WebRTC initializes, so this must run after
      // LiveKitClient.initialize and before Room.connect. Combined with
      // stopAudioCaptureOnMute: false below, interrupt/resume only disables
      // the track instead of tearing down Voice-Processing I/O, and
      // inputMixer does that without iOS's switch-off/on clicks.
      await LiveKitClient.initialize();
      await AudioManager.instance.setMicrophoneMuteMode(
        MicrophoneMuteMode.inputMixer,
      );
      _room = Room(
        roomOptions: const RoomOptions(
          defaultAudioCaptureOptions: AudioCaptureOptions(
            stopAudioCaptureOnMute: false,
          ),
        ),
      );
      _roomListener = _room!.createListener();
      _attachRoomListeners(_roomListener!);

      _log('Connecting to LiveKit at ${session.livekitUrl}…');
      await _room!.connect(session.livekitUrl, session.livekitToken);
      _roomDropped = false;
      if (_room!.remoteParticipants.isNotEmpty) {
        _agentJoined = true;
      }
      await _room!.localParticipant?.setMicrophoneEnabled(true);
      _log('Connected — microphone published.');

      state = state.copyWith(agentState: AgentState.listening);
      if (_agentJoined) {
        await _syncListenGate();
      }
    } catch (e) {
      _log('Connection error: $e');
      state = state.copyWith(
        agentState: AgentState.error,
        errorMessage: e.toString(),
        showOpenSettings: false,
      );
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

  Future<void> _syncListenGate() async {
    await publishListenMode(ref.read(listenModeProvider));
    if (_listenGateArmed) await sendListenStart();
  }

  Future<void> sendListenStart() async {
    _listenGateArmed = true;
    final payload = utf8.encode(
      jsonEncode({'type': 'listen', 'state': 'start'}),
    );
    final ptt = utf8.encode(jsonEncode({'type': 'ptt', 'state': 'start'}));
    await _room?.localParticipant?.publishData(
      payload,
      reliable: true,
      topic: 'listen',
    );
    await _room?.localParticipant?.publishData(
      ptt,
      reliable: true,
      topic: 'ptt',
    );
  }

  Future<void> sendListenEnd() async {
    _listenGateArmed = false;
    final payload = utf8.encode(jsonEncode({'type': 'listen', 'state': 'end'}));
    final ptt = utf8.encode(jsonEncode({'type': 'ptt', 'state': 'end'}));
    await _room?.localParticipant?.publishData(
      payload,
      reliable: true,
      topic: 'listen',
    );
    await _room?.localParticipant?.publishData(
      ptt,
      reliable: true,
      topic: 'ptt',
    );
  }

  Future<void> disconnect() async {
    _log('Ending session…');
    await _teardownRoom();
    // Keep the activity log, presence slug, and backend selection so the next
    // connect reuses them and the user can still read what happened.
    state = SessionState(
      presenceSlug: state.presenceSlug,
      presenceName: state.presenceName,
      activityLog: state.activityLog,
      selectedBackend: state.selectedBackend,
      sessionReady: true,
    );
  }

  Future<void> _teardownRoom() async {
    _interruptGen++;
    _roomDropped = false;
    _agentJoined = false;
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
  }

  /// Pause a live session because the OS took the audio session (incoming
  /// call, app switch, lock screen). No-op when idle/connecting/error or
  /// already paused.
  Future<void> onInterrupted() async {
    switch (state.agentState) {
      case AgentState.idle:
      case AgentState.connecting:
      case AgentState.error:
      case AgentState.interrupted:
        return;
      case AgentState.listening:
      case AgentState.thinking:
      case AgentState.deciding:
      case AgentState.heardButSilent:
      case AgentState.speaking:
        break;
    }
    final gen = ++_interruptGen;
    _log('Session interrupted — pausing mic.');
    state = state.copyWith(agentState: AgentState.interrupted);
    try {
      await _room?.localParticipant?.setMicrophoneEnabled(false);
    } catch (e) {
      _log('Failed to mute microphone: $e');
    }
    if (gen != _interruptGen) return;
    await _publishSessionControl('session.pause');
  }

  /// Restore the mic after [onInterrupted]. Reconnects the LiveKit session
  /// if the room or agent dropped during the call.
  Future<void> onResumed() async {
    if (state.agentState != AgentState.interrupted) return;
    final gen = ++_interruptGen;
    _log('Resuming after interruption.');

    final roomDead =
        _room == null ||
        _roomDropped ||
        _room!.connectionState != ConnectionState.connected ||
        !_agentJoined;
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
    state = state.copyWith(agentState: AgentState.listening);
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

  void _attachRoomListeners(EventsListener<RoomEvent> listener) {
    listener
      ..on<DataReceivedEvent>((event) {
        _handleDataMessage(event.data, event.topic);
      })
      ..on<ParticipantConnectedEvent>((event) {
        _log('Agent joined room: ${event.participant.identity}');
        _agentJoined = true;
        // listen.mode is not queued for late joiners; the agent usually
        // connects after STT/TTS setup, so republish here to gate VAD.
        unawaited(_syncListenGate());
      })
      ..on<ParticipantDisconnectedEvent>((event) {
        _log('Participant left: ${event.participant.identity}');
        _agentJoined = false;
      })
      ..on<RoomDisconnectedEvent>((event) {
        _log('LiveKit disconnected (reason=${event.reason}).');
        _roomDropped = true;
      })
      ..on<RoomReconnectingEvent>((_) {
        _log('LiveKit reconnecting…');
      })
      ..on<RoomReconnectedEvent>((_) {
        _log('LiveKit reconnected.');
        _roomDropped = false;
        if (state.agentState == AgentState.interrupted) {
          _publishSessionControl('session.pause');
        } else {
          _publishSessionControl('session.resume');
          unawaited(_syncListenGate());
        }
      })
      ..on<ActiveSpeakersChangedEvent>((event) {
        final level = state.agentState == AgentState.speaking
            ? _agentSpeechLevel(event.speakers)
            : 0.0;
        if ((level - state.amplitude).abs() < 0.001) return;
        state = state.copyWith(amplitude: level);
      });
  }

  void _handleDataMessage(List<int> data, String? topic) {
    try {
      if (topic == 'tts.audio' || topic == 'kodama.session') return;
      final jsonStr = utf8.decode(data);
      final json = jsonDecode(jsonStr) as Map<String, dynamic>;
      final type = json['type'] as String?;
      if (shouldIgnoreDataMessage(topic: topic, type: type)) {
        return;
      }

      switch (type) {
        case 'agent.state':
          final s = json['state'] as String? ?? 'listening';
          if (state.agentState == AgentState.interrupted) {
            _log('Agent state → $s (ignored while interrupted)');
            return;
          }
          _log('Agent state → $s');
          state = state.copyWith(agentState: _parseAgentState(s));
        case 'agent.notice':
          final msg = json['message'] as String? ?? '';
          if (msg.isNotEmpty) {
            _log(msg);
          }
        case 'agent.error':
          final msg = json['message'] as String? ?? 'An error occurred';
          _log('Agent error: $msg');
        case 'transcript':
          final role = json['role'] as String? ?? 'agent';
          final text = json['text'] as String? ?? '';
          if (text.isNotEmpty) {
            _log('${role == 'user' ? 'You' : 'Kodama'}: $text');
          }
        case 'reveal.transcript_clip':
          final card = RevealCard(
            path: json['path'] as String? ?? '',
            caption: json['caption'] as String? ?? '',
            sourceLabel: json['source_label'] as String? ?? '',
          );
          _log('Reveal card: ${card.caption}');
          state = state.copyWith(revealCards: [...state.revealCards, card]);
      }
    } catch (_) {
      // Ignore malformed data messages
    }
  }

  AgentState _parseAgentState(String s) => switch (s) {
    'listening' => AgentState.listening,
    'thinking' => AgentState.thinking,
    'deciding' => AgentState.deciding,
    'heard_but_silent' => AgentState.heardButSilent,
    'speaking' => AgentState.speaking,
    _ => AgentState.listening,
  };
}

final sessionProvider = NotifierProvider<SessionNotifier, SessionState>(
  SessionNotifier.new,
);

/// Eval-harness events on topic `kodama.session`. The voice client does not
/// consume them.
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

// ---- Screen ----------------------------------------------------------------

class SessionScreen extends ConsumerStatefulWidget {
  const SessionScreen({super.key});

  @override
  ConsumerState<SessionScreen> createState() => _SessionScreenState();
}

class _SessionScreenState extends ConsumerState<SessionScreen> {
  bool _listenArmed = false;
  AppLifecycleListener? _lifecycle;
  Timer? _interruptDebounce;

  static const _interruptDebounceDuration = Duration(milliseconds: 400);

  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(sessionProvider.notifier).restoreSession());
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
          ref.read(sessionProvider.notifier).onInterrupted();
        });
      case AppLifecycleState.resumed:
        _interruptDebounce?.cancel();
        ref.read(sessionProvider.notifier).onResumed();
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
    final notifier = ref.read(sessionProvider.notifier);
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

  Future<void> _openDebugDrawer(BuildContext context, SessionState sess) {
    return openDebugDrawer(
      context,
      activityLog: sess.activityLog,
      backendUrl: sess.selectedBackend?.baseUrl,
    );
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(sessionProvider);
    final notifier = ref.read(sessionProvider.notifier);
    final colors = context.aColors;
    final listenMode = ref.watch(listenModeProvider);

    ref.listen<ListenMode>(listenModeProvider, (prev, next) {
      notifier.publishListenMode(next);
      if (!next.isManual && _listenArmed) {
        setState(() => _listenArmed = false);
      }
    });
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      prev,
      next,
    ) {
      if (next == AgentState.listening && prev != AgentState.listening) {
        notifier.publishListenMode(ref.read(listenModeProvider));
      }
      if (next == AgentState.idle || next == AgentState.error) {
        _listenArmed = false;
      }
    });

    if (!sess.sessionReady) {
      return Scaffold(
        backgroundColor: colors.background,
        body: const SizedBox.expand(),
      );
    }

    if (sess.agentState == AgentState.idle && !sess.hasPresence) {
      return PresenceChooserScreen(
        onSelected: (selection) => notifier.applySelection(selection),
      );
    }

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        backgroundColor: Colors.transparent,
        title: Text(
          'Kodama',
          style: context.aText.titleMedium?.copyWith(
            color: colors.textSecondary,
            fontWeight: FontWeight.w300,
          ),
        ),
        actions: [
          if (sess.agentState != AgentState.idle)
            IconButton(
              icon: Icon(Icons.close, color: colors.textTertiary),
              tooltip: 'End session',
              onPressed: () => notifier.disconnect(),
            ),
          IconButton(
            icon: Icon(Icons.bug_report, size: 18, color: colors.textTertiary),
            tooltip: 'Debug',
            onPressed: () => _openDebugDrawer(context, sess),
          ),
        ],
      ),
      body: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          children: [
            Expanded(
              flex: 1,
              child: PresenceVisual(
                style: PresenceStyle.bonsaiStardust,
                mood: sessionMoodFor(sess.agentState),
                amplitude: sess.agentState == AgentState.speaking
                    ? sess.amplitude
                    : 0,
                errorTint: sess.agentState == AgentState.error,
              ),
            ),

            if (sess.errorMessage != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(
                  sess.errorMessage!,
                  style: context.aText.bodySmall?.copyWith(color: colors.error),
                  textAlign: TextAlign.center,
                ),
              ),

            if (sess.revealCards.isNotEmpty)
              Expanded(
                flex: 2,
                child: ListView.builder(
                  itemCount: sess.revealCards.length,
                  reverse: true,
                  itemBuilder: (_, i) => _RevealCardWidget(
                    card: sess.revealCards[sess.revealCards.length - 1 - i],
                  ),
                ),
              ),

            const SizedBox(height: 24),

            if (sess.agentState == AgentState.idle) ...[
              _IdleIdentity(
                name: sess.presenceName.isNotEmpty
                    ? sess.presenceName
                    : sess.presenceSlug,
                house: sess.selectedBackend?.houseLabel,
                onTap: () => _openChooser(context),
              ),
              const SizedBox(height: 20),
              _ConnectButton(onTap: () => notifier.connect()),
            ] else if (sess.agentState == AgentState.connecting)
              const _ConnectButton(onTap: null, loading: true)
            else if (sess.agentState == AgentState.error) ...[
              _ConnectButton(
                onTap: () => notifier.connect(),
                semanticLabel: 'Retry connection',
              ),
              if (sess.showOpenSettings) ...[
                const SizedBox(height: 16),
                AButton.icon(
                  icon: Icons.settings,
                  label: 'Open Settings',
                  variant: AButtonVariant.outlined,
                  size: AButtonSize.medium,
                  onPressed: () => const MicrophonePermission().openSettings(),
                ),
              ],
            ] else if (listenMode.isManual)
              ListenButton(
                mode: listenMode,
                armed: _listenArmed,
                enabled:
                    sess.agentState == AgentState.listening ||
                    sess.agentState == AgentState.speaking,
                onStart: () {
                  setState(() => _listenArmed = true);
                  notifier.sendListenStart();
                },
                onEnd: () {
                  setState(() => _listenArmed = false);
                  notifier.sendListenEnd();
                },
              ),

            const SizedBox(height: 32),
          ],
        ),
      ),
    );
  }
}

// ---- Widgets ---------------------------------------------------------------

class _IdleIdentity extends StatelessWidget {
  const _IdleIdentity({required this.name, this.house, this.onTap});

  final String name;
  final String? house;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              name,
              textAlign: TextAlign.center,
              style: GoogleFonts.cinzel(
                color: colors.textPrimary,
                fontSize: 20,
                fontWeight: FontWeight.w500,
                letterSpacing: 1.4,
              ),
            ),
            if (house != null && house!.isNotEmpty) ...[
              const SizedBox(height: 6),
              Text(
                house!,
                style: GoogleFonts.sourceSans3(
                  color: colors.textTertiary,
                  fontSize: 12,
                  letterSpacing: 1.8,
                  fontWeight: FontWeight.w500,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _RevealCardWidget extends StatelessWidget {
  final RevealCard card;
  const _RevealCardWidget({required this.card});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: ACard(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '"${card.caption}"',
              style: context.aText.bodyMedium?.copyWith(
                color: colors.textPrimary,
                fontStyle: FontStyle.italic,
              ),
            ),
            if (card.path.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  card.path,
                  style: context.aText.bodySmall?.copyWith(
                    color: colors.textTertiary,
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _ConnectButton extends StatelessWidget {
  final VoidCallback? onTap;
  final bool loading;
  final String semanticLabel;
  const _ConnectButton({
    required this.onTap,
    this.loading = false,
    this.semanticLabel = 'Connect and begin session',
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;

    return APressable(
      onTap: onTap,
      loading: loading,
      semanticLabel: semanticLabel,
      child: DecoratedBox(
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: colors.accent,
          boxShadow: effects.accentGlow,
        ),
        child: SizedBox(
          width: 120,
          height: 120,
          child: Icon(Icons.play_arrow, size: 48, color: colors.textOnAccent),
        ),
      ),
    );
  }
}
