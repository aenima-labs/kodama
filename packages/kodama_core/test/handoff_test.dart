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
      expect(parseHandoffCode(Uri.parse('https://donor.kodama.house/')), isNull);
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
