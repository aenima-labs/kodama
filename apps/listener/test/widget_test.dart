import 'package:flutter_test/flutter_test.dart';

import 'package:kodama_listener/main.dart';

void main() {
  testWidgets('App smoke test', (WidgetTester tester) async {
    await tester.pumpWidget(const KodamaListenerApp());
    expect(find.text('Kodama'), findsOneWidget);
  });
}
