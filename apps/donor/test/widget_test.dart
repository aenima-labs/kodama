import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:kodama_core/ui.dart';
import 'package:kodama_donor/main.dart';
import 'package:kodama_donor/screen/donor_screen.dart';

void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
  });

  testWidgets('idle with no saved presence shows the chooser, not the lock', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaDonorApp()));
    await tester.pump();
    expect(find.byType(PresenceChooserScreen), findsOneWidget);
    expect(find.text('Who are you waking?'), findsOneWidget);
    expect(find.byType(LockScreen), findsNothing);
    expect(find.text('Begin'), findsNothing);
    // Expire in-flight house probes so the test harness is clean.
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('an invite link opens the enroll screen for its code', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaDonorApp()));
    await tester.pump();
    final router = GoRouter.of(
      tester.element(find.byType(PresenceChooserScreen)),
    );
    router.go('/l/enroll/0fe1a234');
    await tester.pump();
    await tester.pump();
    final screen = tester.widget<EnrollPasskeyScreen>(
      find.byType(EnrollPasskeyScreen),
    );
    expect(screen.code, '0fe1a234');
    expect(
      router.routerDelegate.currentConfiguration.uri.toString(),
      '/enroll?code=0fe1a234',
    );
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('idle with a saved presence shows the lock and the name', (
    WidgetTester tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'kodama_backend_selected_id': 'local',
      'kodama_backend_last_profile': jsonEncode({
        'local': {'slug': 'donor-elias', 'displayName': 'Elias Karvonen'},
      }),
    });
    await tester.pumpWidget(
      const ProviderScope(child: MaterialApp(home: DonorScreen())),
    );
    await tester.pump();
    expect(find.byType(LockScreen), findsOneWidget);
    expect(find.text('Elias Karvonen'), findsOneWidget);
    expect(find.text('Here'), findsOneWidget);
    expect(find.text('Begin'), findsNothing);
    expect(find.byType(PresenceChooserScreen), findsNothing);
    await tester.pump(const Duration(seconds: 30));
  });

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
      await tester.pump(); // let the tap recognizer resolve onTapDown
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
      await tester.pump(); // let the tap recognizer resolve onTapDown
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
      // Straddles the settle duration so the fade runs to completion.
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
}
