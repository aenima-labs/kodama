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
  });

  final DonorPane pane;

  /// Instrument `ref` for [DonorPane.questionnaire], or null to load
  /// whatever the backend considers current.
  final String? formRef;

  /// True when the questionnaire pane is showing a completed sitting,
  /// not the live frontier form. [ensureAvailable] must not yank the donor
  /// back to overview in that case.
  final bool viewingPastForm;

  DonorPaneState copyWith({
    DonorPane? pane,
    String? formRef,
    bool? viewingPastForm,
    bool clearFormRef = false,
  }) =>
      DonorPaneState(
        pane: pane ?? this.pane,
        formRef: clearFormRef ? null : (formRef ?? this.formRef),
        viewingPastForm: viewingPastForm ?? this.viewingPastForm,
      );
}

class DonorPaneNotifier extends Notifier<DonorPaneState> {
  @override
  DonorPaneState build() => const DonorPaneState();

  void select(DonorPane pane) {
    state = DonorPaneState(
      pane: pane,
      formRef: pane == DonorPane.questionnaire ? state.formRef : null,
      viewingPastForm:
          pane == DonorPane.questionnaire ? state.viewingPastForm : false,
    );
  }

  void openForm({String? ref, bool past = false}) {
    state = DonorPaneState(
      pane: DonorPane.questionnaire,
      formRef: ref,
      viewingPastForm: past,
    );
  }

  void openAsk() {
    state = const DonorPaneState(pane: DonorPane.ask);
  }

  /// Switch to the pane that matches a live onboarding snapshot.
  void showForProgress(OnboardingProgress progress) {
    if (progress.complete) return;
    if (progress.isAsk) {
      openAsk();
      return;
    }
    if (progress.isForm) {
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
    } else if (pane == DonorPane.ask && !askCurrent) {
      select(DonorPane.selfPortrait);
    }
  }
}

final donorPaneProvider =
    NotifierProvider<DonorPaneNotifier, DonorPaneState>(DonorPaneNotifier.new);
