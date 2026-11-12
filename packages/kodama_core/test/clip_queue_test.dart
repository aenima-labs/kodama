import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/src/client/tts/clip_queue.dart';

Uint8List clip(int id) => Uint8List.fromList([id]);

void main() {
  test('clips play one after another, in order', () async {
    final log = <String>[];
    final ends = <int, Completer<void>>{};
    final queue = ClipQueue((audio, stopped) {
      final id = audio.first;
      log.add('start $id');
      ends[id] = Completer<void>();
      return ends[id]!.future.then((_) => log.add('end $id'));
    });
    final first = queue.add(clip(1));
    final second = queue.add(clip(2));
    await pumpEventQueue();
    expect(log, ['start 1']);
    ends[1]!.complete();
    await first;
    await pumpEventQueue();
    expect(log, ['start 1', 'end 1', 'start 2']);
    ends[2]!.complete();
    await second;
    expect(log, ['start 1', 'end 1', 'start 2', 'end 2']);
  });

  test('stop ends the clip playing and drops the waiting ones', () async {
    final started = <int>[];
    final queue = ClipQueue((audio, stopped) {
      started.add(audio.first);
      return stopped;
    });
    final first = queue.add(clip(1));
    final second = queue.add(clip(2));
    await pumpEventQueue();
    queue.stop();
    await first;
    await second;
    expect(started, [1]);

    // The next reply plays as usual.
    final next = queue.add(clip(3));
    await pumpEventQueue();
    expect(started, [1, 3]);
    queue.stop();
    await next;
  });

  test('a failing clip does not block the next one', () async {
    final started = <int>[];
    final queue = ClipQueue((audio, stopped) async {
      started.add(audio.first);
      if (audio.first == 1) throw StateError('player wedged');
    });
    await expectLater(queue.add(clip(1)), throwsStateError);
    await queue.add(clip(2));
    expect(started, [1, 2]);
  });

  test('wavDuration reads the header', () {
    final wav = Uint8List(44 + 32000);
    wav.setAll(0, 'RIFF'.codeUnits);
    ByteData.sublistView(wav).setUint32(28, 16000, Endian.little);
    expect(wavDuration(wav), const Duration(seconds: 2));
    expect(wavDuration(Uint8List.fromList([0x49, 0x44, 0x33, 0])), isNull);
  });
}
