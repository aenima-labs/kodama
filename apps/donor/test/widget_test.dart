import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:kodama_donor/main.dart';
import 'package:kodama_donor/screen/donor_screen.dart';
import 'package:kodama_donor/screen/lock_screen.dart';
import 'package:kodama_donor/ui/hold_gesture.dart';
import 'package:kodama_donor/ui/whirlwind/whirlwind.dart';

void main() {
  testWidgets('App smoke test — idle state shows the wordless lock screen',
      (WidgetTester tester) async {
    // KodamaDonorApp itself doesn't include ProviderScope (that's in main());
    // wrap it here so Riverpod providers can resolve.
    await tester.pumpWidget(const ProviderScope(child: KodamaDonorApp()));
    // Idle (the default state) is rendered as the lock screen — no "Begin"
    // button, no title text, nothing to read.
    expect(find.byType(LockScreen), findsOneWidget);
    expect(find.text('Begin'), findsNothing);
  });

  testWidgets('DonorScreen renders the lock screen when idle',
      (WidgetTester tester) async {
    await tester.pumpWidget(
      const ProviderScope(
        child: MaterialApp(home: DonorScreen()),
      ),
    );
    expect(find.byType(LockScreen), findsOneWidget);
  });

  group('HoldToTrigger', () {
    testWidgets('completing the hold calls onComplete once',
        (WidgetTester tester) async {
      var completed = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: HoldToTrigger(
            duration: const Duration(milliseconds: 200),
            onComplete: () => completed++,
            builder: (context, progress) =>
                SizedBox(width: 100, height: 100, child: Text('$progress')),
          ),
        ),
      );

      final gesture = await tester.startGesture(
        tester.getCenter(find.byType(HoldToTrigger)),
      );
      await tester.pump(); // let the tap recognizer resolve onTapDown
      await tester.pump(const Duration(milliseconds: 250));
      expect(completed, 1);
      await gesture.up();
    });

    testWidgets('releasing early does not call onComplete',
        (WidgetTester tester) async {
      var completed = 0;
      await tester.pumpWidget(
        MaterialApp(
          home: HoldToTrigger(
            duration: const Duration(milliseconds: 400),
            onComplete: () => completed++,
            builder: (context, progress) =>
                SizedBox(width: 100, height: 100, child: Text('$progress')),
          ),
        ),
      );

      final gesture = await tester.startGesture(
        tester.getCenter(find.byType(HoldToTrigger)),
      );
      await tester.pump(); // let the tap recognizer resolve onTapDown
      await tester.pump(const Duration(milliseconds: 50));
      await gesture.up();
      await tester.pump(const Duration(milliseconds: 500));
      expect(completed, 0);
    });
  });

  group('Whirlwind', () {
    for (final mood in SessionMood.values) {
      testWidgets('renders without error for mood $mood',
          (WidgetTester tester) async {
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: Center(child: Whirlwind(mood: mood, amplitude: 0.4)),
            ),
          ),
        );
        await tester.pump(const Duration(milliseconds: 100));
        expect(tester.takeException(), isNull);
      });
    }
  });
}
