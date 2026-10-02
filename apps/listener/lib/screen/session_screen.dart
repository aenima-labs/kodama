import 'dart:async';
import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:kodama_core/client.dart'
    show
        LiveKitVoiceRoom,
        VoiceAgentLevel,
        VoiceCredentials,
        VoiceDataReceived,
        VoiceMicLost,
        VoiceParticipantJoined,
        VoiceParticipantLeft,
        VoicePhase,
        VoiceReconnectExhausted,
        VoiceRoomDropped,
        VoiceRoomEvent,
        VoiceRoomReconnected,
        VoiceRoomReconnecting,
        VoiceSessionController,
        VoiceTrackSubscribed,
        appForegroundProvider;
import 'package:kodama_core/ui.dart' hide ListenButton;
import 'package:kodama_permissions/kodama_permissions.dart';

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

  /// True while the listen button is held/toggled on.
  final bool listenArmed;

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
    this.listenArmed = false,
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
    bool? listenArmed,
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
    listenArmed: listenArmed ?? this.listenArmed,
  );
}

// ---- Notifier (Riverpod 3) -----------------------------------------------

class SessionNotifier extends Notifier<SessionState> {
  /// Owns the room, the microphone, pause/resume and drop-reconnect. The
  /// agent state below follows its phase rather than driving the mic.
  late VoiceSessionController _voice;
  VoicePhase _lastPhase = VoicePhase.idle;

  /// Bumped by [connect]/[disconnect] so a superseded session setup is
  /// dropped.
  int _connectGen = 0;

  final _backendStore = const BackendProfileStore();

  static const _maxLogLines = 200;

  @override
  SessionState build() {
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
    return const SessionState();
  }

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
    await _voice.start(({required reconnect}) => _prepareSession(gen));
  }

  /// Creates a backend session. Runs for the first connect and again for
  /// each reconnect after a drop.
  Future<VoiceCredentials> _prepareSession(int gen) async {
    // restoreSession() normally populates this before the first connect, but
    // fall back to the store so a very fast tap can't slip through with no
    // backend resolved.
    final backend = state.selectedBackend ?? await _backendStore.selected();
    if (gen != _connectGen) throw StateError('Session ended.');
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
    _log('Connecting to LiveKit at ${session.livekitUrl}…');
    return VoiceCredentials(
      url: session.livekitUrl,
      token: session.livekitToken,
    );
  }

  /// Maps the voice session's phase onto [AgentState]. The phase is the
  /// source of truth for whether the listener is heard; `agent.state` only
  /// refines it while live.
  void _onVoiceChanged() {
    final phase = _voice.phase;
    if (phase == _lastPhase) return;
    _lastPhase = phase;
    switch (phase) {
      case VoicePhase.idle:
        break;
      case VoicePhase.connecting:
      case VoicePhase.reconnecting:
        state = state.copyWith(
          agentState: AgentState.connecting,
          errorMessage: state.errorMessage,
        );
      case VoicePhase.live:
        state = state.copyWith(agentState: AgentState.listening);
        _log('Ready — listening.');
        unawaited(_syncListenGate());
      case VoicePhase.paused:
        _log('Session paused — microphone stopped.');
        state = state.copyWith(
          agentState: AgentState.interrupted,
          amplitude: 0,
          errorMessage: state.errorMessage,
        );
        // A held or toggled gate cannot survive leaving the app.
        if (state.listenArmed) {
          setListenArmed(false);
          unawaited(sendListenEnd());
        }
      case VoicePhase.error:
        final error = _voice.error;
        state = state.copyWith(
          agentState: AgentState.error,
          errorMessage: error is VoiceReconnectExhausted
              ? 'Kodama left the session. Tap to try again.'
              : error.toString(),
          showOpenSettings: false,
          listenArmed: false,
        );
    }
  }

  void _onRoomEvent(VoiceRoomEvent event) {
    switch (event) {
      case VoiceDataReceived(:final data, :final topic):
        _handleDataMessage(data, topic);
      case VoiceParticipantJoined(:final identity):
        _log('Agent joined room: $identity');
        // listen.mode is not queued for late joiners; the agent usually
        // connects after STT/TTS setup, so republish here to gate VAD.
        unawaited(_syncListenGate());
      case VoiceParticipantLeft(:final identity):
        _log('Participant left: $identity');
      case VoiceAgentLevel(:final level):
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
      case VoiceRoomDropped() || VoiceMicLost() || VoiceTrackSubscribed():
        break;
    }
  }

  Future<void> publishListenMode(ListenMode mode) async {
    if (!_voice.hasRoom) return;
    try {
      await _voice.publish('listen', {
        'type': 'listen.mode',
        'mode': mode.wireMode,
      });
      _log('Listen mode → ${mode.wireMode}.');
    } catch (e) {
      _log('Failed to publish listen.mode: $e');
    }
  }

  Future<void> _syncListenGate() async {
    await publishListenMode(ref.read(listenModeProvider));
    if (state.listenArmed) await sendListenStart();
  }

  void setListenArmed(bool armed) {
    if (state.listenArmed == armed) return;
    state = state.copyWith(
      listenArmed: armed,
      errorMessage: state.errorMessage,
    );
  }

  Future<void> sendListenStart() => _sendListen('start');

  Future<void> sendListenEnd() => _sendListen('end');

  Future<void> _sendListen(String edge) async {
    try {
      await _voice.publish('listen', {'type': 'listen', 'state': edge});
      await _voice.publish('ptt', {'type': 'ptt', 'state': edge});
    } catch (e) {
      _log('Failed to publish listen $edge: $e');
    }
  }

  Future<void> disconnect() async {
    _connectGen++;
    _log('Ending session…');
    // Keep the activity log, presence slug, and backend selection so the next
    // connect reuses them and the user can still read what happened.
    state = SessionState(
      presenceSlug: state.presenceSlug,
      presenceName: state.presenceName,
      activityLog: state.activityLog,
      selectedBackend: state.selectedBackend,
      sessionReady: true,
    );
    await _voice.stop();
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
          if (_voice.phase != VoicePhase.live) {
            _log('Agent state → $s (ignored while ${_voice.phase.name})');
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
  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(sessionProvider.notifier).restoreSession());
    Future.microtask(() => ref.read(listenModeProvider.notifier).restore());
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
      if (!next.isManual && ref.read(sessionProvider).listenArmed) {
        notifier.setListenArmed(false);
      }
    });
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      prev,
      next,
    ) {
      if (next == AgentState.listening && prev != AgentState.listening) {
        notifier.publishListenMode(ref.read(listenModeProvider));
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
                armed: sess.listenArmed,
                enabled:
                    sess.agentState == AgentState.listening ||
                    sess.agentState == AgentState.speaking,
                onStart: () {
                  notifier.setListenArmed(true);
                  notifier.sendListenStart();
                },
                onEnd: () {
                  notifier.setListenArmed(false);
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
