import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:aenima_brand/aenima_brand.dart';
import 'package:kodama_core/ui.dart';

import '../service/donor_live.dart';
import '../service/donor_pane.dart';
import '../service/onboarding_labels.dart';
import '../service/onboarding_screen_tracker.dart';
import '../service/onboarding_service.dart';
import 'donor_pane_shell.dart';

/// App-wide overlay installed via `MaterialApp.router`'s `builder`, so it
/// renders above *every* route rather than only inside `DonorScreen`:
///
/// - The shared [SessionListenOverlay] hosts the listen button (mic hold/tap
///   gate) everywhere a voice session is live.
/// - A small progress pill surfaces the live onboarding node (ask or
///   questionnaire form) on top of the presence pane. It hides itself
///   while a self-portrait pane is already showing.
/// - The matching pane opens automatically the first time a new onboarding
///   step goes live. Reaching the questionnaire opens that pane even if the
///   donor is already on the self-portrait (see [_maybeAutoNavigate]).
class GlobalSessionOverlay extends StatelessWidget {
  const GlobalSessionOverlay({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return SessionListenOverlay(
      layers: const [_OnboardingLayer()],
      child: child,
    );
  }
}

class _OnboardingLayer extends ConsumerStatefulWidget {
  const _OnboardingLayer();

  @override
  ConsumerState<_OnboardingLayer> createState() => _OnboardingLayerState();
}

class _OnboardingLayerState extends ConsumerState<_OnboardingLayer> {
  /// The last live progress `nodeId` we auto-opened a pane for, so a donor
  /// who deliberately leaves that pane while the same step is still
  /// active isn't yanked back into it on every `onboarding.progress` tick
  /// (e.g. an answered-count update for the same question). Cleared whenever
  /// live progress goes away (session ends/disconnects), so the same node
  /// reappearing in a later session still auto-opens.
  String? _lastAutoNavigatedNodeId;

  @override
  Widget build(BuildContext context) {
    final progress = ref.watch(donorLiveProvider);
    final onboardingScreenOpen =
        ref.watch(onboardingScreenOpenCountProvider) > 0;

    ref.listen<OnboardingProgress?>(
      donorLiveProvider,
      (prev, next) => _maybeAutoNavigate(next),
    );

    final onboardingPane = ref.watch(donorPaneProvider).pane.isOnboarding;
    final showProgressPill =
        progress != null &&
        !progress.complete &&
        !onboardingScreenOpen &&
        !onboardingPane;
    if (!showProgressPill) {
      return const Positioned(left: 0, top: 0, child: SizedBox.shrink());
    }

    return Positioned(
      top: 0,
      left: 8,
      right: DonorPaneShell.chromeInset + 8,
      child: SafeArea(
        bottom: false,
        child: Padding(
          padding: const EdgeInsets.only(top: 8),
          child: _OnboardingProgressPill(
            progress: progress,
            onTap: () => _openProgressTarget(progress),
          ),
        ),
      ),
    );
  }

  void _openProgressTarget(OnboardingProgress progress) {
    _lastAutoNavigatedNodeId = progress.nodeId.isNotEmpty
        ? progress.nodeId
        : null;
    ref.read(donorPaneProvider.notifier).showForProgress(progress);
  }

  /// Auto-opens the pane for a newly live onboarding step. A questionnaire
  /// (including the skippable intro that leads into the form) switches in
  /// even from the self-portrait. The same node ticking again does not pull
  /// the donor back after they leave.
  void _maybeAutoNavigate(OnboardingProgress? progress) {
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

    final colors = context.aColors;
    return Material(
      color: colors.elevation4,
      borderRadius: BorderRadius.circular(12),
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(12),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, size: 18, color: colors.textPrimary),
              const SizedBox(width: 8),
              Flexible(
                child: Text(
                  text,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: colors.textPrimary, fontSize: 13),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
