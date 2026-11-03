import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:kodama_listener/main.dart';
import 'package:kodama_listener/screen/session_screen.dart';
import 'package:shared_preferences/shared_preferences.dart';

class _PasskeyToken extends SessionTokenNotifier {
  @override
  String? build() => 'device-token';
}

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

  testWidgets('idle with no saved presence shows the chooser', (tester) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump();
    expect(find.byType(PresenceChooserScreen), findsOneWidget);
    expect(find.text('Who are you visiting?'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('idle with a saved presence shows the identity and connect', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'kodama_backend_selected_id': 'gcp-dev',
      'kodama_backend_last_profile': jsonEncode({
        'gcp-dev': {'slug': 'donor-elias', 'displayName': 'Elias Karvonen'},
      }),
    });
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump();
    expect(find.byType(SessionScreen), findsOneWidget);
    expect(find.byType(PresenceChooserScreen), findsNothing);
    expect(find.text('Elias Karvonen'), findsOneWidget);
    expect(find.text('Kodama'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('a passkey shows the presence without the chooser or Dev', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'kodama_backend_selected_id': 'gcp-dev',
      'kodama_backend_last_profile': jsonEncode({
        'gcp-dev': {'slug': 'donor-aino', 'displayName': 'Aino Kaarnisto'},
      }),
    });
    await tester.pumpWidget(
      ProviderScope(
        overrides: [sessionTokenProvider.overrideWith(_PasskeyToken.new)],
        child: const KodamaListenerApp(),
      ),
    );
    await tester.pump();
    await tester.pump();
    expect(find.byType(PresenceChooserScreen), findsNothing);
    expect(find.text('Dev'), findsNothing);
    expect(find.text('Aino Kaarnisto'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('an install from before the shared store keeps its presence', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({
      'kodama_backend_selected_id': 'build-default',
      'kodama_backend_last_profile': jsonEncode({
        'build-default': {
          'slug': 'donor-elias',
          'displayName': 'Elias Karvonen',
        },
      }),
    });
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    await tester.pump();
    expect(find.byType(PresenceChooserScreen), findsNothing);
    expect(find.text('Elias Karvonen'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });
}
