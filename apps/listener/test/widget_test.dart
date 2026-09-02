import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:kodama_listener/main.dart';
import 'package:kodama_listener/screen/presence_chooser_screen.dart';
import 'package:kodama_listener/screen/session_screen.dart';

void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
  });

  testWidgets('idle with no saved presence shows the chooser',
      (WidgetTester tester) async {
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    await tester.pump();
    expect(find.byType(PresenceChooserScreen), findsOneWidget);
    expect(find.text('Who are you visiting?'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });

  testWidgets('idle with a saved presence shows the identity and connect',
      (WidgetTester tester) async {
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
    expect(find.byType(SessionScreen), findsOneWidget);
    expect(find.byType(PresenceChooserScreen), findsNothing);
    expect(find.text('Elias Karvonen'), findsOneWidget);
    expect(find.text('Kodama'), findsOneWidget);
    await tester.pump(const Duration(seconds: 30));
  });
}
