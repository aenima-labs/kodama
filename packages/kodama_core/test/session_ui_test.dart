import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/src/ui/ink/paper_grain.dart';
import 'package:kodama_core/src/ui/presence/presence_drive.dart';
import 'package:kodama_core/ui.dart';

void main() {
  testWidgets('LockScreen renders the tree and the identity cluster', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        home: LockScreen(
          onUnlock: () {},
          presenceName: 'Arnold',
          houseLabel: 'Dev',
        ),
      ),
    );
    expect(find.byType(BonsaiStardust), findsOneWidget);
    expect(find.text('KODAMA'), findsNothing);
    expect(find.text('Arnold'), findsOneWidget);
    expect(find.text('Dev'), findsOneWidget);
  });

  testWidgets('LockScreen writes KODAMA under the tree then unlocks', (
    WidgetTester tester,
  ) async {
    var unlocked = 0;
    await tester.pumpWidget(
      MaterialApp(home: LockScreen(onUnlock: () => unlocked++)),
    );

    final gesture = await tester.startGesture(
      tester.getCenter(find.byType(HoldToTrigger)),
    );
    await tester.pump();
    await tester.pump(KMotion.draw + const Duration(milliseconds: 100));
    await tester.pump();
    expect(unlocked, 0);
    await tester.pump(KMotion.wordmarkFade);
    expect(find.text('KODAMA'), findsOneWidget);
    expect(find.byType(BonsaiStardust), findsOneWidget);
    await tester.pump(const Duration(seconds: 2));
    await tester.pump();
    expect(unlocked, 1);
    expect(find.text('KODAMA'), findsNothing);
    await gesture.up();
  });

  group('HoldToTrigger', () {
    testWidgets('completing the hold calls onComplete once', (
      WidgetTester tester,
    ) async {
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
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 250));
      expect(completed, 1);
      await gesture.up();
    });

    testWidgets('releasing early does not call onComplete', (
      WidgetTester tester,
    ) async {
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
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      await gesture.up();
      await tester.pump(const Duration(milliseconds: 500));
      expect(completed, 0);
    });
  });

  group('PresenceVisual', () {
    for (final style in PresenceStyle.values) {
      for (final mood in SessionMood.values) {
        testWidgets(
          '${style.name} renders without error for mood ${mood.name}',
          (WidgetTester tester) async {
            await tester.pumpWidget(
              MaterialApp(
                home: Scaffold(
                  body: PresenceVisual(
                    style: style,
                    mood: mood,
                    amplitude: 0.4,
                    errorTint: mood == SessionMood.error,
                  ),
                ),
              ),
            );
            await tester.pump(const Duration(milliseconds: 100));
            await tester.pump(const Duration(milliseconds: 100));
            expect(tester.takeException(), isNull);
          },
        );
      }
    }

    testWidgets('ink ensō paints every mood at silence and at voice', (
      WidgetTester tester,
    ) async {
      for (final mood in SessionMood.values) {
        for (final voice in [0.0, 0.6]) {
          await tester.pumpWidget(
            MaterialApp(
              home: Scaffold(
                body: PresenceVisual(
                  style: PresenceStyle.inkEnso,
                  mood: mood,
                  amplitude: voice,
                  errorTint: mood == SessionMood.error,
                ),
              ),
            ),
          );
          await tester.pump(const Duration(milliseconds: 80));
          expect(tester.takeException(), isNull, reason: '$mood @ $voice');
        }
      }
    });

    testWidgets('cross-fades to the new mood without throwing', (
      WidgetTester tester,
    ) async {
      Widget build(SessionMood mood) => MaterialApp(
        home: Scaffold(
          body: PresenceVisual(style: PresenceStyle.inkEnso, mood: mood),
        ),
      );

      await tester.pumpWidget(build(SessionMood.listening));
      await tester.pump(const Duration(milliseconds: 200));
      await tester.pumpWidget(build(SessionMood.speaking));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 400));
      expect(tester.takeException(), isNull);
    });
  });

  group('PresenceStyle', () {
    test('resolves persisted names and falls back on unknown ones', () {
      expect(PresenceStyle.fromName('sumiInk'), PresenceStyle.sumiInk);
      expect(PresenceStyle.fromName('inkEnso'), PresenceStyle.inkEnso);
      expect(
        PresenceStyle.fromName('bonsaiStardust'),
        PresenceStyle.bonsaiStardust,
      );
      expect(PresenceStyle.fromName('glyphRain'), PresenceStyle.fallback);
      expect(PresenceStyle.fromName('bonsai'), PresenceStyle.fallback);
      expect(PresenceStyle.fromName(null), PresenceStyle.fallback);
    });
  });

  group('PresenceDrive stardust wind', () {
    test('weights follow the mood', () {
      final dormant = PresenceDrive.forMood(SessionMood.dormant);
      final idle = PresenceDrive.forMood(SessionMood.idle);
      final waking = PresenceDrive.forMood(SessionMood.waking);
      final listening = PresenceDrive.forMood(SessionMood.listening);
      final thinking = PresenceDrive.forMood(SessionMood.thinking);
      final deciding = PresenceDrive.forMood(SessionMood.deciding);
      final speaking = PresenceDrive.forMood(SessionMood.speaking);
      final error = PresenceDrive.forMood(SessionMood.error);

      expect(dormant.orbit, 0);
      expect(dormant.blow, 0);
      expect(dormant.lift, 0);
      expect(dormant.speech, 0);
      expect(dormant.drift, greaterThan(0));
      expect(dormant.density, lessThan(idle.density));

      expect(waking.lift, 1);
      expect(waking.orbit, greaterThan(idle.orbit));
      expect(waking.density, greaterThan(dormant.density));
      expect(waking.drift, lessThan(dormant.drift));

      expect(listening.density, idle.density);
      expect(listening.orbit, closeTo(idle.orbit * 0.25, 0.001));
      expect(listening.orbit, greaterThan(0));
      expect(listening.speech, 0);

      expect(thinking.blow, greaterThan(0));
      expect(thinking.orbit, 0);
      expect(thinking.density, greaterThan(idle.density));

      expect(deciding.blow, greaterThan(0));
      expect(deciding.blow, lessThan(thinking.blow));
      expect(deciding.density, idle.density);

      expect(speaking.speech, 1);
      expect(speaking.density, greaterThan(thinking.density));
      expect(speaking.orbit, greaterThan(idle.orbit));

      for (final mood in [
        SessionMood.heardButSilent,
        SessionMood.interrupted,
      ]) {
        final dust = PresenceDrive.forMood(mood);
        expect(dust.drift, idle.drift, reason: mood.name);
        expect(dust.orbit, idle.orbit, reason: mood.name);
        expect(dust.blow, idle.blow, reason: mood.name);
        expect(dust.lift, idle.lift, reason: mood.name);
        expect(dust.density, idle.density, reason: mood.name);
        expect(dust.speech, 0, reason: mood.name);
      }

      expect(error.drift, 0);
      expect(error.orbit, 0);
      expect(error.blow, 0);
      expect(error.lift, 0);
      expect(error.speech, 0);
      expect(error.density, greaterThan(0));
    });
  });

  test('paperGrain is deterministic and in 0..1', () {
    expect(paperGrain(12.5, 8.25), paperGrain(12.5, 8.25));
    expect(paperGrain(0, 0), inInclusiveRange(0.0, 1.0));
    expect(paperGrain(12.5, 8.25), inInclusiveRange(0.0, 1.0));
    expect(paperGrain(12.5, 8.25), isNot(equals(paperGrain(40, 1))));
  });
}
