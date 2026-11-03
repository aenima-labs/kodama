import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_listener/ui/listener_pane_shell.dart';

void main() {
  testWidgets('the rail opens onto Speaking and Activity', (tester) async {
    await tester.pumpWidget(
      const ProviderScope(
        child: MaterialApp(
          home: Scaffold(
            body: ListenerPaneShell(
              presence: ColoredBox(color: Color(0xFF1F2418)),
            ),
          ),
        ),
      ),
    );

    expect(find.byTooltip('Speaking'), findsNothing);

    await tester.tap(find.byTooltip('Pages'));
    await tester.pump();
    await tester.pump(ListenerPaneShell.railAnim);

    expect(find.byTooltip('Speaking'), findsOneWidget);
    expect(find.byTooltip('Activity'), findsOneWidget);
    expect(find.byKey(ListenerPaneShell.railKey), findsOneWidget);

    final before = tester
        .getTopLeft(find.byKey(ListenerPaneShell.indicatorKey))
        .dy;

    await tester.tap(find.byTooltip('Speaking'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 180));

    final after = tester
        .getTopLeft(find.byKey(ListenerPaneShell.indicatorKey))
        .dy;
    expect(after, greaterThan(before + ListenerPaneShell.tabHeight));

    await tester.pump(const Duration(milliseconds: 80));

    expect(find.text('How you talk to Kodama on this device.'), findsOneWidget);
  });
}
