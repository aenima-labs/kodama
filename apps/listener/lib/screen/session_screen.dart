import 'dart:async';
import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:livekit_client/livekit_client.dart';
import 'package:permission_handler/permission_handler.dart';

import '../service/activity_log.dart';
import '../service/api_service.dart';
import '../service/backend_profile_service.dart';
import 'backend_selector_screen.dart';
import 'debug/debug_drawer.dart';

// ---- State ----------------------------------------------------------------

enum AgentState { idle, connecting, listening, thinking, deciding, heardButSilent, speaking, error }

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
  final List<RevealCard> revealCards;
  final String? errorMessage;
  final String presenceSlug;

  /// Most recent activity-log lines (capped), newest last. Surfaced through the
  /// debug drawer, which is the only diagnostic channel on a release build.
  final List<LogLine> activityLog;

  /// The backend to create sessions against (null until the store has finished
  /// its initial async load, at which point it is always set — see
  /// [SessionNotifier.restoreSession]).
  final BackendProfile? selectedBackend;

  const SessionState({
    this.agentState = AgentState.idle,
    this.revealCards = const [],
    this.errorMessage,
    this.presenceSlug = 'donor-elias',
    this.activityLog = const [],
    this.selectedBackend,
  });

  SessionState copyWith({
    AgentState? agentState,
    List<RevealCard>? revealCards,
    String? errorMessage,
    String? presenceSlug,
    List<LogLine>? activityLog,
    BackendProfile? selectedBackend,
  }) =>
      SessionState(
        agentState: agentState ?? this.agentState,
        revealCards: revealCards ?? this.revealCards,
        errorMessage: errorMessage,
        presenceSlug: presenceSlug ?? this.presenceSlug,
        activityLog: activityLog ?? this.activityLog,
        selectedBackend: selectedBackend ?? this.selectedBackend,
      );
}

// ---- Notifier (Riverpod 3) -----------------------------------------------

class SessionNotifier extends Notifier<SessionState> {
  Room? _room;
  EventsListener<RoomEvent>? _roomListener;

  final _backendStore = const BackendProfileStore();

  static const _maxLogLines = 200;

  @override
  SessionState build() => const SessionState();

  /// Restores persisted choices on startup: the selected backend (defaults to
  /// the one baked in at build time) and the last presence profile used with
  /// it. Called once from the screen's `initState`, in every build mode, so
  /// both choices survive restarts on release/TestFlight builds too.
  Future<void> restoreSession() async {
    final backend = await _backendStore.selected();
    final slug = await _backendStore.lastProfileSlug(backend.id);
    state = state.copyWith(selectedBackend: backend, presenceSlug: slug);
  }

  /// Switch which backend [connect] targets, persist the choice so it survives
  /// app restarts, and restore that backend's own last-used presence profile
  /// (profiles are fetched per-backend, so each backend remembers its own).
  Future<void> setBackend(BackendProfile backend) async {
    await _backendStore.setSelectedId(backend.id);
    final slug = await _backendStore.lastProfileSlug(backend.id);
    state = state.copyWith(selectedBackend: backend, presenceSlug: slug);
    _log('Backend set to ${backend.name} (${backend.baseUrl}).');
  }

  /// Switch which donor presence profile to join, persisting the choice
  /// against the current backend.
  Future<void> setPresenceSlug(String slug) async {
    final backendId = state.selectedBackend?.id ?? buildDefaultBackendId;
    await _backendStore.setLastProfileSlug(backendId, slug);
    state = state.copyWith(presenceSlug: slug);
    _log('Presence profile set to $slug.');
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
    state = state.copyWith(agentState: AgentState.connecting);
    try {
      final micStatus = await Permission.microphone.request();
      if (!micStatus.isGranted) {
        _log('Microphone permission denied.');
        state = state.copyWith(
          agentState: AgentState.error,
          errorMessage: 'Microphone permission denied',
        );
        return;
      }

      // restoreSession() normally populates this before the first connect, but
      // fall back to the store so a very fast tap can't slip through with no
      // backend resolved.
      final backend = state.selectedBackend ?? await _backendStore.selected();
      _log('Creating session on ${backend.name} (${backend.baseUrl}) '
          'as ${state.presenceSlug} '
          '(token length ${backend.effectiveBearerToken.length})…');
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

      _room = Room();
      _roomListener = _room!.createListener();

      _roomListener!.on<DataReceivedEvent>((event) {
        _handleDataMessage(event.data);
      });

      _log('Connecting to LiveKit at ${session.livekitUrl}…');
      await _room!.connect(session.livekitUrl, session.livekitToken);
      await _room!.localParticipant?.setMicrophoneEnabled(true);
      _log('Connected — microphone published.');

      state = state.copyWith(agentState: AgentState.listening);
    } catch (e) {
      _log('Connection error: $e');
      state = state.copyWith(
        agentState: AgentState.error,
        errorMessage: e.toString(),
      );
    }
  }

  /// Send PTT start signal — agent-worker begins buffering the mic track.
  Future<void> sendPttStart() async {
    await _room?.localParticipant?.publishData(
      utf8.encode(jsonEncode({'type': 'ptt', 'state': 'start'})),
      reliable: true,
      topic: 'ptt',
    );
  }

  /// Send PTT end signal — agent-worker snapshots the buffer and sends it to Whisper.
  Future<void> sendPttEnd() async {
    await _room?.localParticipant?.publishData(
      utf8.encode(jsonEncode({'type': 'ptt', 'state': 'end'})),
      reliable: true,
      topic: 'ptt',
    );
  }

  Future<void> disconnect() async {
    _log('Ending session…');
    await _room?.localParticipant?.setMicrophoneEnabled(false);
    await _room?.disconnect();
    _room = null;
    // Keep the activity log, presence slug, and backend selection so the next
    // connect reuses them and the user can still read what happened.
    state = SessionState(
      presenceSlug: state.presenceSlug,
      activityLog: state.activityLog,
      selectedBackend: state.selectedBackend,
    );
  }

  void _handleDataMessage(List<int> data) {
    try {
      final jsonStr = utf8.decode(data);
      final json = jsonDecode(jsonStr) as Map<String, dynamic>;
      final type = json['type'] as String?;

      switch (type) {
        case 'agent.state':
          final s = json['state'] as String? ?? 'listening';
          _log('Agent state → $s');
          state = state.copyWith(agentState: _parseAgentState(s));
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

final sessionProvider =
    NotifierProvider<SessionNotifier, SessionState>(SessionNotifier.new);

// ---- Screen ----------------------------------------------------------------

class SessionScreen extends ConsumerStatefulWidget {
  const SessionScreen({super.key});

  @override
  ConsumerState<SessionScreen> createState() => _SessionScreenState();
}

class _SessionScreenState extends ConsumerState<SessionScreen> {
  bool _isMicHeld = false;

  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(sessionProvider.notifier).restoreSession());
  }

  Future<void> _openBackendSelector(BuildContext context) async {
    final notifier = ref.read(sessionProvider.notifier);
    final selection = await Navigator.of(context).push<BackendSelection>(
      MaterialPageRoute(builder: (_) => const BackendSelectorScreen()),
    );
    if (selection != null) {
      await notifier.setBackend(selection.backend);
      await notifier.setPresenceSlug(selection.profile.slug);
    } else {
      // The user may have switched backend but backed out of the profile list
      // — re-sync so the new selection takes effect.
      await notifier.restoreSession();
    }
  }

  Future<void> _openDebugDrawer(BuildContext context, SessionState sess) {
    return openDebugDrawer(
      context,
      backend: sess.selectedBackend,
      presenceSlug: sess.presenceSlug,
      onOpenBackendSelector: () => _openBackendSelector(context),
      activityLog: sess.activityLog,
    );
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(sessionProvider);
    final notifier = ref.read(sessionProvider.notifier);
    final colors = context.aColors;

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
              child: Center(
                child: _AgentStateIndicator(state: sess.agentState),
              ),
            ),

            if (sess.errorMessage != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(
                  sess.errorMessage!,
                  style: context.aText.bodySmall?.copyWith(
                    color: colors.error,
                  ),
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

            if (sess.agentState == AgentState.idle)
              _ConnectButton(onTap: () => notifier.connect())
            else if (sess.agentState == AgentState.connecting)
              const _ConnectButton(onTap: null, loading: true)
            else
              _MicButton(
                isHeld: _isMicHeld,
                enabled: sess.agentState == AgentState.listening,
                onHoldStart: () {
                  setState(() => _isMicHeld = true);
                  notifier.sendPttStart();
                },
                onHoldEnd: () {
                  setState(() => _isMicHeld = false);
                  notifier.sendPttEnd();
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

class _AgentStateIndicator extends StatelessWidget {
  final AgentState state;
  const _AgentStateIndicator({required this.state});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    final (icon, label, color) = switch (state) {
      AgentState.idle => (Icons.power_settings_new, 'Tap to begin', colors.textTertiary),
      AgentState.connecting => (Icons.sync, 'Connecting…', colors.warning),
      AgentState.listening => (Icons.hearing, 'Listening', colors.accent),
      AgentState.thinking => (Icons.psychology, 'Thinking…', colors.highlight),
      AgentState.deciding => (Icons.hearing_disabled, 'Deciding…', colors.warning),
      AgentState.heardButSilent => (Icons.mic_off, 'Heard — quiet', colors.textTertiary),
      AgentState.speaking => (Icons.volume_up, 'Speaking', colors.accentMuted),
      AgentState.error => (Icons.error_outline, 'Error', colors.error),
    };

    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(icon, size: 64, color: color),
        const SizedBox(height: 12),
        Text(
          label,
          style: context.aText.titleMedium?.copyWith(
            color: color,
            fontWeight: FontWeight.w300,
          ),
        ),
      ],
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
  const _ConnectButton({required this.onTap, this.loading = false});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;

    return APressable(
      onTap: onTap,
      loading: loading,
      semanticLabel: 'Connect and begin session',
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

class _MicButton extends StatelessWidget {
  final bool isHeld;
  final bool enabled;
  final VoidCallback onHoldStart;
  final VoidCallback onHoldEnd;

  const _MicButton({
    required this.isHeld,
    required this.enabled,
    required this.onHoldStart,
    required this.onHoldEnd,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;

    final activeColor = isHeld ? colors.accentMuted : colors.accent;
    final disabledColor = colors.textTertiary;

    return APressable(
      enabled: enabled,
      pressedScale: 1.0, // isHeld grow already provides feedback below.
      onLongPressStart: (_) => onHoldStart(),
      onLongPressEnd: (_) => onHoldEnd(),
      semanticLabel: 'Hold to talk',
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 150),
        width: isHeld ? 140 : 120,
        height: isHeld ? 140 : 120,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: enabled ? activeColor : disabledColor,
          boxShadow: (enabled && !isHeld) ? effects.accentGlow : null,
        ),
        child: Icon(
          isHeld ? Icons.mic : Icons.mic_none,
          size: 48,
          color: colors.textOnAccent,
        ),
      ),
    );
  }
}
