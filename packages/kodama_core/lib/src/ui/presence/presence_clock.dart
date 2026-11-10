import 'dart:math' as math;
import 'dart:typed_data';

import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';

import '../../client/voice_envelope.dart';
import '../motion.dart';
import 'dust_drive.dart';
import 'presence_drive.dart';
import 'presence_mood.dart';

/// Everything a presence style needs to paint one frame.
///
/// The phase scalars are *integrated* rather than derived from [time],
/// which is the whole point of them: a column's position is
/// `flowPhase * speed`, so when the mood changes the speed the motion keeps
/// going from where it was instead of teleporting. That lets every style be
/// a pure function of this frame — no per-style simulation state, no
/// mutation during paint.
@immutable
class PresenceFrame {
  const PresenceFrame({
    required this.time,
    required this.flowPhase,
    required this.churnPhase,
    required this.pulsePhase,
    required this.spinPhase,
    required this.drive,
    this.dust = const DustDrive(),
    this.dustSpin = 0,
    this.dustRing = 0,
    this.dustLane = 0,
    this.sheenPhase = 0,
    this.nod = 0,
    this.mic = 0,
    this.speechEcho,
  });

  /// Seconds since the visual mounted. For wobble and noise, never for
  /// anything whose speed changes with the mood.
  final double time;

  /// Integrated travel. Signed like [PresenceDrive.flow], so it *decreases*
  /// while things are falling; styles that want a descending value use
  /// `-flowPhase`.
  final double flowPhase;

  /// Integrated content change — glyph re-rolls, ink edge churn.
  final double churnPhase;

  /// Integrated expansion, always advancing: ring births, blot breathing.
  final double pulsePhase;

  /// Integrated ensō-gap rotation. Advances with [PresenceDrive.gapSpin]
  /// so a mood change in spin rate keeps going from where it was.
  final double spinPhase;

  final PresenceDrive drive;

  /// Stardust's own drive, eased per axis.
  final DustDrive dust;

  /// Integrated stardust spin, radians. Stops while [DustDrive.hang].
  final double dustSpin;

  /// Integrated travel round the thinking ring, radians.
  final double dustRing;

  /// Integrated radial travel along the mote lanes, in lane lengths.
  final double dustLane;

  /// Integrated sweep of the tree's gold sheen, radians; the highlight
  /// sits at `0.5 - 0.5 * cos(sheenPhase)` across the tree.
  final double sheenPhase;

  /// 0..1..0 heard-but-silent nod. See [DustLatch].
  final double nod;

  /// 0..1 smoothed listener voice, gated to listening.
  final double mic;

  /// Kodama's fast speech envelope, newest first, one sample per
  /// [echoStep] seconds. Lets the dust delay a syllable by distance so it
  /// travels outward.
  final Float32List? speechEcho;

  static const echoStep = 1 / 60;

  /// Speech envelope [seconds] ago; 0 past the buffer.
  double speechAgo(double seconds) {
    final echo = speechEcho;
    if (echo == null || echo.isEmpty) return 0;
    final i = (seconds / echoStep).round();
    if (i < 0) return echo.first;
    if (i >= echo.length) return 0;
    return echo[i];
  }
}

/// Deterministic 0..1 noise from up to three integer coordinates. Styles use
/// it in place of a `Random` so a particle's character is stable across
/// frames without storing anything.
double presenceHash(int a, [int b = 0, int c = 0]) {
  var h = a * 374761393 + b * 668265263 + c * 2147483647;
  h = (h ^ (h >> 13)) * 1274126177;
  h = h ^ (h >> 16);
  return (h & 0x7fffffff) / 0x7fffffff;
}

/// The radius the centered styles (ink ensō, ink blot, rings) draw
/// within. They share a full-bleed canvas with the falling styles, so they
/// need a focal size of their own rather than filling it.
double focalRadius(Size size) => math.min(size.shortestSide * 0.34, 150);

/// Drives every presence style: one ticker, one mood cross-fade, one
/// smoothed voice level, rebuilding [builder] each frame.
class PresenceClock extends StatefulWidget {
  const PresenceClock({
    super.key,
    required this.mood,
    required this.builder,
    this.amplitude = 0,
    this.errorTint = false,
    this.envelope,
  });

  final SessionMood mood;

  /// 0..1 live voice energy, smoothed before it reaches the styles. The
  /// coarse active-speaker level; [envelope] wins while it is live.
  final double amplitude;

  /// Per-syllable voice levels. Defaults to [VoiceEnvelope.live], which the
  /// session's voice room feeds.
  final VoiceEnvelope? envelope;

  final bool errorTint;

  final Widget Function(BuildContext context, PresenceFrame frame) builder;

  @override
  State<PresenceClock> createState() => _PresenceClockState();
}

class _PresenceClockState extends State<PresenceClock>
    with SingleTickerProviderStateMixin {
  /// How far the falling styles travel per second at full energy, in screen
  /// heights. Tuned to leaf-fall rather than the Matrix's streak speed.
  static const _flowRate = 0.42;

  /// Quiet moods (dormant / interrupted / idle) paint at 30 fps.
  static const _idleInterval = 1 / 30;

  /// Speaking, thinking and listening paint at 60 fps. Both rates divide
  /// 60 and 120 Hz, so motion advances by even steps instead of judder.
  static const _activeInterval = 1 / 60;

  /// Slack under the interval, so vsync jitter does not skip a frame.
  static const _intervalSlack = 0.002;

  static const _echoLength = 96;

  late final Ticker _ticker;
  Duration _lastTick = Duration.zero;
  Duration _lastPaint = Duration.zero;
  bool _paintNow = true;

  double _time = 0;
  double _flowPhase = 0;
  double _churnPhase = 0;
  double _pulsePhase = 0;
  double _spinPhase = 0;
  double _voice = 0;

  late DustLatch _latch;
  late DustDrive _dust;
  double _dustSpin = 0;
  double _dustRing = 0;
  double _dustLane = 0;
  double _sheenPhase = 0;
  double _speech = 0;
  double _mic = 0;
  double _nod = 0;
  final _echo = Float32List(_echoLength);
  int _echoHead = 0;
  double _echoDue = 0;

  /// 0..1 progress of the cross-fade from [_from] to [_to].
  double _fade = 1;
  late PresenceDrive _from;
  late PresenceDrive _to;
  late PresenceDrive _drive;

  @override
  void initState() {
    super.initState();
    _from = PresenceDrive.forMood(widget.mood);
    _to = _from;
    _drive = _from.withVoice(0, errorTint: widget.errorTint);
    _latch = DustLatch(widget.mood);
    _dust = DustDrive.forMood(_latch.shown);
    _ticker = createTicker(_onTick)..start();
  }

  @override
  void didUpdateWidget(covariant PresenceClock oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.mood != widget.mood) {
      _from = _drive;
      _to = PresenceDrive.forMood(widget.mood);
      _fade = 0;
      _paintNow = true;
    }
  }

  void _onTick(Duration elapsed) {
    // Clamped so a dropped frame or a backgrounded app resumes smoothly
    // instead of jumping the whole formation forward.
    final dt = ((elapsed - _lastTick).inMicroseconds / 1e6).clamp(0.0, 1 / 20);
    _lastTick = elapsed;
    if (dt <= 0) return;

    _time += dt;

    final settleSeconds = KMotion.settle.inMilliseconds / 1000;
    if (_fade < 1) {
      _fade = math.min(1, _fade + dt / settleSeconds);
    }
    final blended = PresenceDrive.lerp(_from, _to, _fade);

    // The analyser's per-syllable level when the room has one, else the
    // coarse active-speaker level the screen passes in. Both only count
    // while speaking; the listener's voice only while listening.
    final envelope = widget.envelope ?? VoiceEnvelope.live;
    final speaking = widget.mood == SessionMood.speaking;
    final agent = !speaking
        ? 0.0
        : envelope.agentLive
        ? envelope.agent
        : widget.amplitude.clamp(0.0, 1.0);
    final mic = widget.mood == SessionMood.listening ? envelope.mic : 0.0;

    // Attack faster than release, so a syllable registers immediately but
    // the formation doesn't collapse between words.
    final rate = agent > _voice ? 14.0 : 4.0;
    _voice += (agent - _voice) * math.min(1, dt * rate);
    // The dust follows syllables, so its envelope is much quicker.
    _speech = _follow(_speech, agent, dt, attack: 0.02, release: 0.15);
    _mic = _follow(_mic, mic, dt, attack: 0.03, release: 0.2);

    final drive = blended.withVoice(_voice, errorTint: widget.errorTint);
    _flowPhase += dt * drive.energy * drive.flow * _flowRate;
    _churnPhase += dt * drive.mutation * 3.5;
    _pulsePhase += dt * (0.14 + drive.energy * 0.5 + _voice * 0.8);
    final thinkSeconds = KMotion.thinkRotation.inMilliseconds / 1000;
    _spinPhase += dt * drive.gapSpin * (2 * math.pi / thinkSeconds);
    _drive = drive;

    final shown = _latch.step(widget.mood, _time);
    _dust = _dust.approach(
      DustDrive.forMood(shown),
      dt,
      holds: DustDrive.holdsFor(shown),
    );
    _nod = _latch.nodAt(_time);
    final moving = 1 - _dust.hang;
    _dustSpin += dt * _dust.spin * moving;
    _dustRing += dt * (0.4 + 1.6 * _dust.ring) * moving;
    // Kodama's voice carries the dust out; the listener's draws it in.
    final lane =
        _dust.lane + _dust.speech * 0.55 * _speech - _dust.listen * 0.35 * _mic;
    _dustLane += dt * lane * moving;
    _sheenPhase +=
        dt * _dust.sheen * (2 * math.pi / DustDrive.sheenSeconds) * moving;
    _echoDue += dt;
    while (_echoDue >= PresenceFrame.echoStep) {
      _echoDue -= PresenceFrame.echoStep;
      _echoHead = (_echoHead + 1) % _echoLength;
      _echo[_echoHead] = _speech;
    }

    // Integrate every vsync so motion stays smooth in time; only rebuild
    // the tree at an activity-scaled interval. The strokes are static
    // shapes, not fast motion — 30–45 fps is indistinguishable, and on a
    // 120 Hz panel this halves or thirds the brush work.
    final activity =
        drive.energy + _voice + _dust.ring + _dust.flow * 0.3 + _mic + _nod;
    final minInterval = activity < 0.45 ? _idleInterval : _activeInterval;
    final sincePaint = (elapsed - _lastPaint).inMicroseconds / 1e6;
    if (_paintNow || sincePaint >= minInterval - _intervalSlack) {
      _paintNow = false;
      _lastPaint = elapsed;
      setState(() {});
    }
  }

  static double _follow(
    double from,
    double to,
    double dt, {
    required double attack,
    required double release,
  }) {
    final tau = to > from ? attack : release;
    return from + (to - from) * (1 - math.exp(-dt / tau));
  }

  /// The echo buffer newest first, copied so the frame stays immutable.
  Float32List _echoSnapshot() {
    final out = Float32List(_echoLength);
    for (var i = 0; i < _echoLength; i++) {
      out[i] = _echo[(_echoHead - i + _echoLength) % _echoLength];
    }
    return out;
  }

  @override
  void dispose() {
    _ticker.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(
    context,
    PresenceFrame(
      time: _time,
      flowPhase: _flowPhase,
      churnPhase: _churnPhase,
      pulsePhase: _pulsePhase,
      spinPhase: _spinPhase,
      drive: _drive,
      dust: _dust,
      dustSpin: _dustSpin,
      dustRing: _dustRing,
      dustLane: _dustLane,
      sheenPhase: _sheenPhase,
      nod: _nod,
      mic: _mic,
      speechEcho: _echoSnapshot(),
    ),
  );
}
