import 'dart:convert';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

void main() {
  group('unlockMethodFor', () {
    test('hosted web always asks for a passkey', () {
      expect(
        unlockMethodFor(
          webHosted: true,
          passkeysSupported: false,
          deploymentToken: 'baked',
        ),
        UnlockMethod.passkey,
      );
    });

    test('a build with a baked bearer unlocks on the hold alone', () {
      expect(
        unlockMethodFor(
          webHosted: false,
          passkeysSupported: true,
          deploymentToken: 'baked',
        ),
        UnlockMethod.houseKey,
      );
    });

    test('a build without one uses the passkey when it can', () {
      expect(
        unlockMethodFor(
          webHosted: false,
          passkeysSupported: true,
          deploymentToken: '',
        ),
        UnlockMethod.passkey,
      );
    });
  });

  group('PasskeyUnlocker', () {
    late List<String> calls;
    late bool admin;

    PasskeyUnlocker unlocker() {
      final client = MockClient((request) async {
        calls.add(request.url.path);
        if (request.url.path.endsWith('/login/begin')) {
          return http.Response(
            jsonEncode({'ceremony_id': 'c${calls.length}', 'options': {}}),
            200,
          );
        }
        final body = jsonDecode(request.body) as Map;
        return http.Response(
          jsonEncode({
            'token': 'token-${body['ceremony_id']}',
            'role': 'listener',
            'presence_slug': 'donor-aina',
            'presence_name': 'Aino Kaarnisto',
            'admin': admin,
          }),
          200,
        );
      });
      return PasskeyUnlocker(
        apiBase: () async => 'https://api.test',
        service: (url) => PasskeyService(
          baseUrl: url,
          client: client,
          get: (options) async => {'id': 'credential'},
        ),
      );
    }

    setUp(() {
      calls = [];
      admin = false;
    });

    test('a prepared ceremony is used once, then a new one opens', () async {
      final u = unlocker()..prepare();
      u.prepare();
      final first = await u.unlock();
      expect(first.signIn!.token, 'token-c1');
      expect(calls.where((c) => c.endsWith('/begin')), hasLength(1));
      final second = await u.unlock();
      expect(second.signIn!.token, isNot('token-c1'));
      expect(calls.where((c) => c.endsWith('/begin')), hasLength(2));
    });

    test('a passkey opens its presence unless it is admin', () async {
      final one = await unlocker().unlock();
      expect(one.admin, isFalse);
      expect(one.opensOnePresence, isTrue);
      expect(one.presenceSlug, 'donor-aina');

      admin = true;
      final all = await unlocker().unlock();
      expect(all.admin, isTrue);
      expect(all.opensOnePresence, isFalse);
    });

    test('a house key opens every presence', () {
      const grant = UnlockGrant.houseKey();
      expect(grant.admin, isTrue);
      expect(grant.signIn, isNull);
    });
  });

  group('screen scale', () {
    test('a phone is unchanged and a big screen grows, up to a cap', () {
      expect(ScreenScale.factorFor(const Size(390, 844)), 1);
      expect(ScreenScale.factorFor(const Size(1440, 810)), closeTo(1.35, 1e-9));
      expect(
        ScreenScale.factorFor(const Size(3840, 2160)),
        ScreenScale.maxScale,
      );
    });

    test('a mark grows to its fraction of the short side', () {
      final grow = GrowWithSpace.toFraction(markSize: 180, fraction: 0.5);
      expect(grow(const Size(340, 700)), 1);
      expect(grow(const Size(1200, 720)), 2);
      expect(grow(const Size(5000, 5000)), 3);
    });

    testWidgets('a grown mark fills a Stack, centred', (tester) async {
      tester.view.physicalSize = const Size(1200, 720);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        Stack(
          textDirection: TextDirection.ltr,
          children: [
            GrowWithSpace(
              scaleFor: GrowWithSpace.toFraction(markSize: 180, fraction: 0.5),
              child: const Center(
                child: SizedBox(key: ValueKey('mark'), width: 180, height: 180),
              ),
            ),
          ],
        ),
      );
      final mark = find.byKey(const ValueKey('mark'));
      expect(tester.getCenter(mark), const Offset(600, 360));
      expect(tester.getSize(mark), const Size(180, 180));
      expect(
        tester.getBottomRight(mark) - tester.getTopLeft(mark),
        const Offset(360, 360),
      );
    });

    testWidgets('the app lays out smaller and paints larger', (tester) async {
      tester.view.physicalSize = const Size(1500, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      late Size seen;
      await tester.pumpWidget(
        ScreenScale(
          child: Builder(
            builder: (context) {
              seen = MediaQuery.sizeOf(context);
              return const SizedBox.expand(key: ValueKey('app'));
            },
          ),
        ),
      );
      expect(seen, const Size(1000, 600));
      expect(tester.getSize(find.byKey(const ValueKey('app'))), seen);
      expect(
        tester.getBottomRight(find.byKey(const ValueKey('app'))),
        const Offset(1500, 900),
      );
    });
  });
}
