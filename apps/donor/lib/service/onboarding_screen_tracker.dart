import 'package:flutter_riverpod/flutter_riverpod.dart';

/// How many self-portrait screens (status list / questionnaire / ask form)
/// are currently pushed on top of the navigation stack.
///
/// A counter rather than a bool so nested pushes (status list →
/// questionnaire → back to status list) don't cause `GlobalSessionOverlay`'s
/// progress pill to reappear behind a self-portrait screen that's still
/// open — each screen increments on mount and decrements on dispose.
class OnboardingScreenOpenCountNotifier extends Notifier<int> {
  @override
  int build() => 0;

  // Both callers defer these onto a microtask (Riverpod disallows
  // synchronous provider writes from a widget's initState/dispose, since
  // those always run mid-teardown/build). By the time a deferred call
  // actually runs, the whole app — including this provider — can already be
  // gone (e.g. app/test teardown), so guard with `ref.mounted` rather than
  // letting that be an uncaught error.
  void increment() {
    if (!ref.mounted) return;
    state++;
  }

  void decrement() {
    if (!ref.mounted) return;
    state--;
  }
}

final onboardingScreenOpenCountProvider =
    NotifierProvider<OnboardingScreenOpenCountNotifier, int>(
      OnboardingScreenOpenCountNotifier.new,
    );
