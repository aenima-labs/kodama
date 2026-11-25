import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/testing.dart';

void main() {
  late FakeScreenAwake screen;
  late bool audible;
  late ConversationAwake guard;

  setUp(() {
    screen = FakeScreenAwake();
    audible = false;
    guard = ConversationAwake(
      audible: () => audible,
      apply: screen.call,
      quietAfter: const Duration(seconds: 30),
    );
  });

  testWidgets('starting holds the screen; quiet on both sides releases it', (
    tester,
  ) async {
    guard.setActive(true);
    expect(screen.calls, [true]);

    await tester.pump(const Duration(seconds: 29));
    expect(screen.awake, isTrue);
    await tester.pump(const Duration(seconds: 1));
    expect(screen.calls, [true, false]);

    // Still quiet: nothing more to do.
    await tester.pump(const Duration(minutes: 2));
    expect(screen.calls, [true, false]);
    guard.dispose();
  });

  testWidgets('a voice heard while sampling keeps the screen on', (
    tester,
  ) async {
    guard.setActive(true);
    audible = true;
    await tester.pump(const Duration(minutes: 5));
    expect(screen.calls, [true]);

    audible = false;
    await tester.pump(const Duration(seconds: 29));
    expect(screen.awake, isTrue);
    await tester.pump(const Duration(seconds: 2));
    expect(screen.calls, [true, false]);

    // Speech after the release holds the screen again.
    audible = true;
    await tester.pump(const Duration(seconds: 1));
    expect(screen.calls, [true, false, true]);

    guard.dispose();
    expect(screen.calls, [true, false, true, false]);
  });

  testWidgets('heard() restarts the quiet countdown', (tester) async {
    guard.setActive(true);
    await tester.pump(const Duration(seconds: 20));
    guard.heard();
    await tester.pump(const Duration(seconds: 20));
    expect(screen.awake, isTrue);
    await tester.pump(const Duration(seconds: 10));
    expect(screen.calls, [true, false]);
    guard.dispose();
  });

  testWidgets('stopping releases at once and ignores later speech', (
    tester,
  ) async {
    guard.setActive(true);
    guard.setActive(false);
    expect(screen.calls, [true, false]);

    guard.heard();
    audible = true;
    await tester.pump(const Duration(minutes: 1));
    expect(screen.calls, [true, false]);
  });
}
