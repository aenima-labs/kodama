import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/ui.dart';

void main() {
  test('the paper texture is bundled', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final data = await rootBundle.load(PaperTexture.asset);
    expect(data.lengthInBytes, greaterThan(0));
  });

  test('PaperMode round-trips its name and falls back to system', () {
    for (final mode in PaperMode.values) {
      expect(PaperMode.fromName(mode.name), mode);
    }
    expect(PaperMode.fromName(null), PaperMode.system);
    expect(PaperMode.fromName('sepia'), PaperMode.system);
  });

  testWidgets('PaperPalette follows the scope, then the platform', (
    WidgetTester tester,
  ) async {
    late PaperPalette palette;
    Widget probe(PaperMode? mode) {
      final child = Builder(
        builder: (context) {
          palette = PaperPalette.of(context);
          return const SizedBox.shrink();
        },
      );
      return MaterialApp(
        home: mode == null ? child : PaperModeScope(mode: mode, child: child),
      );
    }

    await tester.pumpWidget(probe(PaperMode.dark));
    expect(palette, same(PaperPalette.dark));
    await tester.pumpWidget(probe(PaperMode.light));
    expect(palette, same(PaperPalette.light));

    tester.platformDispatcher.platformBrightnessTestValue = Brightness.dark;
    addTearDown(tester.platformDispatcher.clearPlatformBrightnessTestValue);
    await tester.pumpWidget(probe(PaperMode.system));
    expect(palette, same(PaperPalette.dark));
    await tester.pumpWidget(probe(null));
    expect(palette, same(PaperPalette.dark));
  });
}
