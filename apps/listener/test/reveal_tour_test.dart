import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/testing.dart';
import 'package:kodama_listener/service/listener_live.dart';
import 'package:kodama_listener/ui/tour_card.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('RevealTour reads the wire shape', () {
    final tour = RevealTour.fromJson(
      jsonDecode(
            jsonEncode({
              'type': 'reveal.tour',
              'beat': '2',
              'of': '4',
              'layer': 'L2',
              'name': 'Her sittings',
              'lines': '5 guided sittings\n\nThe mill, the 2009 offer',
            }),
          )
          as Map<String, dynamic>,
    );
    expect(tour.layer, 'L2');
    expect(tour.name, 'Her sittings');
    expect(tour.beat, 2);
    expect(tour.of, 4);
    expect(tour.lines, ['5 guided sittings', 'The mill, the 2009 offer']);
  });

  group('revealTourProvider', () {
    late FakeVoiceRoom room;

    setUp(() {
      room = FakeVoiceRoom();
      SharedPreferences.setMockInitialValues({
        'kodama_backend_last_profile': '{"gcp-dev":{"slug":"slush-aina"}}',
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

    test(
      'each beat replaces the card; a clear or the end of the session takes it away',
      () async {
        await http.runWithClient(() async {
          final c = ProviderContainer(
            overrides: sessionTestOverrides(room: room),
          );
          addTearDown(c.dispose);
          c.listen(revealTourProvider, (_, _) {});
          c.listen(revealCardsProvider, (_, _) {});
          final session = c.read(sessionProvider.notifier);
          await session.restoreSession();
          await session.connect();
          await settleAsync();

          room.emitJson({
            'type': 'reveal.tour',
            'beat': '1',
            'of': '4',
            'layer': 'L3',
            'name': 'Her pages',
            'lines': 'Answered from: Founding the mill (1986)',
          });
          await settleAsync();
          expect(c.read(revealTourProvider)?.layer, 'L3');
          // It is not a transcript card.
          expect(c.read(revealCardsProvider), isEmpty);

          room.emitJson({
            'type': 'reveal.tour',
            'beat': '2',
            'of': '4',
            'layer': 'L2',
            'name': 'Her sittings',
            'lines': '5 guided sittings',
          });
          await settleAsync();
          expect(c.read(revealTourProvider)?.name, 'Her sittings');

          room.emitJson({'type': 'reveal.tour', 'clear': 'true'});
          await settleAsync();
          expect(c.read(revealTourProvider), isNull);

          room.emitJson({
            'type': 'reveal.tour',
            'beat': '3',
            'of': '4',
            'layer': 'L1',
            'name': 'Her self-portrait',
            'lines': '',
          });
          await settleAsync();
          expect(c.read(revealTourProvider)?.layer, 'L1');
          await session.disconnect();
          await settleAsync();
          expect(c.read(revealTourProvider), isNull);
        }, api);
      },
    );
  });

  testWidgets('TourCard shows the layer, the name, the place and the lines', (
    tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: TourCard(
            tour: RevealTour(
              layer: 'L0',
              name: 'Rules for everyone',
              beat: 4,
              of: 4,
              lines: ['Never speaks as her', 'Never makes her up'],
            ),
          ),
        ),
      ),
    );
    expect(find.text('L0'), findsOneWidget);
    expect(find.text('Rules for everyone'), findsOneWidget);
    expect(find.text('4 of 4'), findsOneWidget);
    expect(find.text('Never speaks as her'), findsOneWidget);
    expect(find.text('Never makes her up'), findsOneWidget);
  });
}
