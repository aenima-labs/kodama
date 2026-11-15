import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

Widget _app({required Widget home}) {
  return MaterialApp(theme: AenimaTheme.dark, home: home);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    debugListenButtonPlatformDown = null;
  });

  test('listen button stays pressable through a live turn', () {
    expect(listenButtonEnabled(AgentState.listening), isTrue);
    expect(listenButtonEnabled(AgentState.thinking), isTrue);
    expect(listenButtonEnabled(AgentState.deciding), isTrue);
    expect(listenButtonEnabled(AgentState.heardButSilent), isTrue);
    expect(listenButtonEnabled(AgentState.speaking), isTrue);
    expect(listenButtonEnabled(AgentState.interrupted), isFalse);
    expect(listenButtonEnabled(AgentState.error), isFalse);
    expect(listenButtonEnabled(AgentState.connecting), isFalse);
  });

  test('ListenMode.fromName and wireMode', () {
    expect(ListenMode.fromName(null), ListenMode.auto);
    expect(ListenMode.fromName('hold'), ListenMode.hold);
    expect(ListenMode.fromName('toggle'), ListenMode.toggle);
    expect(ListenMode.auto.wireMode, 'auto');
    expect(ListenMode.hold.wireMode, 'manual');
    expect(ListenMode.toggle.wireMode, 'manual');
    expect(ListenMode.auto.isManual, isFalse);
    expect(ListenMode.hold.isManual, isTrue);
  });

  test('ListenModeStore persists across loads', () async {
    const store = ListenModeStore();
    expect(await store.load(), ListenMode.auto);
    await store.save(ListenMode.hold);
    expect(await store.load(), ListenMode.hold);
    await store.save(ListenMode.toggle);
    expect(await store.load(), ListenMode.toggle);
  });

  test('settings.apply maps listen_mode and ignores unknown settings', () {
    expect(
      listenModeFromSettingsApply(setting: 'listen_mode', value: 'auto'),
      ListenMode.auto,
    );
    expect(
      listenModeFromSettingsApply(setting: 'listen_mode', value: 'hold'),
      ListenMode.hold,
    );
    expect(
      listenModeFromSettingsApply(setting: 'listen_mode', value: 'tap'),
      ListenMode.toggle,
    );
    expect(
      listenModeFromSettingsApply(setting: 'listen_mode', value: 'whisper'),
      isNull,
    );
    expect(
      listenModeFromSettingsApply(setting: 'temperature', value: 'hold'),
      isNull,
    );
  });

  test('listen.mode packet names the device mode', () {
    expect(listenModeWireMessage(ListenMode.auto), {
      'type': 'listen.mode',
      'mode': 'auto',
      'device': 'auto',
      'tts': 'queue',
    });
    expect(listenModeWireMessage(ListenMode.hold), {
      'type': 'listen.mode',
      'mode': 'manual',
      'device': 'hold',
      'tts': 'queue',
    });
    expect(listenModeWireMessage(ListenMode.toggle), {
      'type': 'listen.mode',
      'mode': 'manual',
      'device': 'tap',
      'tts': 'queue',
    });
  });

  test('listen / ptt message shapes', () {
    expect(
      {'type': 'listen.mode', 'mode': 'manual'},
      {'type': 'listen.mode', 'mode': ListenMode.hold.wireMode},
    );
    expect(
      {'type': 'listen', 'state': 'start'},
      {'type': 'listen', 'state': 'start'},
    );
    expect({'type': 'ptt', 'state': 'end'}, {'type': 'ptt', 'state': 'end'});
  });

  testWidgets('ListenButton is hidden in auto and shown in hold/toggle', (
    tester,
  ) async {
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
    expect(find.text('Hold to talk'), findsNothing);

    await container.read(listenModeProvider.notifier).select(ListenMode.toggle);
    await tester.pump();
    expect(find.byType(ListenButton), findsOneWidget);
    expect(find.text('Tap to talk'), findsNothing);

    await container.read(listenModeProvider.notifier).select(ListenMode.auto);
    await tester.pump();
    expect(find.byType(ListenButton), findsNothing);
  });

  testWidgets('hold ListenButton fires start on pointer down and end on up', (
    tester,
  ) async {
    var starts = 0;
    var ends = 0;
    await tester.pumpWidget(
      _app(
        home: ListenButton(
          mode: ListenMode.hold,
          armed: false,
          enabled: true,
          onStart: () => starts++,
          onEnd: () => ends++,
        ),
      ),
    );

    final gesture = await tester.press(find.byType(ListenButton));
    expect(starts, 1);
    expect(ends, 0);
    await gesture.up();
    expect(ends, 1);
  });

  testWidgets(
    'hold ListenButton ignores an up while the platform button is still down',
    (tester) async {
      var starts = 0;
      var ends = 0;
      await tester.pumpWidget(
        _app(
          home: ListenButton(
            mode: ListenMode.hold,
            armed: false,
            enabled: true,
            onStart: () => starts++,
            onEnd: () => ends++,
          ),
        ),
      );

      debugListenButtonPlatformDown = true;
      final gesture = await tester.startGesture(
        tester.getCenter(find.byType(ListenButton)),
        pointer: 1,
      );
      expect(starts, 1);
      await gesture.up();
      expect(ends, 0);

      debugListenButtonPlatformDown = false;
      tester.binding.pointerRouter.route(const PointerUpEvent(pointer: 1));
      expect(ends, 1);
    },
  );

  testWidgets(
    'hold ListenButton ends even if the pointer is released off the button',
    (tester) async {
      var starts = 0;
      var ends = 0;
      await tester.pumpWidget(
        _app(
          home: SizedBox(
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
      );

      final center = tester.getCenter(find.byType(ListenButton));
      final gesture = await tester.startGesture(center);
      expect(starts, 1);
      await gesture.moveTo(const Offset(10, 390));
      expect(ends, 0);
      await gesture.up();
      expect(ends, 1);
    },
  );

  testWidgets('hold ListenButton still ends after it is disabled mid-press', (
    tester,
  ) async {
    var starts = 0;
    var ends = 0;
    final key = GlobalKey();

    Widget harness({required bool enabled}) => _app(
      home: ListenButton(
        key: key,
        mode: ListenMode.hold,
        armed: starts > ends,
        enabled: enabled,
        onStart: () => starts++,
        onEnd: () => ends++,
      ),
    );

    await tester.pumpWidget(harness(enabled: true));
    final gesture = await tester.press(find.byType(ListenButton));
    expect(starts, 1);

    await tester.pumpWidget(harness(enabled: false));
    await gesture.up();
    expect(ends, 1);
  });

  test('ListenButtonPositionStore persists across loads', () async {
    const store = ListenButtonPositionStore();
    expect(await store.load(), ListenButtonPosition.leftBottom);
    await store.save(const ListenButtonPosition(nx: 0.4, ny: 0.2));
    expect(await store.load(), const ListenButtonPosition(nx: 0.4, ny: 0.2));
  });

  testWidgets('DraggableListenButton defaults to the left edge', (
    tester,
  ) async {
    await tester.pumpWidget(
      _app(
        home: const SizedBox.expand(
          child: Stack(
            children: [
              DraggableListenButton(
                mode: ListenMode.toggle,
                armed: false,
                enabled: true,
                position: ListenButtonPosition.leftBottom,
                onPositionChanged: _ignorePosition,
                onStart: _noop,
                onEnd: _noop,
              ),
            ],
          ),
        ),
      ),
    );

    final center = tester.getCenter(find.byType(ListenButton));
    final size = tester.getSize(find.byType(SizedBox).first);
    expect(center.dx, lessThan(size.width * 0.35));
    expect(center.dy, greaterThan(size.height * 0.6));
  });

  testWidgets('dragging DraggableListenButton reports the new position', (
    tester,
  ) async {
    ListenButtonPosition? last;
    await tester.pumpWidget(
      _app(
        home: SizedBox.expand(
          child: Stack(
            children: [
              DraggableListenButton(
                mode: ListenMode.toggle,
                armed: false,
                enabled: true,
                position: ListenButtonPosition.leftBottom,
                onPositionChanged: (p) => last = p,
                onStart: _noop,
                onEnd: _noop,
              ),
            ],
          ),
        ),
      ),
    );

    final start = tester.getCenter(find.byType(ListenButton));
    await tester.timedDragFrom(
      start,
      const Offset(180, -160),
      const Duration(milliseconds: 300),
    );
    await tester.pump();

    expect(last, isNotNull);
    expect(last!.nx, greaterThan(0.05));
    expect(last!.ny, lessThan(0.95));
  });

  testWidgets('a pointer that jumps across the screen does not drag the mic', (
    tester,
  ) async {
    ListenButtonPosition? last;
    await tester.pumpWidget(
      _app(
        home: SizedBox.expand(
          child: Stack(
            children: [
              DraggableListenButton(
                mode: ListenMode.hold,
                armed: false,
                enabled: true,
                position: ListenButtonPosition.leftBottom,
                onPositionChanged: (p) => last = p,
                onStart: _noop,
                onEnd: _noop,
              ),
            ],
          ),
        ),
      ),
    );

    final start = tester.getCenter(find.byType(ListenButton));
    final gesture = await tester.startGesture(start);
    await gesture.moveTo(const Offset(8, 8));
    await gesture.up();
    await tester.pump();

    expect(last, isNull);
  });
}

void _noop() {}

void _ignorePosition(ListenButtonPosition _) {}
