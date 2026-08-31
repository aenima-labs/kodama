import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:kodama_listener/main.dart';

void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
  });

  testWidgets('App smoke test', (WidgetTester tester) async {
    // KodamaListenerApp does not include ProviderScope itself; add it here.
    await tester.pumpWidget(const ProviderScope(child: KodamaListenerApp()));
    expect(find.text('Kodama'), findsOneWidget);
  });
}
