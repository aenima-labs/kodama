import 'dart:math' as math;

import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';

import '../motion.dart';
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
    required this.driftPhase,
    required this.orbitPhase,
    required this.blowPhase,
    required this.liftPhase,
    required this.blowAngle,
    required this.drive,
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

  /// Integrated stardust tumble. Advances with [PresenceDrive.drift].
  final double driftPhase;

  /// Integrated stardust vortex. Advances with [PresenceDrive.orbit], and
  /// with the voice gust while [PresenceDrive.speech] is on.
  final double orbitPhase;

  /// Integrated stardust fan. Advances with [PresenceDrive.blow].
  final double blowPhase;

  /// Integrated upward recirculation. Advances with [PresenceDrive.lift].
  final double liftPhase;

  /// Fan heading, radians from straight up. Oscillates between −60° and
  /// −30°; the sign stays negative so the tilt never flips side.
  final double blowAngle;

  final PresenceDrive drive;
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
  });

  final SessionMood mood;

  /// 0..1 live voice energy, smoothed before it reaches the styles.
  final double amplitude;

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

  /// Radians per second at drift/orbit/blow/lift of 1. Idle orbit (0.48)
  /// is about one turn every twelve seconds.
  static const _driftRate = 0.55;
  static const _orbitRate = 1.15;
  static const _blowRate = 0.9;
  static const _liftRate = 0.45;

  /// Quiet moods (dormant / interrupted / idle) paint at ~30 fps.
  static const _idleInterval = 1 / 30;

  /// Speaking and other high-energy moods paint at ~45 fps.
  static const _activeInterval = 1 / 45;

  late final Ticker _ticker;
  Duration _lastTick = Duration.zero;
  Duration _lastPaint = Duration.zero;
  bool _paintNow = true;

  double _time = 0;
  double _flowPhase = 0;
  double _churnPhase = 0;
  double _pulsePhase = 0;
  double _spinPhase = 0;
  double _driftPhase = 0;
  double _orbitPhase = 0;
  double _blowPhase = 0;
  double _liftPhase = 0;
  double _voice = 0;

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

    // Attack faster than release, so a syllable registers immediately but
    // the formation doesn't collapse between words.
    final target = widget.amplitude.clamp(0.0, 1.0);
    final rate = target > _voice ? 14.0 : 4.0;
    _voice += (target - _voice) * math.min(1, dt * rate);

    final drive = blended.withVoice(_voice, errorTint: widget.errorTint);
    // Voice gusts travel only while speaking. Listening stays slow even
    // when the mic is hot. Quiet speech holds at 0.55; a full syllable
    // reaches 1.65.
    final speechWind = 1 + drive.speech * ((0.55 + 1.1 * _voice) - 1);
    _flowPhase += dt * drive.energy * drive.flow * _flowRate * speechWind;
    _churnPhase += dt * drive.mutation * 3.5;
    _pulsePhase += dt * (0.14 + drive.energy * 0.5 + _voice * 0.8);
    final thinkSeconds = KMotion.thinkRotation.inMilliseconds / 1000;
    _spinPhase += dt * drive.gapSpin * (2 * math.pi / thinkSeconds);
    _driftPhase += dt * drive.drift * _driftRate;
    _orbitPhase += dt * drive.orbit * _orbitRate * speechWind;
    _blowPhase += dt * drive.blow * _blowRate;
    _liftPhase += dt * drive.lift * _liftRate;
    _drive = drive;

    // Integrate every vsync so motion stays smooth in time; only rebuild
    // the tree at an activity-scaled interval. The strokes are static
    // shapes, not fast motion — 30–45 fps is indistinguishable, and on a
    // 120 Hz panel this halves or thirds the brush work.
    final activity = drive.energy + _voice;
    final minInterval = activity < 0.45 ? _idleInterval : _activeInterval;
    final sincePaint = (elapsed - _lastPaint).inMicroseconds / 1e6;
    if (_paintNow || sincePaint >= minInterval) {
      _paintNow = false;
      _lastPaint = elapsed;
      setState(() {});
    }
  }

  /// Heading of the fan, radians from straight up. One lap of
  /// [KMotion.thinkRotation] swings it from −60° to −30° and back.
  static double _blowAngle(double time) {
    const lo = -60 * math.pi / 180;
    const hi = -30 * math.pi / 180;
    final seconds = KMotion.thinkRotation.inMilliseconds / 1000;
    final wobble = math.sin(time * (2 * math.pi / seconds));
    return (lo + hi) / 2 + (hi - lo) / 2 * wobble;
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
      driftPhase: _driftPhase,
      orbitPhase: _orbitPhase,
      blowPhase: _blowPhase,
      liftPhase: _liftPhase,
      blowAngle: _blowAngle(_time),
      drive: _drive,
    ),
  );
}
