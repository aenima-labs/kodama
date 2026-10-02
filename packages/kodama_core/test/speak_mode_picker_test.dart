import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:kodama_core/ui.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    GoogleFonts.config.allowRuntimeFetching = false;
  });

  testWidgets('titles render and the selected row is marked', (tester) async {
    await tester.pumpWidget(_picker(selectedName: 'auto', onSelected: (_) {}));

    expect(find.text('Auto'), findsOneWidget);
    expect(find.text('Hold to talk'), findsOneWidget);
    expect(find.text('Tap to talk'), findsOneWidget);
    expect(
      find.text('Kodama starts and ends your turn from voice activity.'),
      findsOneWidget,
    );
    expect(find.text('Hold the mic button while you speak.'), findsOneWidget);
    expect(
      find.text('Tap the mic to start, tap again to send.'),
      findsOneWidget,
    );
    expect(find.byIcon(Icons.check), findsOneWidget);
    expect(_selectedLabel(), 'Auto');
  });

  testWidgets('tapping a row reports its listen-mode name', (tester) async {
    final selected = <String>[];
    await tester.pumpWidget(
      _picker(selectedName: 'auto', onSelected: selected.add),
    );

    await tester.tap(find.text('Hold to talk'));
    await tester.tap(find.text('Tap to talk'));
    await tester.tap(find.text('Auto'));

    expect(selected, ['hold', 'toggle', 'auto']);
  });
}

String _selectedLabel() {
  final selected = find.byWidgetPredicate(
    (widget) =>
        widget is Semantics &&
        widget.properties.selected == true &&
        widget.properties.label != null,
  );
  final semantics = selected.evaluate().single.widget as Semantics;
  return semantics.properties.label!;
}

Widget _picker({
  required String selectedName,
  required ValueChanged<String> onSelected,
}) {
  return MaterialApp(
    theme: AenimaTheme.dark,
    home: Scaffold(
      body: SpeakModePicker(selectedName: selectedName, onSelected: onSelected),
    ),
  );
}
