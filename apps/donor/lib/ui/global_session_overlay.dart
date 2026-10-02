import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

import '../screen/donor_screen.dart';
import '../service/donor_pane.dart';
import '../service/onboarding_labels.dart';
import '../service/onboarding_screen_tracker.dart';
import '../service/onboarding_service.dart';
import 'donor_pane_shell.dart';

/// Counts [PopupRoute]s on the root navigator (debug drawer, dialogs).
///
/// [GlobalSessionOverlay] sits in `MaterialApp.router`'s `builder`, above
/// the navigator, so a listen button in this stack would otherwise cover
/// those sheets. Hiding while a popup is up lets the debug menu sit on top.
final popupRouteObserver = _PopupRouteObserver();

class _PopupRouteObserver extends NavigatorObserver {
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

/// App-wide overlay installed via `MaterialApp.router`'s `builder`, so it
/// renders above *every* route rather than only inside `DonorScreen`:
///
/// - The listen button (mic hold/tap gate) is now visible everywhere a
///   voice session is live, not just on the conversation screen.
/// - A small progress pill surfaces the live onboarding node (ask or
///   questionnaire form) on top of the presence pane. It hides itself
///   while a self-portrait pane is already showing.
/// - The matching pane opens automatically the first time a new onboarding
///   step goes live. Reaching the questionnaire opens that pane even if the
///   donor is already on the self-portrait (see [_maybeAutoNavigate]).
class GlobalSessionOverlay extends ConsumerStatefulWidget {
  const GlobalSessionOverlay({super.key, required this.child});

  final Widget child;

  @override
  ConsumerState<GlobalSessionOverlay> createState() =>
      _GlobalSessionOverlayState();
}

class _GlobalSessionOverlayState extends ConsumerState<GlobalSessionOverlay> {
  /// The last live progress `nodeId` we auto-opened a pane for, so a donor
  /// who deliberately leaves that pane while the same step is still
  /// active isn't yanked back into it on every `onboarding.progress` tick
  /// (e.g. an answered-count update for the same question). Cleared whenever
  /// live progress goes away (session ends/disconnects), so the same node
  /// reappearing in a later session still auto-opens.
  String? _lastAutoNavigatedNodeId;

  @override
  void initState() {
    super.initState();
    popupRouteObserver.count.addListener(_onPopupCount);
    Future.microtask(
      () => ref.read(listenButtonPositionProvider.notifier).restore(),
    );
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
    final sess = ref.watch(donorProvider);
    final notifier = ref.read(donorProvider.notifier);
    final listenMode = ref.watch(listenModeProvider);
    final onboardingScreenOpen =
        ref.watch(onboardingScreenOpenCountProvider) > 0;

    ref.listen<ListenMode>(listenModeProvider, (prev, next) {
      notifier.publishListenMode(next);
      if (!next.isManual && ref.read(donorProvider).listenArmed) {
        notifier.setListenArmed(false);
      }
    });
    ref.listen<DonorState>(donorProvider.select((s) => s.donorState), (
      prev,
      next,
    ) {
      if (next == DonorState.listening && prev != DonorState.listening) {
        notifier.publishListenMode(ref.read(listenModeProvider));
      }
    });
    ref.listen<OnboardingProgress?>(
      donorProvider.select((s) => s.onboardingProgress),
      (prev, next) => _maybeAutoNavigate(context, next),
    );

    final progress = sess.onboardingProgress;
    final onboardingPane = ref.watch(donorPaneProvider).pane.isOnboarding;
    final showProgressPill =
        progress != null &&
        !progress.complete &&
        !onboardingScreenOpen &&
        !onboardingPane;

    final showListenButton =
        listenMode.isManual &&
        sess.donorState != DonorState.idle &&
        sess.donorState != DonorState.discovering &&
        sess.donorState != DonorState.connecting &&
        sess.donorState != DonorState.error &&
        popupRouteObserver.count.value == 0;

    return Stack(
      fit: StackFit.expand,
      clipBehavior: Clip.none,
      children: [
        widget.child,
        if (showProgressPill)
          Positioned(
            top: 0,
            left: 8,
            right: DonorPaneShell.chromeInset + 8,
            child: SafeArea(
              bottom: false,
              child: Padding(
                padding: const EdgeInsets.only(top: 8),
                child: _OnboardingProgressPill(
                  progress: progress,
                  onTap: () => _openProgressTarget(ref, progress),
                ),
              ),
            ),
          ),
        if (showListenButton)
          DraggableListenButton(
            mode: listenMode,
            armed: sess.listenArmed,
            enabled:
                sess.donorState == DonorState.listening ||
                sess.donorState == DonorState.speaking,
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

  void _openProgressTarget(WidgetRef ref, OnboardingProgress progress) {
    _lastAutoNavigatedNodeId = progress.nodeId.isNotEmpty
        ? progress.nodeId
        : null;
    ref.read(donorPaneProvider.notifier).showForProgress(progress);
  }

  /// Auto-opens the pane for a newly live onboarding step. A questionnaire
  /// (including the skippable intro that leads into the form) switches in
  /// even from the self-portrait. The same node ticking again does not pull
  /// the donor back after they leave.
  void _maybeAutoNavigate(BuildContext context, OnboardingProgress? progress) {
    final decision = decideAutoNavigate(
      progress: progress,
      current: ref.read(donorPaneProvider),
      lastNodeId: _lastAutoNavigatedNodeId,
      onboardingScreenOpen: ref.read(onboardingScreenOpenCountProvider) > 0,
    );
    if (decision.clearRemembered) {
      _lastAutoNavigatedNodeId = null;
    } else if (decision.rememberNodeId != null) {
      _lastAutoNavigatedNodeId = decision.rememberNodeId;
    }
    final open = decision.open;
    if (open != null) {
      ref.read(donorPaneProvider.notifier).showForProgress(open);
    }
  }
}

class _OnboardingProgressPill extends StatelessWidget {
  const _OnboardingProgressPill({required this.progress, required this.onTap});

  final OnboardingProgress progress;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final label = progress.isAsk
        ? friendlyAskTitle(progress.nodeId)
        : progress.ref.isNotEmpty
        ? friendlyFormTitle(progress.ref)
        : progress.nodeId.replaceAll('_', ' ');
    final counts =
        (!progress.isAsk && progress.answered != null && progress.total != null)
        ? ' · ${progress.answered}/${progress.total}'
        : '';
    final text = progress.isAsk ? 'Fill this in — $label' : label + counts;
    final icon = progress.isAsk
        ? Icons.edit_outlined
        : Icons.auto_stories_outlined;

    final ink = PaperPalette.of(context).text;
    return Material(
      color: ink.withValues(alpha: 0.12),
      borderRadius: BorderRadius.circular(12),
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(12),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, size: 18, color: ink),
              const SizedBox(width: 8),
              Flexible(
                child: Text(
                  text,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: ink, fontSize: 13),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
