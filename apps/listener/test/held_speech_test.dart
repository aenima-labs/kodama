// cspell:words Aina Kajsa

import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/testing.dart';
import 'package:kodama_listener/service/held_speech.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late FakeVoiceRoom room;

  setUp(() {
    room = FakeVoiceRoom();
    SharedPreferences.setMockInitialValues({
      'kodama_backend_last_profile': '{"gcp-dev":{"slug":"elias"}}',
    });
    KodamaConfig.install(
      const KodamaConfig(
        role: KodamaRole.listener,
        defaultBackendId: 'gcp-dev',
        gcpDevBearerToken: 'tok',
        devListenerId: 'dev-listener',
      ),
    );
  });

  tearDown(() => KodamaConfig.install(const KodamaConfig()));

  http.Client api() => MockClient((request) async {
    if (request.url.path == '/v1/presences') {
      return http.Response('[]', 200);
    }
    return http.Response(
      jsonEncode({
        'session_id': 's1',
        'livekit_token': 'lk',
        'livekit_url': 'wss://lk.test',
      }),
      200,
    );
  });

  Future<ProviderContainer> live() async {
    final c = ProviderContainer(overrides: sessionTestOverrides(room: room));
    addTearDown(c.dispose);
    c.listen(heldSpeechProvider, (_, _) {});
    final session = c.read(sessionProvider.notifier);
    await session.restoreSession();
    await session.connect();
    await settleAsync();
    return c;
  }

  const held = {
    'type': 'agent.held',
    'turn_id': 't1',
    'text': "So I'd like to ask Aina and Kajsa",
  };

  test('answer anyway sends the held words as a typed turn', () async {
    await http.runWithClient(() async {
      final c = await live();
      room.emitJson(held);
      await settleAsync();
      expect(c.read(heldSpeechProvider)?.text, held['text']);

      await c.read(heldSpeechProvider.notifier).answerAnyway();
      expect(room.published, contains('user.text:user.text:'));
      expect(c.read(heldSpeechProvider), isNull);
    }, api);
  });

  test('the cue clears when Kodama speaks', () async {
    await http.runWithClient(() async {
      final c = await live();
      room.emitJson(held);
      await settleAsync();
      expect(c.read(heldSpeechProvider), isNotNull);

      room.emitJson({'type': 'agent.state', 'state': 'speaking'});
      await settleAsync();
      expect(c.read(heldSpeechProvider), isNull);
    }, api);
  });

  test('an empty held text shows no cue', () async {
    await http.runWithClient(() async {
      final c = await live();
      room.emitJson({'type': 'agent.held', 'turn_id': 't2', 'text': ' '});
      await settleAsync();
      expect(c.read(heldSpeechProvider), isNull);
    }, api);
  });
}
