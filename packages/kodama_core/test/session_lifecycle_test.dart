import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

void main() {
  group('sessionLifecycleAction', () {
    test('debounces only inactive (Control Center / notification shade)', () {
      expect(
        sessionLifecycleAction(AppLifecycleState.inactive),
        SessionLifecycleAction.debounceInterrupt,
      );
    });

    test('interrupts immediately once the app is actually not visible', () {
      expect(
        sessionLifecycleAction(AppLifecycleState.hidden),
        SessionLifecycleAction.interruptNow,
      );
      expect(
        sessionLifecycleAction(AppLifecycleState.paused),
        SessionLifecycleAction.interruptNow,
      );
      expect(
        sessionLifecycleAction(AppLifecycleState.detached),
        SessionLifecycleAction.interruptNow,
      );
    });

    test('resumes on foreground', () {
      expect(
        sessionLifecycleAction(AppLifecycleState.resumed),
        SessionLifecycleAction.resume,
      );
    });
  });

  group('shouldPublishMicAfterConnect', () {
    test('publishes the mic when the session stayed in the foreground', () {
      expect(shouldPublishMicAfterConnect(foreground: true), isTrue);
    });

    test('skips the mic when the app went to background during connect', () {
      expect(shouldPublishMicAfterConnect(foreground: false), isFalse);
    });
  });
}
