import 'dart:typed_data';

/// What [TtsChunkAssembler.add] did with one `tts.audio` packet.
enum TtsChunkOutcome {
  /// The packet was shorter than its 8-byte header.
  tooShort,

  /// The packet started a new reply buffer.
  started,

  /// A retransmission of a chunk already copied in; nothing changed.
  duplicate,

  /// The chunk did not fit its declared total; the buffer was dropped.
  outOfRange,

  /// The chunk was copied in and more are expected.
  partial,

  /// The final chunk arrived; [TtsChunkResult.audio] holds the whole reply.
  complete,
}

class TtsChunkResult {
  const TtsChunkResult(this.outcome, {this.total = 0, this.audio});

  final TtsChunkOutcome outcome;

  /// Declared size of the reply this packet belongs to, when known.
  final int total;

  /// The assembled audio, only on [TtsChunkOutcome.complete].
  final Uint8List? audio;
}

/// Reassembles chunked `tts.audio` data-channel messages.
///
/// The backend splits each audio blob into messages of at most 800 bytes, each prefixed
/// with `[uint32 offset BE][uint32 total BE]`. Chunks accumulate here and the
/// audio is released only when every byte has arrived.
class TtsChunkAssembler {
  Uint8List? _buf;
  int _expectedTotal = 0;
  int _received = 0;

  /// Offsets already copied into the buffer. A reliable-channel retransmission
  /// of the same chunk must not count twice: that marks the buffer complete
  /// while a later region is still zeros, which plays as a click or a burst
  /// of silence mid-word.
  final Set<int> _seenOffsets = {};

  /// True while a reply is partly assembled.
  bool get inFlight => _buf != null;

  /// True when [raw] would start a new clip while another is still partly
  /// assembled. A turn sends several clips in a row (a filler, then the
  /// reply sentence by sentence), so a clip that lost a chunk is otherwise
  /// discarded unheard when the next one starts; the caller takes it with
  /// [takePartial] first.
  bool startsNewClip(List<int> raw) {
    if (_buf == null || raw.length < 8) return false;
    final bd = ByteData.sublistView(Uint8List.fromList(raw.sublist(0, 8)));
    return bd.getUint32(0, Endian.big) == 0 ||
        bd.getUint32(4, Endian.big) != _expectedTotal;
  }

  TtsChunkResult add(List<int> raw) {
    if (raw.length < 8) return const TtsChunkResult(TtsChunkOutcome.tooShort);
    final bytes = Uint8List.fromList(raw);
    final bd = ByteData.sublistView(bytes);
    final offset = bd.getUint32(0, Endian.big);
    final total = bd.getUint32(4, Endian.big);
    final chunk = Uint8List.sublistView(bytes, 8);

    var started = false;
    if (offset == 0 || _buf == null || _expectedTotal != total) {
      _buf = Uint8List(total);
      _expectedTotal = total;
      _received = 0;
      _seenOffsets.clear();
      started = true;
    }

    if (_seenOffsets.contains(offset)) {
      return TtsChunkResult(TtsChunkOutcome.duplicate, total: total);
    }

    if (offset + chunk.length > _expectedTotal) {
      reset();
      return TtsChunkResult(TtsChunkOutcome.outOfRange, total: total);
    }

    _buf!.setRange(offset, offset + chunk.length, chunk);
    _seenOffsets.add(offset);
    _received += chunk.length;

    if (_received >= _expectedTotal) {
      final audio = _buf!;
      reset();
      return TtsChunkResult(
        TtsChunkOutcome.complete,
        total: total,
        audio: audio,
      );
    }
    return TtsChunkResult(
      started ? TtsChunkOutcome.started : TtsChunkOutcome.partial,
      total: total,
    );
  }

  /// The reply in flight with its missing chunks left silent, or null. A
  /// reliable LiveKit channel can still lose a message: the SFU drops one
  /// for a subscriber that reads too slowly, and a reply missing a single
  /// 16 ms chunk then never completed and never played. Returns the buffer
  /// when the first chunk (the WAV header) and at least [minShare] of the
  /// bytes arrived. Resets either way.
  Uint8List? takePartial({double minShare = 0.9}) {
    final buf = _buf;
    final playable =
        buf != null &&
        _seenOffsets.contains(0) &&
        _received >= _expectedTotal * minShare;
    reset();
    return playable ? buf : null;
  }

  /// Drops whatever partial reply is in flight (barge-in, session end).
  void reset() {
    _buf = null;
    _expectedTotal = 0;
    _received = 0;
    _seenOffsets.clear();
  }
}
