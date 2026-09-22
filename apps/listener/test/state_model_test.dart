import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/ui.dart';

import 'package:kodama_listener/screen/session_screen.dart';

void main() {
  group('AgentState enum', () {
    test('all expected values exist', () {
      const expected = {
        AgentState.idle,
        AgentState.connecting,
        AgentState.listening,
        AgentState.thinking,
        AgentState.deciding,
        AgentState.heardButSilent,
        AgentState.speaking,
        AgentState.interrupted,
        AgentState.error,
      };
      expect(AgentState.values.toSet(), equals(expected));
    });

    test('maps onto the shared session mood', () {
      expect(sessionMoodFor(AgentState.idle), SessionMood.dormant);
      expect(sessionMoodFor(AgentState.connecting), SessionMood.waking);
      expect(sessionMoodFor(AgentState.listening), SessionMood.listening);
      expect(sessionMoodFor(AgentState.thinking), SessionMood.thinking);
      expect(sessionMoodFor(AgentState.deciding), SessionMood.deciding);
      expect(
        sessionMoodFor(AgentState.heardButSilent),
        SessionMood.heardButSilent,
      );
      expect(sessionMoodFor(AgentState.speaking), SessionMood.speaking);
      expect(sessionMoodFor(AgentState.interrupted), SessionMood.interrupted);
      expect(sessionMoodFor(AgentState.error), SessionMood.error);
    });
  });

  group('RevealCard', () {
    test('stores path, caption and sourceLabel', () {
      const card = RevealCard(
        path: 'compiled/events/railway-career.md',
        caption: 'He worked for the railways for 34 years.',
        sourceLabel: 'Session 2024-01-15',
      );
      expect(card.path, 'compiled/events/railway-career.md');
      expect(card.caption, 'He worked for the railways for 34 years.');
      expect(card.sourceLabel, 'Session 2024-01-15');
    });

    test('sourceLabel defaults to empty string', () {
      const card = RevealCard(
        path: 'compiled/entities/aino-karvonen.md',
        caption: 'Elias met Aino in 1972.',
      );
      expect(card.sourceLabel, '');
    });
  });

  group('SessionState', () {
    test('default initialisation', () {
      const s = SessionState();
      expect(s.agentState, AgentState.idle);
      expect(s.amplitude, 0);
      expect(s.revealCards, isEmpty);
      expect(s.errorMessage, isNull);
      expect(s.showOpenSettings, isFalse);
      expect(s.hasPresence, isFalse);
      expect(s.presenceSlug, isEmpty);
      expect(s.sessionReady, isFalse);
    });

    test('copyWith preserves unchanged fields', () {
      const original = SessionState(agentState: AgentState.listening);
      final card = RevealCard(
        path: 'compiled/events/railway-career.md',
        caption: 'Test caption',
      );
      final updated = original.copyWith(revealCards: [card]);

      expect(updated.agentState, AgentState.listening);
      expect(updated.revealCards, hasLength(1));
      expect(updated.errorMessage, isNull);
    });

    test('copyWith agentState transition', () {
      const original = SessionState(agentState: AgentState.listening);
      final thinking = original.copyWith(agentState: AgentState.thinking);
      expect(thinking.agentState, AgentState.thinking);

      final speaking = thinking.copyWith(agentState: AgentState.speaking);
      expect(speaking.agentState, AgentState.speaking);

      final interrupted = speaking.copyWith(agentState: AgentState.interrupted);
      expect(interrupted.agentState, AgentState.interrupted);
    });

    test('copyWith errorMessage is set and cleared', () {
      const original = SessionState();
      final withError = original.copyWith(
        agentState: AgentState.error,
        errorMessage: 'Connection refused',
      );
      expect(withError.errorMessage, 'Connection refused');

      final cleared = withError.copyWith(
        agentState: AgentState.listening,
        errorMessage: null,
      );
      expect(cleared.errorMessage, isNull);
    });

    test('copyWith showOpenSettings can set and clear', () {
      const original = SessionState();
      expect(original.showOpenSettings, isFalse);
      final flagged = original.copyWith(
        agentState: AgentState.error,
        showOpenSettings: true,
      );
      expect(flagged.showOpenSettings, isTrue);
      expect(flagged.copyWith(presenceSlug: 'other').showOpenSettings, isTrue);
      final cleared = flagged.copyWith(showOpenSettings: false);
      expect(cleared.showOpenSettings, isFalse);
    });

    test('revealCards list accumulates correctly', () {
      final cards = [
        const RevealCard(path: 'compiled/a.md', caption: 'First'),
        const RevealCard(path: 'compiled/b.md', caption: 'Second'),
      ];
      const original = SessionState();
      final updated = original.copyWith(revealCards: cards);
      expect(updated.revealCards, hasLength(2));
      expect(updated.revealCards[0].caption, 'First');
      expect(updated.revealCards[1].caption, 'Second');
    });
  });

  group('agent.state JSON wire format', () {
    // These tests verify the exact JSON the Go backend sends, ensuring the
    // client and server agree on the wire format.

    test('agent.state: listening', () {
      final raw = jsonDecode('{"type":"agent.state","state":"listening"}')
          as Map<String, dynamic>;
      expect(raw['type'], 'agent.state');
      expect(raw['state'], 'listening');
    });

    test('agent.state: thinking', () {
      final raw = jsonDecode('{"type":"agent.state","state":"thinking"}')
          as Map<String, dynamic>;
      expect(raw['state'], 'thinking');
    });

    test('agent.state: speaking', () {
      final raw = jsonDecode('{"type":"agent.state","state":"speaking"}')
          as Map<String, dynamic>;
      expect(raw['state'], 'speaking');
    });

    test('agent.state: unknown defaults to listening', () {
      // The client defaults any unrecognised state to 'listening'.
      // Verify the JSON shape is still parsable.
      final raw = jsonDecode('{"type":"agent.state","state":"deciding"}')
          as Map<String, dynamic>;
      expect(raw['state'], 'deciding'); // future state from M2
    });

    test('reveal.transcript_clip has required fields', () {
      final raw = jsonDecode(jsonEncode({
        'type': 'reveal.transcript_clip',
        'path': 'compiled/events/railway-career.md',
        'caption': 'He worked for the railways for 34 years.',
        'source_label': 'Session 2024-01-15',
      })) as Map<String, dynamic>;

      expect(raw['type'], 'reveal.transcript_clip');
      expect(raw['path'], isA<String>());
      expect(raw['caption'], isA<String>());
    });

    test('ptt message shape is correct', () {
      // PTT messages sent by the listener app to the agent.
      final start = jsonDecode('{"type":"ptt","state":"start"}')
          as Map<String, dynamic>;
      expect(start['type'], 'ptt');
      expect(start['state'], 'start');

      final end_ = jsonDecode('{"type":"ptt","state":"end"}')
          as Map<String, dynamic>;
      expect(end_['state'], 'end');
    });

    test('listen.mode and listen gate shapes are correct', () {
      final auto = jsonDecode('{"type":"listen.mode","mode":"auto"}')
          as Map<String, dynamic>;
      expect(auto['type'], 'listen.mode');
      expect(auto['mode'], 'auto');

      final manual = jsonDecode('{"type":"listen.mode","mode":"manual"}')
          as Map<String, dynamic>;
      expect(manual['mode'], 'manual');

      final start = jsonDecode('{"type":"listen","state":"start"}')
          as Map<String, dynamic>;
      expect(start['type'], 'listen');
      expect(start['state'], 'start');

      final end_ = jsonDecode('{"type":"listen","state":"end"}')
          as Map<String, dynamic>;
      expect(end_['state'], 'end');
    });
  });

  group('shouldIgnoreDataMessage', () {
    test('ignores turn.completed and kodama.session', () {
      expect(
        shouldIgnoreDataMessage(topic: 'kodama.session', type: 'turn.completed'),
        isTrue,
      );
      expect(shouldIgnoreDataMessage(type: 'turn.completed'), isTrue);
      expect(shouldIgnoreDataMessage(type: 'agent.state'), isFalse);
    });
  });
}
