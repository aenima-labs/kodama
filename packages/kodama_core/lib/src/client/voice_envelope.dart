import 'dart:math' as math;

/// Live loudness of the two voices in a session, for the presence visual.
///
/// The voice room writes band levels here at the analyser's rate (~30 Hz,
/// LiveKit's `createVisualizer`), and `PresenceClock` reads them on its own
/// ticker, so a syllable reaches the dust without rebuilding the session
/// screen. One voice session runs per process, hence [live].
class VoiceEnvelope {
  VoiceEnvelope({DateTime Function()? now}) : _now = now ?? DateTime.now;

  /// The envelope the running voice room feeds.
  static final live = VoiceEnvelope();

  /// A level older than this is treated as silence, so a visualizer that
  /// stops without a final empty frame cannot freeze the dust mid-word.
  static const staleAfter = Duration(milliseconds: 250);

  final DateTime Function() _now;

  final agentFollower = EnvelopeFollower();
  final micFollower = EnvelopeFollower();

  DateTime? _agentAt;
  DateTime? _micAt;

  bool _agentTapped = false;

  /// Whether an analyser is feeding the agent's voice and has heard it
  /// move. When false the visual falls back to the coarse active-speaker
  /// level, so a tap that only ever reads silence (a browser that will not
  /// route a remote stream into Web Audio) cannot mute the dust.
  bool get agentLive => _agentTapped && agentFollower.hasSignal;

  /// 0..1 Kodama's voice, normalised and gated.
  double get agent => _fresh(_agentAt) ? agentFollower.value : 0;

  /// 0..1 the listener's microphone, normalised and gated.
  double get mic => _fresh(_micAt) ? micFollower.value : 0;

  bool _fresh(DateTime? at) =>
      at != null && _now().difference(at) <= staleAfter;

  /// One analyser frame for the agent's track: its band levels, any scale.
  void feedAgent(Iterable<Object?> bands) {
    final at = _now();
    agentFollower.feed(meanLevel(bands), at);
    _agentAt = at;
    _agentTapped = true;
  }

  void feedMic(Iterable<Object?> bands) {
    final at = _now();
    micFollower.feed(meanLevel(bands), at);
    _micAt = at;
  }

  void clearAgent() {
    _agentTapped = false;
    _agentAt = null;
    agentFollower.reset();
  }

  void clearMic() {
    _micAt = null;
    micFollower.reset();
  }

  void reset() {
    clearAgent();
    clearMic();
  }

  /// Mean of the numeric entries in [bands]; 0 for an empty frame.
  static double meanLevel(Iterable<Object?> bands) {
    var sum = 0.0;
    var n = 0;
    for (final b in bands) {
      if (b is! num || b.isNaN || b.isInfinite) continue;
      sum += b.toDouble();
      n++;
    }
    return n == 0 ? 0 : sum / n;
  }
}

/// Turns a raw analyser level into a 0..1 envelope that means the same on
/// every platform.
///
/// The web analyser reports dB-compressed bands (silence near 0, speech
/// around 0.6–0.9) and the native taps their own scale, so absolute levels
/// are useless. The follower tracks a noise floor that drops fast and rises
/// slowly, and a peak that rises fast and decays slowly, and reports where
/// the input sits between them. Below [gate] it reads as silence.
class EnvelopeFollower {
  EnvelopeFollower({
    this.floorRise = const Duration(seconds: 4),
    this.peakFall = const Duration(seconds: 3),
    this.minSpan = 0.08,
    this.gate = 0.1,
  });

  final Duration floorRise;
  final Duration peakFall;

  /// Smallest floor-to-peak span, so steady room noise is not stretched
  /// into full-scale motion.
  final double minSpan;
  final double gate;

  double? _floor;
  double _peak = 0;
  DateTime? _at;
  double _value = 0;

  double get value => _value;

  /// Whether the input has ever risen well above its floor, i.e. carried
  /// a voice rather than a flat line.
  bool get hasSignal => _hasSignal;
  bool _hasSignal = false;

  void reset() {
    _hasSignal = false;
    _floor = null;
    _peak = 0;
    _at = null;
    _value = 0;
  }

  void feed(double x, DateTime at) {
    final last = _at;
    _at = at;
    final dt = last == null
        ? 0.0
        : (at.difference(last).inMicroseconds / 1e6).clamp(0.0, 1.0);
    final floor = _floor;
    if (floor == null || x < floor) {
      _floor = x;
    } else {
      _floor = floor + (x - floor) * _ease(dt, floorRise);
    }
    if (x > _peak) {
      _peak = x;
    } else {
      final rest = _floor! + minSpan;
      _peak = math.max(rest, _peak + (rest - _peak) * _ease(dt, peakFall));
    }
    // The resting peak sits at floor + minSpan, so only a louder input
    // counts as signal.
    if (x - _floor! > minSpan * 1.5) _hasSignal = true;
    final span = math.max(minSpan, _peak - _floor!);
    final level = ((x - _floor!) / span).clamp(0.0, 1.0);
    _value = level < gate ? 0 : (level - gate) / (1 - gate);
  }

  static double _ease(double dt, Duration tau) =>
      1 - math.exp(-dt / (tau.inMicroseconds / 1e6));
}
