import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_passkeys/kodama_passkeys.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;

  tearDown(
    () => messenger.setMockMethodCallHandler(KodamaPasskeys.channel, null),
  );

  test(
    'options go out as JSON and the credential comes back as a map',
    () async {
      MethodCall? seen;
      messenger.setMockMethodCallHandler(KodamaPasskeys.channel, (call) async {
        seen = call;
        return jsonEncode({'id': 'abc', 'type': 'public-key'});
      });
      final cred = await KodamaPasskeys.get({
        'rpId': 'kodama.house',
        'challenge': 'challenge',
      });
      expect(seen!.method, 'get');
      expect(jsonDecode(seen!.arguments as String), {
        'rpId': 'kodama.house',
        'challenge': 'challenge',
      });
      expect(cred['id'], 'abc');
    },
  );

  test(
    'a closed sheet is a cancellation, other failures carry the message',
    () async {
      messenger.setMockMethodCallHandler(KodamaPasskeys.channel, (call) async {
        throw PlatformException(
          code: call.method == 'get' ? 'cancelled' : 'failed',
          message: 'not associated',
        );
      });
      await expectLater(
        KodamaPasskeys.get(const {}),
        throwsA(isA<PasskeyCancelled>()),
      );
      await expectLater(
        KodamaPasskeys.create(const {}),
        throwsA(
          isA<StateError>().having(
            (e) => e.message,
            'message',
            'not associated',
          ),
        ),
      );
    },
  );
}
