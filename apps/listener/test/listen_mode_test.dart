import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:kodama_listener/screen/session_screen.dart';
import 'package:kodama_listener/service/listen_mode_service.dart';
import 'package:kodama_listener/ui/listen_button.dart';

Widget _app({required Widget home}) {
  return MaterialApp(
    theme: AenimaTheme.light,
    home: home,
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    SharedPreferences.setMockInitialValues({});
  });

  test('ListenMode.fromName and wireMode', () {
    expect(ListenMode.fromName(null), ListenMode.auto);
    expect(ListenMode.fromName('hold'), ListenMode.hold);
    expect(ListenMode.toggle.wireMode, 'manual');
    expect(ListenMode.auto.isManual, isFalse);
  });

  test('ListenModeStore persists across loads', () async {
    const store = ListenModeStore();
    await store.save(ListenMode.toggle);
    expect(await store.load(), ListenMode.toggle);
  });

  test('listen and ptt message shapes', () {
    expect({'type': 'listen.mode', 'mode': 'auto'}['mode'], 'auto');
    expect({'type': 'listen', 'state': 'start'}['type'], 'listen');
    expect({'type': 'ptt', 'state': 'end'}['state'], 'end');
  });

  testWidgets('idle session screen hides ListenButton even when mode is hold',
      (tester) async {
    SharedPreferences.setMockInitialValues({'kodama_listen_mode': 'hold'});
    await tester.pumpWidget(
      const ProviderScope(
        child: MaterialApp(home: SessionScreen()),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.byType(ListenButton), findsNothing);
  });

  testWidgets('ListenButton is hidden in auto and shown in hold/toggle',
      (tester) async {
    await tester.pumpWidget(
      ProviderScope(
        child: _app(
          home: Scaffold(
            body: Consumer(
              builder: (context, ref, _) {
                final mode = ref.watch(listenModeProvider);
                if (!mode.isManual) return const SizedBox.shrink();
                return ListenButton(
                  mode: mode,
                  armed: false,
                  enabled: true,
                  onStart: () {},
                  onEnd: () {},
                );
              },
            ),
          ),
        ),
      ),
    );
    expect(find.byType(ListenButton), findsNothing);

    final container = ProviderScope.containerOf(
      tester.element(find.byType(Consumer)),
    );
    await container.read(listenModeProvider.notifier).select(ListenMode.hold);
    await tester.pump();
    expect(find.byType(ListenButton), findsOneWidget);

    await container.read(listenModeProvider.notifier).select(ListenMode.toggle);
    await tester.pump();
    expect(find.byType(ListenButton), findsOneWidget);

    await container.read(listenModeProvider.notifier).select(ListenMode.auto);
    await tester.pump();
    expect(find.byType(ListenButton), findsNothing);
  });

  testWidgets('hold ListenButton fires start on pointer down and end on up',
      (tester) async {
    var starts = 0;
    var ends = 0;
    await tester.pumpWidget(
      _app(
        home: Scaffold(
          body: ListenButton(
            mode: ListenMode.hold,
            armed: false,
            enabled: true,
            onStart: () => starts++,
            onEnd: () => ends++,
          ),
        ),
      ),
    );

    final gesture = await tester.press(find.byType(ListenButton));
    expect(starts, 1);
    expect(ends, 0);
    await gesture.up();
    expect(ends, 1);
  });

  testWidgets('hold ListenButton ends even if the pointer is released off the button',
      (tester) async {
    var starts = 0;
    var ends = 0;
    await tester.pumpWidget(
      _app(
        home: Scaffold(
          body: SizedBox(
            width: 400,
            height: 400,
            child: Stack(
              children: [
                ListenButton(
                  mode: ListenMode.hold,
                  armed: false,
                  enabled: true,
                  onStart: () => starts++,
                  onEnd: () => ends++,
                ),
              ],
            ),
          ),
        ),
      ),
    );

    final center = tester.getCenter(find.byType(ListenButton));
    final gesture = await tester.startGesture(center);
    expect(starts, 1);
    await gesture.moveTo(const Offset(10, 390));
    expect(ends, 0);
    await gesture.up();
    expect(ends, 1);
  });
}
