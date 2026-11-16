import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_listener/ui/tap_to_hear_cue.dart';

void main() {
  // Off the web nothing ever waits for a tap; the test sets the flag the
  // Safari player sets when a clip is held.
  final waiting = speechWaitingForTap as ValueNotifier<bool>;
  tearDown(() => waiting.value = false);

  testWidgets('shows "Tap to hear Kodama" only while speech waits', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: AenimaTheme.light,
        home: const Scaffold(body: Center(child: TapToHearCue())),
      ),
    );
    expect(find.text('Tap to hear Kodama'), findsNothing);

    waiting.value = true;
    await tester.pumpAndSettle();
    expect(find.text('Tap to hear Kodama'), findsOneWidget);

    waiting.value = false;
    await tester.pumpAndSettle();
    expect(find.text('Tap to hear Kodama'), findsNothing);
  });
}
