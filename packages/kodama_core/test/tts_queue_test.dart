import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

/// A player whose clips finish only when the test says so.
class _ManualPlayer {
  final started = <int>[];
  final _finish = <Completer<void>>[];

  Future<void> playToEnd(Uint8List clip) {
    started.add(clip.first);
    final done = Completer<void>();
    _finish.add(done);
    return done.future;
  }

  void finish(int i) => _finish[i].complete();
  void fail(int i) => _finish[i].completeError(StateError('decoder'));
}

Uint8List _clip(int id) => Uint8List.fromList([id, 0, 0]);

Future<void> _settle() async {
  for (var i = 0; i < 10; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}

void main() {
  test('clips play one after another, in arrival order', () async {
    final player = _ManualPlayer();
    final queue = TtsQueue(player.playToEnd);

    queue.add(_clip(1)); // filler
    queue.add(_clip(2)); // reply, first sentence
    queue.add(_clip(3)); // reply, the rest
    await _settle();
    expect(player.started, [1], reason: 'the filler must not be cut off');
    expect(queue.pending, 2);

    player.finish(0);
    await _settle();
    expect(player.started, [1, 2]);

    player.finish(1);
    await _settle();
    expect(player.started, [1, 2, 3]);

    player.finish(2);
    await _settle();
    expect(queue.busy, isFalse);
  });

  test('a clip arriving after the queue ran dry plays at once', () async {
    final player = _ManualPlayer();
    final queue = TtsQueue(player.playToEnd);

    queue.add(_clip(1));
    await _settle();
    player.finish(0);
    await _settle();
    expect(queue.busy, isFalse);

    queue.add(_clip(2));
    await _settle();
    expect(player.started, [1, 2]);
  });

  test('clear drops queued clips, and the stopped clip does not resume them',
      () async {
    final player = _ManualPlayer();
    final queue = TtsQueue(player.playToEnd);

    queue.add(_clip(1));
    queue.add(_clip(2));
    await _settle();
    queue.clear(); // barge-in: tts.stop
    player.finish(0); // the stopped player finally reports
    await _settle();
    expect(player.started, [1]);
    expect(queue.busy, isFalse);

    queue.add(_clip(3)); // the next turn
    await _settle();
    expect(player.started, [1, 3]);
  });

  test('a clip that fails to play does not stall the rest', () async {
    final player = _ManualPlayer();
    final logs = <String>[];
    final queue = TtsQueue(player.playToEnd, onLog: logs.add);

    queue.add(_clip(1));
    queue.add(_clip(2));
    await _settle();
    player.fail(0);
    await _settle();
    expect(player.started, [1, 2]);
    expect(logs.single, contains('TTS clip failed'));
  });

  test('estimatedSpeechDuration reads WAV headers and MP3 bit rate', () {
    final wav = Uint8List(44 + 32000);
    wav.setAll(0, 'RIFF'.codeUnits);
    final header = ByteData.sublistView(wav);
    header.setUint32(28, 32000, Endian.little); // 16 kHz mono 16-bit
    header.setUint32(40, 32000, Endian.little);
    expect(estimatedSpeechDuration(wav), const Duration(seconds: 1));

    final mp3 = Uint8List(16000)..setAll(0, [0x49, 0x44, 0x33]);
    expect(estimatedSpeechDuration(mp3), const Duration(seconds: 1));

    expect(estimatedSpeechDuration(Uint8List.fromList([1, 2, 3])), isNull);
  });
}
