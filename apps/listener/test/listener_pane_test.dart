import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/ui.dart';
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

  Future<void> openSpeaking(WidgetTester tester, Size screen) async {
    tester.view.physicalSize = screen;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      const ProviderScope(
        child: MaterialApp(
          home: Scaffold(
            body: ListenerPaneShell(
              presence: ColoredBox(
                key: ValueKey('presence'),
                color: Color(0xFF1F2418),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.byTooltip('Pages'));
    await tester.pump();
    await tester.pump(ListenerPaneShell.railAnim);
    await tester.tap(find.byTooltip('Speaking'));
    await tester.pump();
    await tester.pump(PageRail.splitAnim);
  }

  testWidgets('a wide screen opens a page beside the presence', (tester) async {
    await openSpeaking(tester, const Size(1600, 900));

    final presence = find.byKey(const ValueKey('presence'));
    expect(presence, findsOneWidget);
    expect(tester.getSize(presence).width, 800);
    final page = find.byKey(PageRail.splitPageKey);
    expect(tester.getTopLeft(page).dx, 800);
    expect(find.text('How you talk to Kodama on this device.'), findsOneWidget);

    await tester.tap(find.byTooltip('Pages'));
    await tester.pump();
    await tester.pump(ListenerPaneShell.railAnim);
    await tester.tap(find.byTooltip('Presence'));
    await tester.pump();
    await tester.pump(PageRail.splitAnim);
    expect(tester.getSize(presence).width, 1600);
    expect(find.byKey(PageRail.splitPageKey), findsNothing);
  });

  testWidgets('a phone keeps pages full screen', (tester) async {
    await openSpeaking(tester, const Size(390, 844));

    expect(find.byKey(const ValueKey('presence')), findsNothing);
    expect(find.byKey(PageRail.splitPageKey), findsNothing);
    expect(find.text('How you talk to Kodama on this device.'), findsOneWidget);
  });
}
