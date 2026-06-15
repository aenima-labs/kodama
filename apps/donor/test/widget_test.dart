import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:kodama_donor/main.dart';
import 'package:kodama_donor/screen/donor_screen.dart';

void main() {
  testWidgets('App smoke test — idle screen renders Begin button', (WidgetTester tester) async {
    // KodamaDonorApp itself doesn't include ProviderScope (that's in main());
    // wrap it here so Riverpod providers can resolve.
    await tester.pumpWidget(const ProviderScope(child: KodamaDonorApp()));
    // The idle state should show the Begin button.
    expect(find.text('Begin'), findsOneWidget);
  });

  testWidgets('DonorScreen shows app bar title', (WidgetTester tester) async {
    await tester.pumpWidget(
      const ProviderScope(
        child: MaterialApp(home: DonorScreen()),
      ),
    );
    expect(find.text('Kodama — Share Your Story'), findsOneWidget);
  });
}
