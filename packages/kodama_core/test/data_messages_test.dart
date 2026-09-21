import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

void main() {
  group('shouldIgnoreDataMessage', () {
    test('ignores kodama.session topic regardless of type', () {
      expect(
        shouldIgnoreDataMessage(
          topic: 'kodama.session',
          type: 'turn.completed',
        ),
        isTrue,
      );
      expect(
        shouldIgnoreDataMessage(topic: 'kodama.session', type: 'transcript'),
        isTrue,
      );
    });

    test('ignores eval event types on any topic', () {
      for (final type in [
        'session.ready',
        'turn.started',
        'tool.called',
        'turn.completed',
        'turn.failed',
      ]) {
        expect(shouldIgnoreDataMessage(type: type), isTrue, reason: type);
      }
    });

    test('does not ignore voice-client message types', () {
      expect(shouldIgnoreDataMessage(type: 'transcript'), isFalse);
      expect(shouldIgnoreDataMessage(type: 'agent.state'), isFalse);
      expect(shouldIgnoreDataMessage(type: 'session.pause'), isFalse);
    });
  });
}
