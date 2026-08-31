import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_permissions/kodama_permissions.dart';
import 'package:permission_handler/permission_handler.dart';

void main() {
  group('MicrophonePermissionStatus.from', () {
    test('maps granted and limited to granted', () {
      expect(
        MicrophonePermissionStatus.from(PermissionStatus.granted),
        MicrophonePermissionStatus.granted,
      );
      expect(
        MicrophonePermissionStatus.from(PermissionStatus.limited),
        MicrophonePermissionStatus.granted,
      );
    });

    test('maps denied', () {
      expect(
        MicrophonePermissionStatus.from(PermissionStatus.denied),
        MicrophonePermissionStatus.denied,
      );
    });

    test('maps permanentlyDenied', () {
      expect(
        MicrophonePermissionStatus.from(PermissionStatus.permanentlyDenied),
        MicrophonePermissionStatus.permanentlyDenied,
      );
    });

    test('maps restricted', () {
      expect(
        MicrophonePermissionStatus.from(PermissionStatus.restricted),
        MicrophonePermissionStatus.restricted,
      );
    });
  });

  group('MicrophonePermissionStatus getters', () {
    test('granted is usable and has no message', () {
      const status = MicrophonePermissionStatus.granted;
      expect(status.isGranted, isTrue);
      expect(status.needsSettings, isFalse);
      expect(status.userMessage, isEmpty);
    });

    test('denied can be re-prompted', () {
      const status = MicrophonePermissionStatus.denied;
      expect(status.isGranted, isFalse);
      expect(status.needsSettings, isFalse);
      expect(status.userMessage, 'Microphone access is needed to continue.');
    });

    test('permanentlyDenied needs Settings', () {
      const status = MicrophonePermissionStatus.permanentlyDenied;
      expect(status.isGranted, isFalse);
      expect(status.needsSettings, isTrue);
      expect(
        status.userMessage,
        'Microphone access is off. Enable it in Settings.',
      );
    });

    test('restricted needs Settings', () {
      const status = MicrophonePermissionStatus.restricted;
      expect(status.isGranted, isFalse);
      expect(status.needsSettings, isTrue);
      expect(
        status.userMessage,
        'Microphone access is restricted on this device.',
      );
    });
  });

  group('MicrophonePermission', () {
    test('request maps the injected status', () async {
      final perm = MicrophonePermission(
        requestStatus: () async => PermissionStatus.permanentlyDenied,
      );
      final result = await perm.request();
      expect(result, MicrophonePermissionStatus.permanentlyDenied);
      expect(result.needsSettings, isTrue);
    });

    test('openSettings delegates to the injected callback', () async {
      var called = false;
      final perm = MicrophonePermission(
        openSettings: () async {
          called = true;
          return true;
        },
      );
      expect(await perm.openSettings(), isTrue);
      expect(called, isTrue);
    });
  });
}
