import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

void main() {
  group('parseHandoffCode', () {
    test('https universal link', () {
      expect(
        parseHandoffCode(
          Uri.parse('https://donor.kodama.house/l/handoff/ABC123XY'),
        ),
        'ABC123XY',
      );
    });

    test('either app custom scheme, path or query', () {
      expect(
        parseHandoffCode(Uri.parse('kodama-donor://handoff/ABC123XY')),
        'ABC123XY',
      );
      expect(
        parseHandoffCode(Uri.parse('kodama-listener://handoff?code=abc123xy')),
        'ABC123XY',
      );
    });

    test('unrelated uri', () {
      expect(
        parseHandoffCode(Uri.parse('https://donor.kodama.house/')),
        isNull,
      );
    });

    test('an enrollment link is not a pairing code', () {
      for (final link in [
        'https://dev.listener.kodama.house/l/enroll/0fe1a234',
        'https://dev.listener.kodama.house/?enroll=0fe1a234',
        'kodama-listener://enroll/0fe1a234',
        'kodama-donor://enroll?code=0fe1a234',
      ]) {
        expect(parseHandoffCode(Uri.parse(link)), isNull, reason: link);
      }
    });
  });

  group('parseEnrollCode', () {
    test('the platform link, kept as written', () {
      expect(
        parseEnrollCode(
          Uri.parse('https://dev.listener.kodama.house/l/enroll/0fe1a234'),
        ),
        '0fe1a234',
      );
      // What the router sees: the location without scheme or host.
      expect(parseEnrollCode(Uri.parse('/l/enroll/0fe1a234')), '0fe1a234');
    });

    test('the older query link', () {
      expect(
        parseEnrollCode(
          Uri.parse('https://donor.kodama.house/?enroll=0fe1a234'),
        ),
        '0fe1a234',
      );
      expect(parseEnrollCode(Uri.parse('/?enroll=0fe1a234')), '0fe1a234');
    });

    test('either app custom scheme, path or query', () {
      expect(
        parseEnrollCode(Uri.parse('kodama-listener://enroll/0fe1a234')),
        '0fe1a234',
      );
      expect(
        parseEnrollCode(Uri.parse('kodama-donor://enroll?code=0fe1a234')),
        '0fe1a234',
      );
    });

    test('not an enrollment link', () {
      for (final link in [
        'https://dev.listener.kodama.house/',
        'https://dev.listener.kodama.house/l/handoff/ABC123XY',
        'https://dev.listener.kodama.house/l/enroll/',
        'https://dev.listener.kodama.house/?enroll=',
        // The app's own enroll route, after the redirect.
        '/enroll?code=0fe1a234',
        'kodama-listener://handoff?code=abc123xy',
        'kodama-listener://enroll',
      ]) {
        expect(parseEnrollCode(Uri.parse(link)), isNull, reason: link);
      }
    });

    test('enrollLocation is the app route', () {
      expect(enrollLocation('0fe1a234'), '/enroll?code=0fe1a234');
      expect(parseEnrollCode(Uri.parse(enrollLocation('0fe1a234'))), isNull);
    });
  });

  group('decideHandoffPoll', () {
    test('a completed poll with a token signs in', () {
      final decision = decideHandoffPoll(
        const HandoffPoll(status: 'completed', token: 'abc', role: 'listener'),
      );
      expect(decision.action, HandoffPollAction.signedIn);
      expect(decision.token, 'abc');
    });

    test('consumed, expired and missing all end the wait', () {
      for (final status in ['consumed', 'expired', 'missing']) {
        final decision = decideHandoffPoll(HandoffPoll(status: status));
        expect(decision.action, HandoffPollAction.expired, reason: status);
        expect(decision.error, isNotEmpty);
      }
    });

    test('pending keeps waiting', () {
      expect(
        decideHandoffPoll(const HandoffPoll(status: 'pending')).action,
        HandoffPollAction.waiting,
      );
    });

    test('completed without a token does not sign in', () {
      expect(
        decideHandoffPoll(const HandoffPoll(status: 'completed')).action,
        HandoffPollAction.expired,
      );
    });
  });

  group('handoffQrPayload', () {
    tearDown(() => KodamaConfig.install(const KodamaConfig()));

    test('a native build points at the role web host', () {
      KodamaConfig.install(const KodamaConfig(role: KodamaRole.listener));
      expect(
        handoffQrPayload('abc'),
        'https://listener.kodama.house/l/handoff/ABC',
      );
      KodamaConfig.install(const KodamaConfig(role: KodamaRole.donor));
      expect(
        handoffQrPayload('abc'),
        'https://donor.kodama.house/l/handoff/ABC',
      );
    });
  });
}
