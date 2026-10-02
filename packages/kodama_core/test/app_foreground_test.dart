import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

void main() {
  late ProviderContainer container;
  late List<bool> seen;

  AppForegroundNotifier notifier() =>
      container.read(appForegroundProvider.notifier);

  setUp(() {
    container = ProviderContainer();
    seen = [];
    container.listen<bool>(
      appForegroundProvider,
      (_, next) => seen.add(next),
      fireImmediately: true,
    );
  });

  tearDown(() => container.dispose());

  testWidgets('an inactive flicker does not count as background', (
    tester,
  ) async {
    notifier().onLifecycleState(AppLifecycleState.inactive);
    await tester.pump(const Duration(milliseconds: 100));
    notifier().onLifecycleState(AppLifecycleState.resumed);
    await tester.pump(const Duration(milliseconds: 500));
    expect(seen, [true]);
  });

  testWidgets('a lasting inactive becomes background', (tester) async {
    notifier().onLifecycleState(AppLifecycleState.inactive);
    await tester.pump(AppForegroundNotifier.inactiveDebounce);
    expect(container.read(appForegroundProvider), isFalse);
  });

  testWidgets('hidden and paused are background immediately', (tester) async {
    notifier().onLifecycleState(AppLifecycleState.inactive);
    notifier().onLifecycleState(AppLifecycleState.hidden);
    expect(container.read(appForegroundProvider), isFalse);

    notifier().onLifecycleState(AppLifecycleState.resumed);
    notifier().onLifecycleState(AppLifecycleState.paused);
    expect(seen, [true, false, true, false]);
    await tester.pump(const Duration(milliseconds: 500));
    expect(seen, [true, false, true, false]);
  });
}
