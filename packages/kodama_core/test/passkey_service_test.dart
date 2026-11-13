import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';

void main() {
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
}
