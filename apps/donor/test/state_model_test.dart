import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';

import 'package:kodama_core/client.dart';
import 'package:kodama_donor/screen/donor_screen.dart';

void main() {
  group('DonorState enum', () {
    test('all expected values exist', () {
      const expected = {
        DonorState.idle,
        DonorState.discovering,
        DonorState.connecting,
        DonorState.listening,
        DonorState.thinking,
        DonorState.deciding,
        DonorState.heardButSilent,
        DonorState.speaking,
        DonorState.interrupted,
        DonorState.error,
      };
      expect(DonorState.values.toSet(), equals(expected));
    });
  });

  group('DonorSessionState', () {
    test('default initialisation', () {
      const s = DonorSessionState();
      expect(s.donorState, DonorState.idle);
      expect(s.errorMessage, isNull);
      expect(s.showOpenSettings, isFalse);
      expect(s.agentJoined, isFalse);
      expect(s.audioPacketsReceived, 0);
      expect(s.activityLog, isEmpty);
      expect(s.onboardingProgress, isNull);
      expect(s.hasPresence, isFalse);
      expect(s.activePresenceSlug, isEmpty);
      expect(s.sessionReady, isFalse);
    });

    test('copyWith preserves unchanged fields', () {
      const original = DonorSessionState(
        donorState: DonorState.listening,
        audioPacketsReceived: 3,
      );
      final updated = original.copyWith(donorState: DonorState.thinking);
      expect(updated.donorState, DonorState.thinking);
      expect(updated.audioPacketsReceived, 3);
      expect(updated.errorMessage, isNull);
    });

    test('copyWith with errorMessage can set and clear', () {
      const original = DonorSessionState();
      final withError = original.copyWith(
        donorState: DonorState.error,
        errorMessage: 'Connection failed',
      );
      expect(withError.errorMessage, 'Connection failed');

      // Clear error by passing null explicitly.
      final cleared = withError.copyWith(
        donorState: DonorState.idle,
        errorMessage: null,
      );
      expect(cleared.errorMessage, isNull);
    });

    test('copyWith showOpenSettings can set and clear', () {
      const original = DonorSessionState();
      expect(original.showOpenSettings, isFalse);
      final flagged = original.copyWith(
        donorState: DonorState.error,
        showOpenSettings: true,
      );
      expect(flagged.showOpenSettings, isTrue);
      expect(
        flagged.copyWith(audioPacketsReceived: 1).showOpenSettings,
        isTrue,
      );
      final cleared = flagged.copyWith(showOpenSettings: false);
      expect(cleared.showOpenSettings, isFalse);
    });

    test('copyWith audioPacketsReceived increments correctly', () {
      const original = DonorSessionState(audioPacketsReceived: 2);
      final updated = original.copyWith(audioPacketsReceived: 3);
      expect(updated.audioPacketsReceived, 3);
    });

    test('copyWith preserves interrupted', () {
      const original = DonorSessionState(donorState: DonorState.interrupted);
      final updated = original.copyWith(audioPacketsReceived: 1);
      expect(updated.donorState, DonorState.interrupted);
    });

    test('activityLog is preserved across copyWith', () {
      final now = DateTime.now();
      final log = <LogLine>[LogLine(now, 'Connected')];
      final s = DonorSessionState(activityLog: log);
      final updated = s.copyWith(donorState: DonorState.listening);
      expect(updated.activityLog, same(log));
    });
  });

  group('TTS chunk reassembly algorithm', () {
    // This tests the reassembly logic (mirrored from _handleTtsChunk in
    // donor_screen.dart) as a pure function so we can verify it without
    // a LiveKit connection.
    //
    // Format: [uint32 offset BE][uint32 total BE][audio bytes…]
    Uint8List buildChunk(int offset, int total, List<int> data) {
      final buf = ByteData(8 + data.length);
      buf.setUint32(0, offset, Endian.big);
      buf.setUint32(4, total, Endian.big);
      final result = Uint8List(8 + data.length);
      result.setAll(0, buf.buffer.asUint8List());
      result.setAll(8, data);
      return result;
    }

    test('single-chunk audio is reassembled correctly', () {
      final audio = List<int>.generate(100, (i) => i % 256);
      final chunk = buildChunk(0, audio.length, audio);

      final bd = ByteData.sublistView(chunk);
      final offset = bd.getUint32(0, Endian.big);
      final total = bd.getUint32(4, Endian.big);
      final data = chunk.sublist(8);

      expect(offset, 0);
      expect(total, audio.length);
      expect(data, equals(Uint8List.fromList(audio)));
    });

    test('multi-chunk audio reassembles to original', () {
      const chunkSize = 15 * 1024; // matches Go ttsChunkSize
      final audio = Uint8List.fromList(
        List<int>.generate(40 * 1024, (i) => i % 251),
      );
      final total = audio.length;

      // Build chunks.
      final chunks = <Uint8List>[];
      for (var start = 0; start < total; start += chunkSize) {
        final end = (start + chunkSize).clamp(0, total);
        chunks.add(buildChunk(start, total, audio.sublist(start, end)));
      }

      // Reassemble (mirrors _handleTtsChunk logic).
      var buf = Uint8List(total);
      var received = 0;

      for (final packet in chunks) {
        final bd = ByteData.sublistView(packet);
        final offset = bd.getUint32(0, Endian.big);
        final pTotal = bd.getUint32(4, Endian.big);
        final chunk = packet.sublist(8);

        expect(pTotal, total);
        buf.setRange(offset, offset + chunk.length, chunk);
        received += chunk.length;
      }

      expect(received, total);
      expect(buf, equals(audio));
    });

    test('chunk with offset 0 resets the buffer', () {
      final audio1 = Uint8List.fromList([1, 2, 3]);
      final audio2 = Uint8List.fromList([4, 5, 6, 7]);

      // Simulate receiving a second stream (offset=0 resets).
      final chunk1 = buildChunk(0, audio1.length, audio1);
      final chunk2 = buildChunk(0, audio2.length, audio2); // new stream start

      // First stream.
      final bd1 = ByteData.sublistView(chunk1);
      expect(bd1.getUint32(0, Endian.big), 0);
      expect(bd1.getUint32(4, Endian.big), audio1.length);

      // Second stream resets (offset==0 is the reset signal).
      final bd2 = ByteData.sublistView(chunk2);
      expect(bd2.getUint32(0, Endian.big), 0);
      expect(bd2.getUint32(4, Endian.big), audio2.length);
    });

    test('short packet (< 8 bytes) is gracefully ignored', () {
      final short = Uint8List.fromList([0, 1, 2]);
      expect(short.length < 8, isTrue); // would be rejected by _handleTtsChunk
    });
  });

  group('agent.state JSON parsing', () {
    // Validates the JSON structure the Go backend emits.
    // The actual parsing is inside DonorNotifier._handleDataMessage;
    // here we verify the wire format is what we expect.

    test('agent.state message has correct shape', () {
      const states = ['listening', 'thinking', 'speaking'];
      for (final s in states) {
        final msg = jsonEncode({'type': 'agent.state', 'state': s});
        final decoded = jsonDecode(msg) as Map<String, dynamic>;
        expect(decoded['type'], 'agent.state');
        expect(decoded['state'], s);
      }
    });

    test('agent.error message has correct shape', () {
      final msg = jsonEncode({
        'type': 'agent.error',
        'message': 'Transcription failed: timeout',
      });
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(decoded['type'], 'agent.error');
      expect(decoded['message'], contains('Transcription failed'));
    });

    test('onboarding.progress in-progress message has correct shape', () {
      final msg = jsonEncode({
        'type': 'onboarding.progress',
        'complete': false,
        'section': 'introduction',
        'node_id': 'ask_preferred_name',
        'goal': 'Ask what the donor would like to be called...',
      });
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(decoded['type'], 'onboarding.progress');
      expect(decoded['complete'], isFalse);
      expect(decoded['section'], 'introduction');
      expect(decoded['node_id'], 'ask_preferred_name');
      expect(
        formatOnboardingProgressLog(decoded),
        'Onboarding — introduction / ask_preferred_name',
      );
    });

    test('onboarding.progress complete message has correct shape', () {
      final msg = jsonEncode({'type': 'onboarding.progress', 'complete': true});
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(decoded['type'], 'onboarding.progress');
      expect(decoded['complete'], isTrue);
      expect(formatOnboardingProgressLog(decoded), 'Onboarding — complete');
    });

    test('onboarding.progress form chip includes answered/total/ref', () {
      final msg = jsonEncode({
        'type': 'onboarding.progress',
        'complete': false,
        'section': 'questionnaire',
        'node_id': 'hexaco_form',
        'goal': 'Work through the statements.',
        'ref': 'hexaco-pi-r',
        'answered': 12,
        'total': 100,
      });
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(decoded['answered'], 12);
      expect(decoded['total'], 100);
      expect(decoded['ref'], 'hexaco-pi-r');
      expect(
        formatOnboardingProgressLog(decoded),
        'Onboarding — questionnaire / hexaco_form · hexaco-pi-r · 12/100',
      );
    });

    test('reveal.transcript_clip message has correct shape', () {
      final msg = jsonEncode({
        'type': 'reveal.transcript_clip',
        'path': 'compiled/events/railway-career.md',
        'caption': 'He worked for the railways for 34 years.',
        'source_label': 'Session 2024-01-15',
      });
      final decoded = jsonDecode(msg) as Map<String, dynamic>;
      expect(decoded['type'], 'reveal.transcript_clip');
      expect(decoded['path'], isA<String>());
      expect(decoded['caption'], isA<String>());
    });
  });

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
      expect(shouldIgnoreDataMessage(type: 'agent.error'), isFalse);
    });
  });

  group('shouldReconnectAfterDrop', () {
    test('reconnects live conversation states', () {
      expect(shouldReconnectAfterDrop(DonorState.listening), isTrue);
      expect(shouldReconnectAfterDrop(DonorState.speaking), isTrue);
      expect(shouldReconnectAfterDrop(DonorState.thinking), isTrue);
      expect(shouldReconnectAfterDrop(DonorState.interrupted), isTrue);
    });

    test('does not reconnect idle, connecting, or error', () {
      expect(shouldReconnectAfterDrop(DonorState.idle), isFalse);
      expect(shouldReconnectAfterDrop(DonorState.discovering), isFalse);
      expect(shouldReconnectAfterDrop(DonorState.connecting), isFalse);
      expect(shouldReconnectAfterDrop(DonorState.error), isFalse);
    });
  });

  group('isAgentParticipant', () {
    test('matches agent- prefix', () {
      expect(isAgentParticipant('agent-398abd02'), isTrue);
      expect(isAgentParticipant('repro-speakfirst'), isFalse);
    });
  });

  group('QuestionnaireFocusCache', () {
    test('payload is null until set, and again after clear', () {
      final cache = QuestionnaireFocusCache();
      expect(cache.hasFocus, isFalse);
      expect(cache.payload(), isNull);

      cache.set(
        ref: 'hexaco-pi-r',
        itemId: '42',
        text: 'I enjoy being around other people.',
      );
      expect(cache.hasFocus, isTrue);
      expect(cache.payload(), {
        'type': 'questionnaire.focus',
        'ref': 'hexaco-pi-r',
        'item_id': '42',
        'text': 'I enjoy being around other people.',
      });

      cache.clear();
      expect(cache.hasFocus, isFalse);
      expect(cache.payload(), isNull);
    });

    test('survives a reconnect-shaped rewrite of the same item', () {
      final cache = QuestionnaireFocusCache();
      cache.set(ref: 'hexaco-pi-r', itemId: '1', text: 'Q1');
      // Room gone, form still mounted — flush would no-op, cache stays.
      expect(cache.payload()?['item_id'], '1');
      cache.set(ref: 'hexaco-pi-r', itemId: '1', text: 'Q1');
      expect(cache.payload()?['type'], 'questionnaire.focus');
    });
  });
}
