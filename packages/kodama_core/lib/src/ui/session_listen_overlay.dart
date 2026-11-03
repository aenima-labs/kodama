import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../client/listen_mode_service.dart';
import '../client/session/agent_state.dart';
import '../client/session/session_notifier.dart';
import 'listen_button.dart';
import 'listen_button_position.dart';

/// Counts [PopupRoute]s on the root navigator (debug sheets, dialogs).
///
/// [SessionListenOverlay] sits in the app's `builder`, above the navigator,
/// so a listen button in this stack would otherwise cover those sheets.
/// Hiding while a popup is up lets the sheet sit on top. Register this as a
/// navigator observer in each app.
final popupRouteObserver = PopupRouteObserver();

class PopupRouteObserver extends NavigatorObserver {
  final count = ValueNotifier<int>(0);

  void _delta(Route<dynamic> route, int d) {
    if (route is! PopupRoute) return;
    count.value = (count.value + d).clamp(0, 1000);
  }

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      _delta(route, 1);

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      _delta(route, -1);

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      _delta(route, -1);

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) {
    if (oldRoute != null) _delta(oldRoute, -1);
    if (newRoute != null) _delta(newRoute, 1);
  }
}

/// The mic accepts a hold or a tap for the whole live session.
///
/// Thinking, deciding, and a quiet turn used to leave the button on screen
/// but ignore the press, so a hold that landed between agent states did
/// nothing. It stays disabled when the session is paused or has failed,
/// because the microphone is not in the room then.
bool listenButtonEnabled(AgentState state) => switch (state) {
  AgentState.listening ||
  AgentState.thinking ||
  AgentState.deciding ||
  AgentState.heardButSilent ||
  AgentState.speaking => true,
  _ => false,
};

/// App-wide overlay installed via the app's `builder`, so it renders above
/// *every* route rather than only inside the session screen. It hosts the
/// listen button (the mic hold/tap gate) wherever a voice session is live and
/// publishes the device's listen mode to the agent.
///
/// [layers] are extra widgets stacked under the listen button (the donor's
/// onboarding progress pill).
class SessionListenOverlay extends ConsumerStatefulWidget {
  const SessionListenOverlay({
    super.key,
    required this.child,
    this.layers = const [],
  });

  final Widget child;
  final List<Widget> layers;

  @override
  ConsumerState<SessionListenOverlay> createState() =>
      _SessionListenOverlayState();
}

class _SessionListenOverlayState extends ConsumerState<SessionListenOverlay> {
  @override
  void initState() {
    super.initState();
    popupRouteObserver.count.addListener(_onPopupCount);
    Future.microtask(() {
      if (!mounted) return;
      ref.read(listenButtonPositionProvider.notifier).restore();
      ref.read(listenModeProvider.notifier).restore();
    });
  }

  @override
  void dispose() {
    popupRouteObserver.count.removeListener(_onPopupCount);
    super.dispose();
  }

  void _onPopupCount() {
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(sessionProvider);
    final notifier = ref.read(sessionProvider.notifier);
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

    final showListenButton =
        listenMode.isManual &&
        sess.agentState != AgentState.idle &&
        sess.agentState != AgentState.discovering &&
        sess.agentState != AgentState.connecting &&
        sess.agentState != AgentState.error &&
        popupRouteObserver.count.value == 0;

    return Stack(
      fit: StackFit.expand,
      clipBehavior: Clip.none,
      children: [
        widget.child,
        ...widget.layers,
        if (showListenButton)
          DraggableListenButton(
            mode: listenMode,
            armed: sess.listenArmed,
            enabled: listenButtonEnabled(sess.agentState),
            position: ref.watch(listenButtonPositionProvider),
            onPositionChanged: (position) => ref
                .read(listenButtonPositionProvider.notifier)
                .moveTo(position),
            onStart: () {
              notifier.setListenArmed(true);
              notifier.sendListenStart();
            },
            onEnd: () {
              notifier.setListenArmed(false);
              notifier.sendListenEnd();
            },
          ),
      ],
    );
  }
}
