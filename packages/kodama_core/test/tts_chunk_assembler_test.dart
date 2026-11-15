import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

/// `[uint32 offset BE][uint32 total BE][audio bytes…]`, as the backend sends.
Uint8List packet(int offset, int total, List<int> data) {
  final out = Uint8List(8 + data.length);
  final bd = ByteData.sublistView(out);
  bd.setUint32(0, offset, Endian.big);
  bd.setUint32(4, total, Endian.big);
  out.setRange(8, out.length, data);
  return out;
}

List<Uint8List> split(Uint8List audio, int chunkSize) => [
  for (var start = 0; start < audio.length; start += chunkSize)
    packet(
      start,
      audio.length,
      audio.sublist(start, (start + chunkSize).clamp(0, audio.length)),
    ),
];

void main() {
  group('TtsChunkAssembler', () {
    test('a reply that lost one chunk plays with that gap silent', () {
      final audio = Uint8List.fromList(
        List<int>.generate(792 * 50, (i) => 1 + i % 250),
      );
      final packets = split(audio, 792)..removeAt(27);
      final a = TtsChunkAssembler();
      for (final p in packets) {
        expect(a.add(p).outcome, isNot(TtsChunkOutcome.complete));
      }
      expect(a.inFlight, isTrue);
      final played = a.takePartial()!;
      expect(played.length, audio.length);
      expect(played.sublist(0, 792 * 27), audio.sublist(0, 792 * 27));
      expect(played.sublist(792 * 27, 792 * 28), everyElement(0));
      expect(played.sublist(792 * 28), audio.sublist(792 * 28));
      expect(a.inFlight, isFalse);
    });

    test('a reply missing its header or most of its bytes is dropped', () {
      final audio = Uint8List.fromList(
        List<int>.generate(792 * 20, (i) => i % 251),
      );
      final noHeader = TtsChunkAssembler();
      for (final p in split(audio, 792).skip(1)) {
        noHeader.add(p);
      }
      expect(noHeader.takePartial(), isNull);
      expect(noHeader.inFlight, isFalse);

      final half = TtsChunkAssembler();
      for (final p in split(audio, 792).take(10)) {
        half.add(p);
      }
      expect(half.takePartial(), isNull);
    });

    test('the next clip of a turn reveals one that lost a chunk', () {
      final first = Uint8List.fromList(
        List<int>.generate(792 * 20, (i) => 1 + i % 250),
      );
      final second = Uint8List.fromList(
        List<int>.generate(792 * 5, (i) => 1 + i % 240),
      );
      final a = TtsChunkAssembler();
      final firstPackets = split(first, 792);
      for (final (i, p) in firstPackets.indexed) {
        if (i == 7) continue;
        expect(a.startsNewClip(p), isFalse);
        a.add(p);
      }
      final secondPackets = split(second, 792);
      expect(a.startsNewClip(secondPackets.first), isTrue);
      final played = a.takePartial()!;
      expect(played.length, first.length);
      expect(played.sublist(792 * 7, 792 * 8), everyElement(0));
      final results = [for (final p in secondPackets) a.add(p)];
      expect(results.last.outcome, TtsChunkOutcome.complete);
      expect(results.last.audio, second);
    });

    test('nothing in flight starts no partial clip', () {
      final a = TtsChunkAssembler();
      expect(a.startsNewClip(packet(0, 10, List.filled(10, 1))), isFalse);
      a.add(packet(0, 10, List.filled(10, 1)));
      expect(a.inFlight, isFalse);
      expect(a.startsNewClip(packet(0, 10, List.filled(10, 1))), isFalse);
    });

    test('a single-chunk reply completes immediately', () {
      final audio = List<int>.generate(100, (i) => i % 256);
      final r = TtsChunkAssembler().add(packet(0, audio.length, audio));
      expect(r.outcome, TtsChunkOutcome.complete);
      expect(r.total, 100);
      expect(r.audio, Uint8List.fromList(audio));
    });

    test('a multi-chunk reply reassembles to the original bytes', () {
      final audio = Uint8List.fromList(
        List<int>.generate(40 * 1024, (i) => i % 251),
      );
      final asm = TtsChunkAssembler();
      final results = [for (final p in split(audio, 15 * 1024)) asm.add(p)];
      expect(results.first.outcome, TtsChunkOutcome.started);
      expect(results[1].outcome, TtsChunkOutcome.partial);
      expect(results.last.outcome, TtsChunkOutcome.complete);
      expect(results.last.audio, audio);
      expect(asm.inFlight, isFalse);
    });

    test('a retransmitted chunk does not complete the reply early', () {
      final audio = Uint8List.fromList(List<int>.generate(30, (i) => i + 1));
      final packets = split(audio, 10);
      final asm = TtsChunkAssembler();
      asm.add(packets[0]);
      asm.add(packets[1]);
      final dup = asm.add(packets[1]);
      expect(dup.outcome, TtsChunkOutcome.duplicate);
      final last = asm.add(packets[2]);
      expect(last.outcome, TtsChunkOutcome.complete);
      expect(last.audio, audio);
    });

    test('offset zero starts a fresh reply over an unfinished one', () {
      final asm = TtsChunkAssembler();
      asm.add(packet(0, 8, [1, 2, 3, 4]));
      final next = asm.add(packet(0, 3, [7, 8, 9]));
      expect(next.outcome, TtsChunkOutcome.complete);
      expect(next.audio, Uint8List.fromList([7, 8, 9]));
    });

    test('a packet shorter than its header is ignored', () {
      final asm = TtsChunkAssembler();
      expect(asm.add([0, 1, 2]).outcome, TtsChunkOutcome.tooShort);
      expect(asm.inFlight, isFalse);
    });

    test('a chunk beyond the declared total drops the buffer', () {
      final asm = TtsChunkAssembler();
      asm.add(packet(0, 8, [1, 2, 3, 4]));
      final bad = asm.add(packet(6, 8, [9, 9, 9, 9]));
      expect(bad.outcome, TtsChunkOutcome.outOfRange);
      expect(asm.inFlight, isFalse);
    });

    test('reset discards a partly assembled reply (barge-in)', () {
      final asm = TtsChunkAssembler();
      asm.add(packet(0, 8, [1, 2, 3, 4]));
      expect(asm.inFlight, isTrue);
      asm.reset();
      expect(asm.inFlight, isFalse);
      final fresh = asm.add(packet(0, 2, [5, 6]));
      expect(fresh.audio, Uint8List.fromList([5, 6]));
    });
  });

  group('speech format', () {
    test('ID3 and frame-sync headers are MP3, RIFF is WAV', () {
      expect(isMp3(Uint8List.fromList([0x49, 0x44, 0x33, 0x04])), isTrue);
      expect(isMp3(Uint8List.fromList([0xFF, 0xFB, 0x90])), isTrue);
      final wav = Uint8List.fromList([0x52, 0x49, 0x46, 0x46]);
      expect(isMp3(wav), isFalse);
      expect(speechExtension(wav), 'wav');
      expect(speechMimeType(wav), 'audio/wav');
      expect(
        speechMimeType(Uint8List.fromList([0x49, 0x44, 0x33])),
        'audio/mpeg',
      );
    });
  });
}
