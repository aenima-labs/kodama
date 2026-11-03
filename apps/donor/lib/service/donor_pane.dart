import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'onboarding_service.dart';

/// Pages reachable from the persistent right-edge rail on lock and session.
enum DonorPane {
  presence,
  selfPortrait,
  questionnaire,
  ask,
  knowledgeBase,
  transcript,
  listening,
  modelSettings,
  pairBrowser,
  presenceVisual,
  activity,
}

extension DonorPaneX on DonorPane {
  bool get isOnboarding =>
      this == DonorPane.selfPortrait ||
      this == DonorPane.questionnaire ||
      this == DonorPane.ask;

  bool get isUtility =>
      this == DonorPane.listening ||
      this == DonorPane.modelSettings ||
      this == DonorPane.pairBrowser ||
      this == DonorPane.presenceVisual ||
      this == DonorPane.activity;
}

class DonorPaneState {
  const DonorPaneState({
    this.pane = DonorPane.presence,
    this.formRef,
    this.viewingPastForm = false,
    this.askNodeId,
  });

  final DonorPane pane;

  /// Instrument `ref` for [DonorPane.questionnaire], or null to load
  /// whatever the backend considers current.
  final String? formRef;

  /// True when the questionnaire pane is showing a completed sitting,
  /// not the live frontier form. [ensureAvailable] must not yank the donor
  /// back to overview in that case.
  final bool viewingPastForm;

  /// Ask step shown by [DonorPane.ask] when the donor is changing an answer
  /// they already gave, or null for the current step. Like
  /// [viewingPastForm], it keeps [DonorPaneNotifier.ensureAvailable] from
  /// closing the pane when no ask step is current.
  final String? askNodeId;

  DonorPaneState copyWith({
    DonorPane? pane,
    String? formRef,
    bool? viewingPastForm,
    bool clearFormRef = false,
  }) => DonorPaneState(
    pane: pane ?? this.pane,
    formRef: clearFormRef ? null : (formRef ?? this.formRef),
    viewingPastForm: viewingPastForm ?? this.viewingPastForm,
    askNodeId: askNodeId,
  );
}

class DonorPaneNotifier extends Notifier<DonorPaneState> {
  @override
  DonorPaneState build() => const DonorPaneState();

  void select(DonorPane pane) {
    state = DonorPaneState(
      pane: pane,
      formRef: pane == DonorPane.questionnaire ? state.formRef : null,
      viewingPastForm: pane == DonorPane.questionnaire
          ? state.viewingPastForm
          : false,
      askNodeId: pane == DonorPane.ask ? state.askNodeId : null,
    );
  }

  void openForm({String? ref, bool past = false}) {
    state = DonorPaneState(
      pane: DonorPane.questionnaire,
      formRef: ref,
      viewingPastForm: past,
    );
  }

  /// Opens the current ask step, or with [nodeId] an earlier one to change.
  void openAsk({String? nodeId}) {
    state = DonorPaneState(pane: DonorPane.ask, askNodeId: nodeId);
  }

  /// Switch to the pane that matches a live onboarding snapshot.
  void showForProgress(OnboardingProgress progress) {
    if (progress.complete) return;
    if (progress.isAsk) {
      openAsk();
      return;
    }
    if (progress.opensQuestionnaire) {
      openForm(ref: progress.ref.isNotEmpty ? progress.ref : null);
      return;
    }
    select(DonorPane.selfPortrait);
  }

  /// If the current pane is a form/ask that is no longer available, fall
  /// back to the self-portrait overview.
  void ensureAvailable({required bool formCurrent, required bool askCurrent}) {
    final pane = state.pane;
    if (pane == DonorPane.questionnaire &&
        !formCurrent &&
        !state.viewingPastForm) {
      select(DonorPane.selfPortrait);
    } else if (pane == DonorPane.ask &&
        !askCurrent &&
        state.askNodeId == null) {
      select(DonorPane.selfPortrait);
    }
  }
}

final donorPaneProvider = NotifierProvider<DonorPaneNotifier, DonorPaneState>(
  DonorPaneNotifier.new,
);

/// What the session overlay should do for one progress update.
class AutoNavigate {
  const AutoNavigate({
    this.rememberNodeId,
    this.open,
    this.clearRemembered = false,
  });

  /// Node to treat as already auto-opened, so later ticks of the same step
  /// do not pull the donor back.
  final String? rememberNodeId;

  /// Progress to pass to [DonorPaneNotifier.showForProgress], when the pane
  /// should change.
  final OnboardingProgress? open;

  final bool clearRemembered;
}

/// Decides whether a live onboarding snapshot should switch panes.
///
/// A questionnaire — a form node, or a skippable intro that already carries
/// [OnboardingProgress.ref] — opens even when [current] is the self-portrait.
/// Other steps stay put while an onboarding pane is already showing.
/// [lastNodeId] suppresses a repeat open for the same step.
AutoNavigate decideAutoNavigate({
  required OnboardingProgress? progress,
  required DonorPaneState current,
  required String? lastNodeId,
  required bool onboardingScreenOpen,
}) {
  if (progress == null) {
    return const AutoNavigate(clearRemembered: true);
  }
  if (progress.complete || onboardingScreenOpen) {
    return const AutoNavigate();
  }
  final nodeId = progress.nodeId;
  if (nodeId.isEmpty || nodeId == lastNodeId) {
    return const AutoNavigate();
  }
  if (current.pane.isOnboarding && !progress.opensQuestionnaire) {
    return const AutoNavigate();
  }
  if (progress.opensQuestionnaire &&
      current.pane == DonorPane.questionnaire &&
      !current.viewingPastForm &&
      _sameLiveForm(current.formRef, progress.ref)) {
    return AutoNavigate(rememberNodeId: nodeId);
  }
  return AutoNavigate(rememberNodeId: nodeId, open: progress);
}

bool _sameLiveForm(String? currentRef, String progressRef) {
  if (progressRef.isEmpty) return true;
  return currentRef == null || currentRef == progressRef;
}
