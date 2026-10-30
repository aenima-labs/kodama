import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

void main() {
  group('AgentState', () {
    test('all expected values exist', () {
      expect(
        AgentState.values.toSet(),
        equals({
          AgentState.idle,
          AgentState.discovering,
          AgentState.connecting,
          AgentState.listening,
          AgentState.thinking,
          AgentState.deciding,
          AgentState.heardButSilent,
          AgentState.speaking,
          AgentState.interrupted,
          AgentState.error,
        }),
      );
    });

    test('parseAgentState maps wire values and defaults to listening', () {
      expect(parseAgentState('thinking'), AgentState.thinking);
      expect(parseAgentState('deciding'), AgentState.deciding);
      expect(parseAgentState('heard_but_silent'), AgentState.heardButSilent);
      expect(parseAgentState('speaking'), AgentState.speaking);
      expect(parseAgentState('listening'), AgentState.listening);
      expect(parseAgentState('something-new'), AgentState.listening);
    });
  });

  group('sessionMoodFor', () {
    test('every state maps to its mood', () {
      expect(sessionMoodFor(AgentState.idle), SessionMood.dormant);
      expect(sessionMoodFor(AgentState.discovering), SessionMood.waking);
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

    test('a closed manual gate reads idle while listening', () {
      expect(
        sessionMoodFor(AgentState.listening, listenMode: ListenMode.hold),
        SessionMood.idle,
      );
      expect(
        sessionMoodFor(
          AgentState.listening,
          listenMode: ListenMode.hold,
          listenArmed: true,
        ),
        SessionMood.listening,
      );
      expect(
        sessionMoodFor(AgentState.speaking, listenMode: ListenMode.toggle),
        SessionMood.speaking,
      );
    });
  });

  group('SessionState', () {
    test('default initialisation', () {
      const s = SessionState();
      expect(s.agentState, AgentState.idle);
      expect(s.errorMessage, isNull);
      expect(s.showOpenSettings, isFalse);
      expect(s.agentJoined, isFalse);
      expect(s.audioPacketsReceived, 0);
      expect(s.activityLog, isEmpty);
      expect(s.transcript, isEmpty);
      expect(s.hasPresence, isFalse);
      expect(s.presenceSlug, isEmpty);
      expect(s.sessionReady, isFalse);
    });

    test('copyWith preserves unchanged fields', () {
      const original = SessionState(
        agentState: AgentState.listening,
        audioPacketsReceived: 3,
      );
      final updated = original.copyWith(agentState: AgentState.thinking);
      expect(updated.agentState, AgentState.thinking);
      expect(updated.audioPacketsReceived, 3);
    });

    test('copyWith drops the error unless it is passed again', () {
      final withError = const SessionState().copyWith(
        agentState: AgentState.error,
        errorMessage: 'Connection failed',
      );
      expect(withError.errorMessage, 'Connection failed');
      expect(withError.copyWith(amplitude: 0.5).errorMessage, isNull);
      expect(
        withError.copyWith(errorMessage: withError.errorMessage).errorMessage,
        'Connection failed',
      );
    });

    test('showOpenSettings can set and clear', () {
      final flagged = const SessionState().copyWith(showOpenSettings: true);
      expect(flagged.showOpenSettings, isTrue);
      expect(
        flagged.copyWith(audioPacketsReceived: 1).showOpenSettings,
        isTrue,
      );
      expect(flagged.copyWith(showOpenSettings: false).showOpenSettings, isFalse);
    });

    test('activityLog and transcript are preserved across copyWith', () {
      final log = <LogLine>[LogLine(DateTime.now(), 'Connected')];
      final lines = <TranscriptLine>[
        TranscriptLine(DateTime.now(), 'user', 'hi'),
      ];
      final s = SessionState(activityLog: log, transcript: lines);
      final updated = s.copyWith(agentState: AgentState.listening);
      expect(updated.activityLog, same(log));
      expect(updated.transcript, same(lines));
    });

    test('hasPresence follows the slug', () {
      expect(const SessionState(presenceSlug: 'elias').hasPresence, isTrue);
    });
  });

  group('isAgentParticipant', () {
    test('matches the agent- prefix', () {
      expect(isAgentParticipant('agent-398abd02'), isTrue);
      expect(isAgentParticipant('repro-speakfirst'), isFalse);
    });
  });
}
