import 'dart:async';
import 'dart:typed_data';

/// Plays the audio clips of a reply one after another.
///
/// Kodama sends a reply as one clip, or, with the presence setting
/// `speech.clauses` on, as its first sentence and then the rest. A clip that
/// arrives while another plays waits for it to finish instead of cutting it
/// off. [stop] drops the clip playing and every clip still waiting (barge-in,
/// `tts.stop`); clips added after it play normally.
class ClipQueue {
  ClipQueue(this._playToEnd);

  /// Plays one clip and completes when it has finished playing, or as soon
  /// as `stopped` completes.
  final Future<void> Function(Uint8List audio, Future<void> stopped) _playToEnd;

  Future<void> _tail = Future<void>.value();
  Completer<void> _stopped = Completer<void>();

  /// Queues [audio]; the future completes when it has played or was dropped.
  Future<void> add(Uint8List audio) {
    final stopped = _stopped;
    final run = _tail.then((_) async {
      if (stopped.isCompleted) return;
      await _playToEnd(audio, stopped.future);
    });
    _tail = run.catchError((Object _) {});
    return run;
  }

  /// Drops the clip playing and the clips waiting behind it.
  void stop() {
    if (!_stopped.isCompleted) _stopped.complete();
    _stopped = Completer<void>();
  }
}

/// How long [audio] plays, read from a WAV header; null for other formats.
Duration? wavDuration(Uint8List audio) {
  if (audio.length < 44 ||
      audio[0] != 0x52 || // R
      audio[1] != 0x49 || // I
      audio[2] != 0x46 || // F
      audio[3] != 0x46) {
    return null;
  }
  final header = ByteData.sublistView(audio);
  final byteRate = header.getUint32(28, Endian.little);
  if (byteRate == 0) return null;
  return Duration(microseconds: (audio.length - 44) * 1000000 ~/ byteRate);
}
