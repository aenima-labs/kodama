import 'dart:collection';
import 'dart:typed_data';

/// Plays assembled `tts.audio` clips one after another.
///
/// The agent sends a reply as several clips (a filler such as "Hmm.", then
/// the reply sentence by sentence), synthesizing the next clip while this
/// one plays. Handing each clip straight to the player would cut off the one
/// still playing, so clips wait here until the one before has finished.
///
/// [clear] (barge-in, `tts.stop`, session end) drops every queued clip; the
/// caller stops the player itself.
class TtsQueue {
  TtsQueue(this._playToEnd, {void Function(String message)? onLog})
    : _onLog = onLog;

  /// Plays one clip and completes when it has finished playing.
  final Future<void> Function(Uint8List clip) _playToEnd;
  final void Function(String message)? _onLog;

  final _pending = Queue<Uint8List>();
  bool _draining = false;

  /// Bumped by [clear] so a drain loop still awaiting a stopped clip exits
  /// instead of playing what was queued behind it.
  int _generation = 0;

  /// Clips waiting behind the one playing.
  int get pending => _pending.length;

  /// True while a clip is playing or waiting.
  bool get busy => _draining || _pending.isNotEmpty;

  void add(Uint8List clip) {
    _pending.add(clip);
    if (!_draining) _drain();
  }

  void clear() {
    _generation++;
    _pending.clear();
    _draining = false;
  }

  Future<void> _drain() async {
    _draining = true;
    final generation = _generation;
    while (_pending.isNotEmpty && generation == _generation) {
      final clip = _pending.removeFirst();
      try {
        await _playToEnd(clip);
      } catch (e) {
        _onLog?.call('TTS clip failed: $e — moving to the next one.');
      }
    }
    if (generation == _generation) _draining = false;
  }
}
