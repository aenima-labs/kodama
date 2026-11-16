import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:kodama_listener/main.dart';
import 'package:kodama_listener/screen/session_screen.dart';
import 'package:kodama_listener/service/listener_gate.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// A passkey service whose browser always hands back a credential (the one
/// asked for, if one was), and whose server signs in as [admin] or not.
/// [asked] collects the options the browser was given.
PasskeyUnlocker _fakePasskeys({
  required bool admin,
  List<Map<String, dynamic>>? asked,
}) {
  final client = MockClient((request) async {
    if (request.url.path.endsWith('/login/begin')) {
      return http.Response(
        jsonEncode({'ceremony_id': 'c1', 'options': {}}),
        200,
      );
    }
    return http.Response(
      jsonEncode({
        'token': 'passkey-token',
        'role': 'listener',
        'presence_slug': 'donor-aina',
        'presence_name': 'Aina Kaarnisto',
        'admin': admin,
      }),
      200,
    );
  });
  return PasskeyUnlocker(
    apiBase: () async => 'https://api.test',
    service: (url) => PasskeyService(
      baseUrl: url,
      client: client,
      get: (options) async {
        asked?.add(options);
        final allow = options['allowCredentials'] as List?;
        return {'id': allow == null ? 'credential' : allow.single['id']};
      },
    ),
  );
}

/// Presses the lock's tree until the ensō closes, then lets the "KODAMA"
/// beat run out.
Future<void> _holdTree(WidgetTester tester) async {
  final gesture = await tester.startGesture(
    tester.getCenter(find.byType(HoldToTrigger)),
  );
  for (var i = 0; i < 20; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
  await gesture.up();
  for (var i = 0; i < 25; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

ProviderContainer _container(WidgetTester tester) =>
    ProviderScope.containerOf(tester.element(find.byType(SessionScreen)));

void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    KodamaConfig.install(
      const KodamaConfig(
        role: KodamaRole.listener,
        defaultBackendId: 'gcp-dev',
        gcpDevBearerToken: 'test-token',
      ),
    );
  });

  tearDown(() => KodamaConfig.install(const KodamaConfig()));

  testWidgets('starts locked behind the tree, with no title or cross', (
    tester,
  ) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump();
    expect(find.byType(LockScreen), findsOneWidget);
    expect(find.byType(PresenceChooserScreen), findsNothing);
    expect(find.text('Kodama'), findsNothing);
    expect(find.byIcon(Icons.close), findsNothing);
    expect(find.byIcon(Icons.play_arrow), findsNothing);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('the lock names the presence it last opened', (tester) async {
    SharedPreferences.setMockInitialValues({
      'kodama_backend_selected_id': 'gcp-dev',
      'kodama_backend_last_profile': jsonEncode({
        'gcp-dev': {'slug': 'donor-elias', 'displayName': 'Elias Karvonen'},
      }),
    });
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump();
    expect(find.byType(LockScreen), findsOneWidget);
    expect(find.text('Elias Karvonen'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('a build with a house key unlocks to the presence picker', (
    tester,
  ) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.houseKey),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    expect(find.byType(PresenceChooserScreen), findsOneWidget);
    expect(find.text('Who are you visiting?'), findsOneWidget);
    expect(
      _container(tester).read(listenerGateProvider).gate,
      ListenerGate.choosing,
    );
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('an admin passkey unlocks to the presence picker', (
    tester,
  ) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.passkey),
          passkeyUnlockerProvider.overrideWithValue(_fakePasskeys(admin: true)),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    expect(find.byType(PresenceChooserScreen), findsOneWidget);
    expect(_container(tester).read(sessionTokenProvider), 'passkey-token');
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('any other passkey goes straight to its presence', (
    tester,
  ) async {
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.passkey),
          passkeyUnlockerProvider.overrideWithValue(
            _fakePasskeys(admin: false),
          ),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    final container = _container(tester);
    expect(find.byType(PresenceChooserScreen), findsNothing);
    expect(container.read(listenerGateProvider).gate, ListenerGate.open);
    expect(container.read(sessionProvider).presenceSlug, 'donor-aina');
    expect(container.read(sessionProvider).agentState, isNot(AgentState.idle));

    // Holding the tree again locks and forgets the passkey sign-in.
    await container.read(listenerGateProvider.notifier).lock();
    await tester.pump();
    expect(container.read(listenerGateProvider).gate, ListenerGate.locked);
    expect(container.read(sessionTokenProvider), isNull);
    expect(container.read(sessionProvider).agentState, AgentState.idle);
    expect(find.byType(LockScreen), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('with two passkeys on this device the hold asks which one', (
    tester,
  ) async {
    for (final (i, who) in ['Kaisa', 'Anton'].indexed) {
      await const KnownPasskeyStore().remember(
        'https://api.test',
        KnownPasskey(
          credentialId: who.toLowerCase(),
          role: 'listener',
          label: 'Aina Kaarnisto → $who · donor-aina · 16 Nov',
          lastUsed: DateTime.utc(2026, 11, 16, i),
        ),
      );
    }
    final asked = <Map<String, dynamic>>[];
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.passkey),
          passkeyUnlockerProvider.overrideWithValue(
            _fakePasskeys(admin: false, asked: asked),
          ),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    final container = _container(tester);
    expect(find.text('Choose a passkey'), findsOneWidget);
    expect(asked, isEmpty);
    expect(container.read(listenerGateProvider).gate, ListenerGate.locked);

    await tester.tap(find.text('Aina Kaarnisto → Kaisa'));
    for (var i = 0; i < 25; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(asked.single['allowCredentials'], [
      {'type': 'public-key', 'id': 'kaisa'},
    ]);
    expect(container.read(listenerGateProvider).gate, ListenerGate.open);
    expect(container.read(sessionTokenProvider), 'passkey-token');
    await container.read(listenerGateProvider.notifier).lock();
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('the app asks which passkey even when it knows only one', (
    tester,
  ) async {
    await const KnownPasskeyStore().remember(
      'https://api.test',
      KnownPasskey(
        credentialId: 'kaisa',
        role: 'listener',
        label: 'Aina Kaarnisto → Kaisa · slush-aina · 16 Nov',
        lastUsed: DateTime.utc(2026, 11, 16),
      ),
    );
    final asked = <Map<String, dynamic>>[];
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.passkey),
          passkeyUnlockerProvider.overrideWithValue(
            _fakePasskeys(admin: false, asked: asked),
          ),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    final container = _container(tester);
    expect(find.text('Choose a passkey'), findsOneWidget);
    expect(asked, isEmpty);

    // "Another passkey": the system's own list, nothing narrowed.
    await tester.tap(find.text('Another passkey'));
    for (var i = 0; i < 25; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(asked.single.containsKey('allowCredentials'), isFalse);
    expect(container.read(listenerGateProvider).gate, ListenerGate.open);
    await container.read(listenerGateProvider.notifier).lock();
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('closing the passkey chooser keeps the lock', (tester) async {
    for (final id in ['a', 'b']) {
      await const KnownPasskeyStore().remember(
        'https://api.test',
        KnownPasskey(credentialId: id, role: 'listener', label: id),
      );
    }
    final asked = <Map<String, dynamic>>[];
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.passkey),
          passkeyUnlockerProvider.overrideWithValue(
            _fakePasskeys(admin: false, asked: asked),
          ),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    expect(find.text('Choose a passkey'), findsOneWidget);
    await tester.tapAt(const Offset(10, 10));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.text('Choose a passkey'), findsNothing);
    expect(
      find.text('No passkey was used. Hold the tree to try again.'),
      findsOneWidget,
    );
    expect(asked, isEmpty);
    expect(_container(tester).read(sessionTokenProvider), isNull);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('a refused passkey keeps the lock and says why', (tester) async {
    final refusing = PasskeyUnlocker(
      apiBase: () async => 'https://api.test',
      service: (url) => PasskeyService(
        baseUrl: url,
        client: MockClient(
          (request) async => http.Response(
            jsonEncode({'ceremony_id': 'c1', 'options': {}}),
            200,
          ),
        ),
        get: (options) async => throw StateError('No passkey was chosen.'),
      ),
    );
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          listenerUnlockMethodProvider.overrideWithValue(UnlockMethod.passkey),
          passkeyUnlockerProvider.overrideWithValue(refusing),
        ],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    await _holdTree(tester);
    expect(find.byType(LockScreen), findsOneWidget);
    expect(
      find.text('No passkey was used. Hold the tree to try again.'),
      findsOneWidget,
    );
    expect(_container(tester).read(sessionTokenProvider), isNull);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('an invite link opens the enroll screen for its code', (
    tester,
  ) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump();
    final router = GoRouter.of(tester.element(find.byType(LockScreen)));
    for (final link in ['/l/enroll/0fe1a234', '/?enroll=0fe1a234']) {
      router.go(link);
      await tester.pump();
      await tester.pump();
      final screen = tester.widget<EnrollPasskeyScreen>(
        find.byType(EnrollPasskeyScreen),
      );
      expect(screen.code, '0fe1a234', reason: link);
      expect(
        router.routerDelegate.currentConfiguration.uri.toString(),
        '/enroll?code=0fe1a234',
        reason: link,
      );
      // Let the enroll page finish leaving before the next link.
      router.go('/');
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
    }
    await tester.pump(const Duration(seconds: 30));
  });
}
