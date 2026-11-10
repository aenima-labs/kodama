import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/src/ui/ink/paper_grain.dart';
import 'package:kodama_core/src/client/voice_envelope.dart';
import 'package:kodama_core/src/ui/presence/dust_drive.dart';
import 'package:kodama_core/src/ui/presence/presence_clock.dart';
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

  group('DustDrive', () {
    DustDrive dust(SessionMood mood) => DustDrive.forMood(mood);

    test('each mood moves the dust a different way', () {
      final idle = dust(SessionMood.idle);
      final listening = dust(SessionMood.listening);
      final deciding = dust(SessionMood.deciding);
      final thinking = dust(SessionMood.thinking);
      final speaking = dust(SessionMood.speaking);
      final interrupted = dust(SessionMood.interrupted);

      // Rest: a breathing sphere, no lanes.
      expect(idle.flow, 0);
      expect(idle.breath, greaterThan(0));
      // Listening draws in, speaking carries out.
      expect(listening.lane, lessThan(0));
      expect(speaking.lane, greaterThan(0));
      expect(listening.flow, 1);
      expect(speaking.flow, 1);
      // Only speaking is carried by Kodama's voice, only listening by the
      // listener's.
      expect(speaking.speech, 1);
      expect(listening.listen, 1);
      for (final mood in SessionMood.values) {
        if (mood != SessionMood.speaking) {
          expect(dust(mood).speech, 0, reason: mood.name);
        }
        if (mood != SessionMood.listening) {
          expect(dust(mood).listen, 0, reason: mood.name);
        }
      }
      // Thinking is the ring, and spins fastest. Deciding gathers a looser
      // band that does not turn but rocks; nothing else forms a ring.
      expect(thinking.ring, 1);
      expect(deciding.ring, inExclusiveRange(0.0, 1.0));
      expect(deciding.rock, 1);
      expect(thinking.rock, 0);
      for (final mood in SessionMood.values) {
        if (mood == SessionMood.thinking) continue;
        if (mood != SessionMood.deciding) {
          expect(dust(mood).ring, 0, reason: mood.name);
        }
        expect(dust(mood).spin, lessThan(thinking.spin), reason: mood.name);
      }
      // Deciding hangs; interrupted hangs and sinks.
      expect(deciding.hang, 1);
      expect(deciding.sink, 0);
      // Light tells them apart too: deciding is dim, cool and still, thinking
      // bright, warm, twinkling and sweeping the tree's sheen.
      expect(thinking.bright, greaterThan(deciding.bright));
      expect(thinking.warm, greaterThan(deciding.warm));
      expect(deciding.cool, greaterThan(thinking.cool));
      expect(thinking.sparkle, greaterThan(deciding.sparkle));
      expect(deciding.sheen, 0);
      expect(thinking.sheen, greaterThan(idle.sheen));
      // Listening runs cool, speaking warm.
      expect(listening.cool, greaterThan(speaking.cool));
      expect(speaking.warm, greaterThan(listening.warm));
      expect(interrupted.hang, 1);
      expect(interrupted.sink, 1);
      expect(interrupted.bright, lessThan(idle.bright));
      expect(dust(SessionMood.error).jitter, 1);
      expect(
        dust(SessionMood.dormant).density,
        lessThan(dust(SessionMood.speaking).density),
      );
    });

    test('approach eases each axis at its own rate and keeps holds', () {
      final from = DustDrive.forMood(SessionMood.thinking);
      final to = DustDrive.forMood(SessionMood.speaking);
      final step = from.approach(to, 0.15);
      double progress(DustAxis axis) =>
          (step[axis] - from[axis]) / (to[axis] - from[axis]);
      // Voice coupling lands faster than the ring dissolves.
      expect(progress(DustAxis.speech), greaterThan(progress(DustAxis.ring)));
      expect(progress(DustAxis.ring), inExclusiveRange(0.0, 1.0));

      final held = from.approach(
        DustDrive.forMood(SessionMood.interrupted),
        0.5,
        holds: DustDrive.holdsFor(SessionMood.interrupted),
      );
      expect(held.ring, from.ring);
      expect(held.hang, greaterThan(0.5));
    });
  });

  group('DustLatch', () {
    test('holds a short deciding for its minimum dwell', () {
      final latch = DustLatch(SessionMood.listening);
      expect(latch.step(SessionMood.deciding, 1.0), SessionMood.deciding);
      expect(latch.step(SessionMood.thinking, 1.3), SessionMood.deciding);
      expect(latch.step(SessionMood.thinking, 1.95), SessionMood.thinking);
    });

    test('speaking cuts a hold', () {
      final latch = DustLatch(SessionMood.listening);
      latch.step(SessionMood.deciding, 1.0);
      expect(latch.step(SessionMood.speaking, 1.1), SessionMood.speaking);
    });

    test('a blip of heard-but-silent still plays the whole nod', () {
      final latch = DustLatch(SessionMood.deciding);
      expect(
        latch.step(SessionMood.heardButSilent, 2.0),
        SessionMood.listening,
      );
      expect(latch.step(SessionMood.listening, 2.08), SessionMood.listening);
      expect(latch.nodAt(2.0), 0);
      expect(latch.nodAt(2.0 + DustLatch.nodSeconds / 2), closeTo(1, 1e-9));
      expect(latch.nodAt(2.0 + DustLatch.nodSeconds + 0.01), 0);
    });
  });

  group('VoiceEnvelope', () {
    test('normalises speech against its own floor and peak', () {
      var now = DateTime(2026, 11, 3);
      final env = VoiceEnvelope(now: () => now);
      void feed(double level) {
        env.feedAgent([level, level]);
        now = now.add(const Duration(milliseconds: 32));
      }

      // Web-like scale: silence ~0.2, speech 0.6–0.9.
      for (var i = 0; i < 30; i++) {
        feed(0.2);
      }
      expect(env.agent, 0);
      // A flat tap is not trusted over the active-speaker fallback.
      expect(env.agentLive, isFalse);
      feed(0.85);
      expect(env.agent, greaterThan(0.9));
      feed(0.2);
      expect(env.agent, 0);
      expect(env.agentLive, isTrue);
    });

    test('a level that stops arriving reads as silence', () {
      var now = DateTime(2026, 11, 3);
      final env = VoiceEnvelope(now: () => now);
      env.feedMic([0.1]);
      env.feedMic([0.9]);
      expect(env.mic, greaterThan(0));
      now = now.add(VoiceEnvelope.staleAfter * 2);
      expect(env.mic, 0);
    });

    test('meanLevel ignores non-numbers', () {
      expect(
        VoiceEnvelope.meanLevel([0.2, 0.4, null, double.nan]),
        closeTo(0.3, 1e-9),
      );
      expect(VoiceEnvelope.meanLevel(const []), 0);
    });
  });

  testWidgets('stardust paints every mood with a live voice', (
    WidgetTester tester,
  ) async {
    final envelope = VoiceEnvelope();
    Widget build(SessionMood mood) => MaterialApp(
      home: Scaffold(
        body: PresenceClock(
          mood: mood,
          envelope: envelope,
          builder: (context, frame) => BonsaiStardust(frame: frame, size: 180),
        ),
      ),
    );

    await tester.pumpWidget(build(SessionMood.dormant));
    for (final mood in SessionMood.values) {
      envelope.feedAgent([0.1]);
      envelope.feedAgent([0.9]);
      envelope.feedMic([0.9]);
      await tester.pumpWidget(build(mood));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump(const Duration(milliseconds: 300));
    }
    expect(tester.takeException(), isNull);
  });

  test('paperGrain is deterministic and in 0..1', () {
    expect(paperGrain(12.5, 8.25), paperGrain(12.5, 8.25));
    expect(paperGrain(0, 0), inInclusiveRange(0.0, 1.0));
    expect(paperGrain(12.5, 8.25), inInclusiveRange(0.0, 1.0));
    expect(paperGrain(12.5, 8.25), isNot(equals(paperGrain(40, 1))));
  });
}
