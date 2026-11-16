import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('enrollment begins with the invite code and finishes with the credential', () async {
    final calls = <String, Map<String, dynamic>>{};
    final client = MockClient((req) async {
      final body = jsonDecode(req.body) as Map<String, dynamic>;
      calls[req.url.path] = body;
      switch (req.url.path) {
        case '/v1/passkeys/register/begin':
          return http.Response(
            jsonEncode({
              'ceremony_id': 'c1',
              'label': 'Anton Chernov · Aino Kaarnisto',
              'options': {'challenge': 'abc'},
            }),
            200,
          );
        case '/v1/passkeys/register/finish':
          return http.Response(
            jsonEncode({
              'token': 't1',
              'role': 'listener',
              'presence_slug': 'donor-aina',
              'presence_name': 'Aino Kaarnisto',
              'listener': {'display_name': 'Anton Chernov'},
            }),
            200,
          );
      }
      return http.Response('not found', 404);
    });
    Map<String, dynamic>? seenOptions;
    final service = PasskeyService(
      baseUrl: 'https://dev.api.kodama.house',
      client: client,
      create: (options) async {
        seenOptions = options;
        return {'id': 'cred', 'type': 'public-key'};
      },
    );

    final enrollment = await service.beginEnrollment('c0ffee01');
    expect(enrollment.label, 'Anton Chernov · Aino Kaarnisto');
    expect(calls['/v1/passkeys/register/begin'], {'code': 'c0ffee01'});

    final signIn = await service.finishEnrollment(enrollment);
    expect(seenOptions, {'challenge': 'abc'});
    expect(calls['/v1/passkeys/register/finish'], {
      'ceremony_id': 'c1',
      'credential': {'id': 'cred', 'type': 'public-key'},
    });
    expect(signIn.token, 't1');
    expect(signIn.presenceSlug, 'donor-aina');
    expect(signIn.listenerName, 'Anton Chernov');
  });

  test('sign-in passes the server options to the browser and returns the presence', () async {
    final client = MockClient((req) async {
      if (req.url.path == '/v1/passkeys/login/begin') {
        return http.Response(
          jsonEncode({'ceremony_id': 'c2', 'options': {'challenge': 'xyz'}}),
          200,
        );
      }
      final body = jsonDecode(req.body) as Map<String, dynamic>;
      expect(body['ceremony_id'], 'c2');
      return http.Response(
        jsonEncode({
          'token': 't2',
          'role': 'donor',
          'presence_slug': 'donor-tapio',
          'presence_name': 'Tapio Tuurivaara',
        }),
        200,
      );
    });
    final service = PasskeyService(
      baseUrl: 'https://dev.api.kodama.house',
      client: client,
      get: (options) async {
        expect(options, {'challenge': 'xyz'});
        return {'id': 'cred'};
      },
    );
    final signIn = await service.signIn();
    expect(signIn.role, 'donor');
    expect(signIn.listenerName, '');
    expect(signIn.presenceName, 'Tapio Tuurivaara');
  });

  test('a server refusal surfaces its message', () async {
    final client = MockClient(
      (_) async => http.Response('invite not found, expired, or already used', 404),
    );
    final service = PasskeyService(baseUrl: 'https://x', client: client);
    expect(
      () => service.beginEnrollment('nope'),
      throwsA(
        isA<PasskeyException>().having(
          (e) => e.message,
          'message',
          contains('already used'),
        ),
      ),
    );
  });

  group('known passkeys', () {
    const api = 'https://dev.api.kodama.house';

    // As kodama-api sends it: UTF-8 JSON, no charset named.
    http.Response json(Object body) => http.Response.bytes(
      utf8.encode(jsonEncode(body)),
      200,
      headers: {'content-type': 'application/json'},
    );

    /// A server whose sign-ins return [signIns] in turn; [refuse] answers
    /// login/finish with 401.
    PasskeyService service({
      required List<Map<String, dynamic>> signIns,
      List<Map<String, dynamic>>? seen,
      bool refuse = false,
      String credential = 'cred-a',
      DateTime? now,
    }) {
      var n = 0;
      final client = MockClient((req) async {
        if (req.url.path.endsWith('/login/begin')) {
          return http.Response(
            jsonEncode({
              'ceremony_id': 'c',
              'options': {'challenge': 'xyz', 'rpId': 'kodama.house'},
            }),
            200,
          );
        }
        if (refuse) return http.Response('passkey not accepted', 401);
        return json(signIns[n++]);
      });
      return PasskeyService(
        baseUrl: api,
        client: client,
        now: () => now ?? DateTime.utc(2026, 11, 16, 12),
        get: (options) async {
          seen?.add(options);
          return {'id': credential};
        },
      );
    }

    test('a sign-in is remembered under the name the passkey was saved as', () async {
      await service(
        signIns: [
          {
            'token': 't',
            'role': 'listener',
            'presence_slug': 'slush-aina',
            'presence_name': 'Aina Kaarnisto',
            'listener': {'display_name': 'Kaisa'},
            'label': 'Aina Kaarnisto → Kaisa · slush-aina · 16 Nov',
          },
        ],
      ).signIn();
      final known = await service(signIns: []).knownPasskeys(role: 'listener');
      expect(known, hasLength(1));
      expect(known.single.credentialId, 'cred-a');
      expect(known.single.title, 'Aina Kaarnisto → Kaisa');
      expect(known.single.detail, 'slush-aina · 16 Nov');
      expect(known.single.lastUsed, DateTime.utc(2026, 11, 16, 12));
      expect(await service(signIns: []).knownPasskeys(role: 'donor'), isEmpty);
    });

    test('without a label from the server the name is put together', () async {
      await service(
        signIns: [
          {
            'token': 't',
            'role': 'listener',
            'presence_slug': 'donor-aina',
            'presence_name': 'Aina Kaarnisto',
            'listener': {'display_name': 'Demo script'},
          },
        ],
      ).signIn();
      final known = await service(signIns: []).knownPasskeys(role: 'listener');
      expect(known.single.title, 'Aina Kaarnisto → Demo script');
      expect(known.single.detail, 'donor-aina');
    });

    test('the most recently used comes first, and a forgotten one is gone', () async {
      Map<String, dynamic> kaisa(String label) => {
        'token': 't',
        'role': 'listener',
        'presence_slug': 'slush-aina',
        'presence_name': 'Aina Kaarnisto',
        'label': label,
      };
      await service(
        signIns: [kaisa('A · slush-aina · 13 Nov')],
        credential: 'a',
        now: DateTime.utc(2026, 11, 13),
      ).signIn();
      await service(
        signIns: [kaisa('B · slush-aina · 14 Nov')],
        credential: 'b',
        now: DateTime.utc(2026, 11, 14),
      ).signIn();
      final s = service(signIns: [kaisa('')], credential: 'a');
      expect(
        (await s.knownPasskeys(role: 'listener')).map((p) => p.credentialId),
        ['b', 'a'],
      );

      // Used again: first, and it keeps its label though the server sent none.
      await s.signIn();
      final known = await s.knownPasskeys(role: 'listener');
      expect(known.map((p) => p.credentialId), ['a', 'b']);
      expect(known.first.title, 'A');

      await s.forgetPasskey('a');
      expect(
        (await s.knownPasskeys(role: 'listener')).map((p) => p.credentialId),
        ['b'],
      );
    });

    test('a chosen passkey is the only one the browser is asked for', () async {
      final seen = <Map<String, dynamic>>[];
      final s = service(
        seen: seen,
        signIns: [
          {'token': 't', 'role': 'listener'},
          {'token': 't', 'role': 'listener'},
        ],
      );
      await s.signIn();
      await s.signIn(credentialId: 'cred-b');
      expect(seen.first.containsKey('allowCredentials'), isFalse);
      expect(seen.last['allowCredentials'], [
        {'type': 'public-key', 'id': 'cred-b'},
      ]);
      expect(seen.last['challenge'], 'xyz');
      expect(seen.last['rpId'], 'kodama.house');
    });

    test('a passkey the server no longer accepts is forgotten', () async {
      await service(
        signIns: [
          {'token': 't', 'role': 'listener', 'label': 'Old · x · 1 Nov'},
        ],
      ).signIn();
      final refused = service(signIns: [], refuse: true);
      await expectLater(
        refused.signIn(credentialId: 'cred-a'),
        throwsA(
          isA<PasskeyException>().having(
            (e) => e.message,
            'message',
            'This passkey is no longer accepted.',
          ),
        ),
      );
      expect(await refused.knownPasskeys(role: 'listener'), isEmpty);
    });

    test('an enrollment is remembered under its invite label', () async {
      final client = MockClient((req) async {
        if (req.url.path.endsWith('/register/begin')) {
          return json({
            'ceremony_id': 'c',
            'label': 'Aina Kaarnisto → Kaisa · slush-aina · 16 Nov',
            'options': {'challenge': 'abc'},
          });
        }
        return json({
          'token': 't',
          'role': 'listener',
          'presence_slug': 'slush-aina',
        });
      });
      final s = PasskeyService(
        baseUrl: '$api/',
        client: client,
        create: (_) async => {'id': 'new'},
      );
      await s.finishEnrollment(await s.beginEnrollment('code'));
      final known = await service(signIns: []).knownPasskeys(role: 'listener');
      expect(known.single.credentialId, 'new');
      expect(known.single.title, 'Aina Kaarnisto → Kaisa');
    });
  });
}
