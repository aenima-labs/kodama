import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/testing.dart';
import 'package:kodama_listener/service/listener_live.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('RevealCard', () {
    test('reads the wire shape', () {
      final msg = jsonEncode({
        'type': 'reveal.transcript_clip',
        'path': 'compiled/events/railway-career.md',
        'caption': 'He worked for the railways for 34 years.',
        'source_label': 'Session 2024-01-15',
      });
      final card = RevealCard.fromJson(jsonDecode(msg) as Map<String, dynamic>);
      expect(card.path, 'compiled/events/railway-career.md');
      expect(card.caption, 'He worked for the railways for 34 years.');
      expect(card.sourceLabel, 'Session 2024-01-15');
    });

    test('missing fields fall back to empty strings', () {
      final card = RevealCard.fromJson(const {});
      expect(card.path, isEmpty);
      expect(card.caption, isEmpty);
      expect(card.sourceLabel, isEmpty);
    });
  });

  group('revealCardsProvider', () {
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

    test('cards arrive from the session and clear when it ends', () async {
      await http.runWithClient(() async {
        final c = ProviderContainer(
          overrides: sessionTestOverrides(room: room),
        );
        addTearDown(c.dispose);
        c.listen(revealCardsProvider, (_, _) {});
        final session = c.read(sessionProvider.notifier);
        await session.restoreSession();
        await session.connect();
        await settleAsync();

        room.emitJson({
          'type': 'reveal.transcript_clip',
          'path': 'a.md',
          'caption': 'first',
        });
        room.emitJson({
          'type': 'reveal.transcript_clip',
          'path': 'b.md',
          'caption': 'second',
        });
        await settleAsync();
        expect(c.read(revealCardsProvider).map((e) => e.caption), [
          'first',
          'second',
        ]);

        await session.disconnect();
        await settleAsync();
        expect(c.read(revealCardsProvider), isEmpty);
      }, api);
    });
  });

  group('revealPhotoProvider', () {
    late FakeVoiceRoom room;

    setUp(() {
      room = FakeVoiceRoom();
      SharedPreferences.setMockInitialValues({
        'kodama_backend_last_profile': '{"gcp-dev":{"slug":"donor-aina"}}',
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

    final requested = <String>[];
    http.Client api() => MockClient((request) async {
      if (request.url.path == '/v1/presences') {
        return http.Response('[]', 200);
      }
      if (request.url.path.contains('/photos/')) {
        requested.add(
          '${request.url.path} ${request.headers['Authorization']}',
        );
        if (request.url.path.endsWith('/dance-1972.jpg')) {
          return http.Response.bytes([1, 2, 3], 200);
        }
        return http.Response('not found', 404);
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

    test(
      'loads the named photo with the listener token and keeps it until put away',
      () async {
        await http.runWithClient(() async {
          final c = ProviderContainer(
            overrides: sessionTestOverrides(room: room),
          );
          addTearDown(c.dispose);
          c.listen(revealPhotoProvider, (_, _) {});
          c.listen(revealCardsProvider, (_, _) {});
          final session = c.read(sessionProvider.notifier);
          await session.restoreSession();
          await session.connect();
          await settleAsync();

          room.emitJson({
            'type': 'reveal.photo',
            'file': 'dance-1972.jpg',
            'year': '1972',
            'caption': 'The dance hall in Tampere, May 1972. He is counting.',
          });
          await settleAsync();
          final photo = c.read(revealPhotoProvider);
          expect(photo?.file, 'dance-1972.jpg');
          expect(photo?.year, '1972');
          expect(photo?.bytes, [1, 2, 3]);
          expect(
            requested.single,
            '/v1/presences/donor-aina/photos/dance-1972.jpg Bearer tok',
          );
          expect(c.read(revealCardsProvider), isEmpty);

          // A photo that does not load leaves the last one on screen.
          room.emitJson({'type': 'reveal.photo', 'file': 'missing.jpg'});
          await settleAsync();
          expect(c.read(revealPhotoProvider)?.file, 'dance-1972.jpg');

          // It outlasts the session; the listener puts it away.
          await session.disconnect();
          await settleAsync();
          expect(c.read(revealPhotoProvider)?.file, 'dance-1972.jpg');
          c.read(revealPhotoProvider.notifier).dismiss();
          expect(c.read(revealPhotoProvider), isNull);
        }, api);
      },
    );
  });
}
