import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/ui.dart';

void main() {
  testWidgets('KodamaLoadingView shows the bonsai instead of a spinner', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(home: Scaffold(body: KodamaLoadingView())),
    );

    expect(find.byType(KodamaLoadingView), findsOneWidget);
    expect(find.byType(BonsaiMark), findsWidgets);
    expect(find.byType(CircularProgressIndicator), findsNothing);
    expect(find.bySemanticsLabel('Loading'), findsOneWidget);

    await tester.pump(const Duration(milliseconds: 900));
    expect(find.byType(BonsaiMark), findsWidgets);
  });

  testWidgets('KodamaLoadingView stays still when motion is reduced', (
    WidgetTester tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: MediaQuery(
          data: MediaQueryData(disableAnimations: true),
          child: Scaffold(body: KodamaLoadingView()),
        ),
      ),
    );

    expect(find.byType(BonsaiMark), findsOneWidget);
    expect(find.byType(ClipRect), findsNothing);
  });
}
