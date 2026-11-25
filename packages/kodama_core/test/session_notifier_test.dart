import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/testing.dart';
import 'package:kodama_permissions/kodama_permissions.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Answers the two calls a session makes: the presence list refresh on
/// restore, and session creation on connect.
http.Client _api() => MockClient((request) async {
  expect(request.headers['Authorization'], 'Bearer gcp-token');
  if (request.url.path == '/v1/presences') {
    return http.Response(
      jsonEncode([
        {'slug': 'elias', 'display_name': 'Elias'},
      ]),
      200,
    );
  }
  expect(request.url.path, '/v1/sessions');
  final body = jsonDecode(request.body) as Map<String, dynamic>;
  expect(body['presence_slug'], 'elias');
  expect(body['identity'], 'dev-listener');
  return http.Response(
    jsonEncode({
      'session_id': 's1',
      'livekit_token': 'lk',
      'livekit_url': 'wss://lk.test',
    }),
    200,
  );
});

/// A TTS reply packet: `[offset][total][bytes]`.
List<int> ttsPacket(int offset, int total, List<int> data) {
  final out = Uint8List(8 + data.length);
  final bd = ByteData.sublistView(out);
  bd.setUint32(0, offset, Endian.big);
  bd.setUint32(4, total, Endian.big);
  out.setRange(8, out.length, data);
  return out;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late FakeVoiceRoom room;
  late FakeTtsPlayer tts;
  late FakeScreenAwake screen;

  ProviderContainer container({
    MicrophonePermissionStatus mic = MicrophonePermissionStatus.granted,
  }) {
    final c = ProviderContainer(
      overrides: sessionTestOverrides(
        room: room,
        tts: tts,
        screen: screen,
        microphone: mic,
      ),
    );
    addTearDown(c.dispose);
    return c;
  }

  setUp(() {
    room = FakeVoiceRoom();
    tts = FakeTtsPlayer();
    screen = FakeScreenAwake();
    SharedPreferences.setMockInitialValues({
      'kodama_backend_last_profile':
          '{"gcp-dev":{"slug":"elias","displayName":"Elias"}}',
    });
    KodamaConfig.install(
      const KodamaConfig(
        role: KodamaRole.listener,
        defaultBackendId: 'gcp-dev',
        gcpDevBearerToken: 'gcp-token',
        devListenerId: 'dev-listener',
      ),
    );
  });

  tearDown(() => KodamaConfig.install(const KodamaConfig()));

  test('restoreSession loads the saved house and presence', () async {
    await http.runWithClient(() async {
      final c = container();
      final notifier = c.read(sessionProvider.notifier);
      expect(c.read(sessionProvider).sessionReady, isFalse);
      await notifier.restoreSession();
      final s = c.read(sessionProvider);
      expect(s.sessionReady, isTrue);
      expect(s.selectedBackend?.id, 'gcp-dev');
      expect(s.presenceSlug, 'elias');
      expect(s.apiUrl, 'https://dev.api.kodama.house');
      await settleAsync();
      expect(c.read(sessionProvider).presenceName, 'Elias');
    }, _api);
  });

  test('a denied microphone ends in an error that offers Settings', () async {
    await http.runWithClient(() async {
      final c = container(mic: MicrophonePermissionStatus.permanentlyDenied);
      final notifier = c.read(sessionProvider.notifier);
      await notifier.restoreSession();
      await notifier.connect();
      final s = c.read(sessionProvider);
      expect(s.agentState, AgentState.error);
      expect(s.showOpenSettings, isTrue);
      expect(s.errorMessage, isNotEmpty);
    }, _api);
  });

  test('connect creates a session and goes live; agent messages apply', () async {
    await http.runWithClient(() async {
      final c = container();
      final notifier = c.read(sessionProvider.notifier);
      await notifier.restoreSession();
      await notifier.connect();
      await settleAsync();
      expect(c.read(sessionProvider).agentState, AgentState.listening);
      expect(
        c.read(sessionProvider).activityLog.map((l) => l.message),
        contains('Session created: s1'),
      );

      room.emit(const VoiceParticipantJoined('agent-abc12345'));
      await settleAsync();
      expect(room.published, contains('listen:listen.mode:'));

      room.emitJson({'type': 'agent.state', 'state': 'thinking'});
      await settleAsync();
      expect(c.read(sessionProvider).agentState, AgentState.thinking);

      room.emitJson({'type': 'transcript', 'role': 'user', 'text': 'hello'});
      await settleAsync();
      final line = c.read(sessionProvider).transcript.single;
      expect((line.role, line.text), ('user', 'hello'));

      room.emitJson({'type': 'agent.error', 'message': 'boom'});
      await settleAsync();
      expect(c.read(sessionProvider).errorMessage, 'boom');

      room.emitJson({
        'type': 'settings.apply',
        'setting': 'listen_mode',
        'value': 'hold',
      });
      await settleAsync();
      expect(c.read(listenModeProvider), ListenMode.hold);

      room.emit(VoiceDataReceived(ttsPacket(0, 3, [1, 2, 3]), 'tts.audio'));
      await settleAsync();
      expect(tts.played, [3]);
      expect(c.read(sessionProvider).audioPacketsReceived, 1);

      // A filler and then the reply arrive as separate clips; both play.
      room.emit(VoiceDataReceived(ttsPacket(0, 2, [4, 5]), 'tts.audio'));
      await settleAsync();
      expect(tts.played, [3, 2]);
      expect(c.read(sessionProvider).audioPacketsReceived, 2);

      room.emitJson({'type': 'tts.stop'});
      await settleAsync();
      expect(tts.stops, greaterThan(0));
      expect(c.read(sessionProvider).agentState, AgentState.thinking);

      await notifier.disconnect();
      final after = c.read(sessionProvider);
      expect(after.agentState, AgentState.idle);
      expect(after.presenceSlug, 'elias');
      expect(after.transcript, isNotEmpty);
    }, _api);
  });

  test('a live session holds the screen on until it ends', () async {
    await http.runWithClient(() async {
      final c = container();
      final notifier = c.read(sessionProvider.notifier);
      await notifier.restoreSession();
      expect(screen.calls, isEmpty);
      await notifier.connect();
      await settleAsync();
      expect(c.read(sessionProvider).agentState, AgentState.listening);
      expect(screen.awake, isTrue);

      await notifier.disconnect();
      expect(screen.calls, [true, false]);
    }, _api);
  });

  test('a backgrounded session lets the screen lock', () async {
    await http.runWithClient(() async {
      final c = container();
      final notifier = c.read(sessionProvider.notifier);
      await notifier.restoreSession();
      await notifier.connect();
      await settleAsync();
      expect(screen.awake, isTrue);

      c
          .read(appForegroundProvider.notifier)
          .onLifecycleState(AppLifecycleState.paused);
      await settleAsync();
      expect(c.read(sessionProvider).agentState, AgentState.interrupted);
      expect(screen.calls, [true, false]);
    }, _api);
  });

  test('messages the core does not own reach the messages stream', () async {
    await http.runWithClient(() async {
      final c = container();
      final notifier = c.read(sessionProvider.notifier);
      final seen = <SessionMessage>[];
      final sub = notifier.messages.listen(seen.add);
      addTearDown(sub.cancel);
      await notifier.restoreSession();
      await notifier.connect();
      await settleAsync();

      room.emitJson({'type': 'onboarding.progress', 'complete': false});
      room.emitJson({'type': 'reveal.transcript_clip', 'caption': 'x'});
      await settleAsync();
      expect(seen.map((m) => m.type), [
        'onboarding.progress',
        'reveal.transcript_clip',
      ]);
      expect(
        c.read(sessionProvider).activityLog.map((l) => l.message),
        isNot(contains(startsWith('Unhandled data message'))),
      );
    }, _api);
  });

  test('applySelection commits the house and presence while idle', () async {
    await http.runWithClient(() async {
      final c = container();
      final notifier = c.read(sessionProvider.notifier);
      await notifier.restoreSession();
      final backend = c.read(sessionProvider).selectedBackend!;
      await notifier.applySelection(
        BackendSelection(
          backend: backend,
          profile: PresenceProfile(
            id: '1',
            slug: 'arnold',
            displayName: 'Arnold',
            createdAt: DateTime(2026),
          ),
        ),
      );
      final s = c.read(sessionProvider);
      expect(s.presenceSlug, 'arnold');
      expect(s.presenceName, 'Arnold');
      expect(
        (await const BackendProfileStore().lastPresence('gcp-dev'))?.slug,
        'arnold',
      );
    }, _api);
  });
}
