import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

void main() {
  setUpAll(() => GoogleFonts.config.allowRuntimeFetching = false);

  final today = DateTime(2026, 11, 16, 15);
  final known = [
    KnownPasskey(
      credentialId: 'kaisa',
      role: 'listener',
      label: 'Aina Kaarnisto → Kaisa · slush-aina · 16 Nov',
      lastUsed: DateTime(2026, 11, 16, 9),
    ),
    KnownPasskey(
      credentialId: 'anton',
      role: 'listener',
      label: 'Aina Kaarnisto → Anton · donor-aina · 13 Nov',
      admin: true,
      lastUsed: DateTime(2026, 11, 14, 20),
    ),
  ];

  /// Opens the chooser from a button and records what it returned.
  Future<List<PasskeyChoice?>> open(
    WidgetTester tester, {
    List<KnownPasskey>? forgotten,
  }) async {
    final results = <PasskeyChoice?>[];
    await tester.pumpWidget(
      MaterialApp(
        theme: AenimaTheme.dark,
        home: Builder(
          builder: (context) => TextButton(
            onPressed: () async => results.add(
              await showModalBottomSheet<PasskeyChoice>(
                context: context,
                builder: (_) => PasskeyChooserSheet(
                  known: known,
                  today: today,
                  forget: (p) async => forgotten?.add(p),
                ),
              ),
            ),
            child: const Text('open'),
          ),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    return results;
  }

  testWidgets('lists who each passkey is for, where, and when it was used', (
    tester,
  ) async {
    await open(tester);
    expect(find.text('Choose a passkey'), findsOneWidget);
    expect(find.text('Aina Kaarnisto → Kaisa'), findsOneWidget);
    expect(find.text('slush-aina · 16 Nov · used today'), findsOneWidget);
    expect(find.text('Aina Kaarnisto → Anton'), findsOneWidget);
    expect(
      find.text('donor-aina · 13 Nov · admin · used 14 Nov'),
      findsOneWidget,
    );
    expect(find.text('Another passkey'), findsOneWidget);
  });

  testWidgets('with one passkey the sheet still offers another', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: AenimaTheme.dark,
        home: Scaffold(
          body: PasskeyChooserSheet(
            known: known.take(1).toList(),
            today: today,
            forget: (_) async {},
          ),
        ),
      ),
    );
    expect(
      find.text('The one this device has signed in with, or another.'),
      findsOneWidget,
    );
    expect(find.text('Aina Kaarnisto → Kaisa'), findsOneWidget);
    expect(find.text('Another passkey'), findsOneWidget);
  });

  testWidgets('tapping a passkey returns it', (tester) async {
    final results = await open(tester);
    await tester.tap(find.text('Aina Kaarnisto → Anton'));
    await tester.pumpAndSettle();
    expect(results.single!.passkey!.credentialId, 'anton');
  });

  testWidgets('"Another passkey" returns no passkey; closing returns null', (
    tester,
  ) async {
    final results = await open(tester);
    await tester.tap(find.text('Another passkey'));
    await tester.pumpAndSettle();
    expect(results.single, isNotNull);
    expect(results.single!.passkey, isNull);

    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.tapAt(const Offset(10, 10));
    await tester.pumpAndSettle();
    expect(results, hasLength(2));
    expect(results.last, isNull);
  });

  testWidgets('a passkey can be taken off the list', (tester) async {
    final forgotten = <KnownPasskey>[];
    await open(tester, forgotten: forgotten);
    await tester.tap(find.byTooltip('Remove from this list').first);
    await tester.pumpAndSettle();
    expect(forgotten.single.credentialId, 'kaisa');
    expect(find.text('Aina Kaarnisto → Kaisa'), findsNothing);
    expect(find.text('Aina Kaarnisto → Anton'), findsOneWidget);
  });

  testWidgets('the arrow in a title is drawn in a font that has one', (
    tester,
  ) async {
    final style = GoogleFonts.cinzel(fontSize: 18);
    final span = titleSpan('Aina Kaarnisto → Kaisa', style);
    expect(span.toPlainText(), 'Aina Kaarnisto → Kaisa');
    expect(span.style!.fontFamily, style.fontFamily);
    final arrow = span.children!.cast<TextSpan>().singleWhere(
      (s) => s.text == '→',
    );
    expect(arrow.style!.fontFamily, contains('SourceSans3'));
    expect(titleSpan('Tapio (donor)', style).toPlainText(), 'Tapio (donor)');
  });

  test('when a passkey was last used', () {
    final now = DateTime(2026, 11, 16, 0, 30);
    expect(usedOn(DateTime(2026, 11, 16, 0, 5), now), 'used today');
    expect(usedOn(DateTime(2026, 11, 15, 23, 50), now), 'used yesterday');
    expect(usedOn(DateTime(2026, 11, 2, 12), now), 'used 2 Nov');
  });
}
