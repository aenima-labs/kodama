import 'dart:math' as math;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../motion.dart';
import 'ripple_painter.dart';
import 'whirlwind_painter.dart';

/// The mood the whirlwind is currently expressing. Every value maps to a
/// distinct motion character so state is legible from behavior alone, with
/// no text anywhere on screen — mirroring the LED grammar from the hardware
/// spec ("breathing = idle, pulse = listening, steady = speaking").
enum SessionMood {
  /// Locked. No session. Desaturated, nearly still.
  dormant,

  /// Unlocking — the whirlwind is spinning up from stillness.
  waking,

  /// Session live, nothing happening yet.
  idle,

  /// Mic open, listening for the donor.
  listening,

  /// The agent is reasoning about a reply.
  thinking,

  /// The agent is deciding whether to speak at all.
  deciding,

  /// Heard the donor but chose to stay quiet.
  heardButSilent,

  /// The agent is speaking.
  speaking,

  /// Something went wrong.
  error,
}

/// Target shape values for one mood. [Whirlwind] cross-fades between the
/// previous and next mood's targets over [KMotion.settle] whenever the mood
/// changes, so the gusts never snap between states.
class _WhirlwindTargets {
  const _WhirlwindTargets({
    required this.intensity,
    required this.spread,
    required this.breathIntensity,
  });

  /// 0..1 — overall opacity/presence of the whole formation.
  final double intensity;

  /// 0..1 — how wide and chaotic each gust's curl is. Low reads as a tight,
  /// orderly swirl; high reads as turbulent.
  final double spread;

  /// 0..1 — how strongly intensity breathes/pulses over time.
  final double breathIntensity;

  static _WhirlwindTargets forMood(SessionMood mood) {
    switch (mood) {
      case SessionMood.dormant:
        return const _WhirlwindTargets(
          intensity: 0.25,
          spread: 0.15,
          breathIntensity: 0.3,
        );
      case SessionMood.waking:
        return const _WhirlwindTargets(
          intensity: 0.5,
          spread: 0.25,
          breathIntensity: 0.6,
        );
      case SessionMood.idle:
      case SessionMood.listening:
        return const _WhirlwindTargets(
          intensity: 1,
          spread: 0.2,
          breathIntensity: 1,
        );
      case SessionMood.thinking:
        return const _WhirlwindTargets(
          intensity: 1,
          spread: 0.75,
          breathIntensity: 0.6,
        );
      case SessionMood.deciding:
        return const _WhirlwindTargets(
          intensity: 0.85,
          spread: 0.7,
          breathIntensity: 0.5,
        );
      case SessionMood.heardButSilent:
        return const _WhirlwindTargets(
          intensity: 0.45,
          spread: 0.15,
          breathIntensity: 0.35,
        );
      case SessionMood.speaking:
        return const _WhirlwindTargets(
          intensity: 1,
          spread: 0.1,
          breathIntensity: 0.9,
        );
      case SessionMood.error:
        return const _WhirlwindTargets(
          intensity: 0.9,
          spread: 1,
          breathIntensity: 0.25,
        );
    }
  }

  static double _lerp(double a, double b, double t) => a + (b - a) * t;

  static _WhirlwindTargets lerp(
    _WhirlwindTargets a,
    _WhirlwindTargets b,
    double t,
  ) {
    final eased = Curves.easeInOutCubic.transform(t.clamp(0, 1));
    return _WhirlwindTargets(
      intensity: _lerp(a.intensity, b.intensity, eased),
      spread: _lerp(a.spread, b.spread, eased),
      breathIntensity: _lerp(a.breathIntensity, b.breathIntensity, eased),
    );
  }
}

/// The single living object the session screen revolves around: an abstract
/// whirlwind of curved gusts, with voice-driven ripples beneath. State is
/// carried entirely by motion — see [SessionMood]. Replaces the old
/// bonsai-silhouette + ensō-ring composite (`LivingBonsai`), which read as a
/// leftover from the pre-rebrand app once the lock screen adopted the
/// Kodama K/Æ mark.
class Whirlwind extends StatefulWidget {
  const Whirlwind({
    super.key,
    required this.mood,
    this.amplitude = 0,
    this.size = 220,
    this.errorTint = false,
  });

  final SessionMood mood;

  /// 0..1 live voice energy (from LiveKit's active-speaker level). Drives
  /// the ripple strength; 0 shows only the faintest idle ripple.
  final double amplitude;

  final double size;

  /// Tints the whirlwind with the error color instead of the accent color.
  final bool errorTint;

  @override
  State<Whirlwind> createState() => _WhirlwindState();
}

class _WhirlwindState extends State<Whirlwind> with TickerProviderStateMixin {
  late final AnimationController _breath = AnimationController(
    vsync: this,
    duration: KMotion.breath,
  )..repeat(reverse: true);

  late final AnimationController _ripplePhase = AnimationController(
    vsync: this,
    duration: KMotion.ripple,
  )..repeat();

  /// Ambient spin — always running at a constant speed. Mood changes only
  /// ever affect blended target parameters (intensity/spread), never this
  /// controller's speed, so the whirlwind never snaps or jumps position
  /// when the mood changes underneath it.
  late final AnimationController _rotate = AnimationController(
    vsync: this,
    duration: KMotion.whirlCalm,
  )..repeat();

  late final AnimationController _moodTransition = AnimationController(
    vsync: this,
    duration: KMotion.settle,
  )..value = 1;

  late _WhirlwindTargets _previousTargets = _WhirlwindTargets.forMood(widget.mood);
  late _WhirlwindTargets _nextTargets = _WhirlwindTargets.forMood(widget.mood);

  @override
  void didUpdateWidget(covariant Whirlwind oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.mood != widget.mood) {
      _previousTargets = _currentTargets();
      _nextTargets = _WhirlwindTargets.forMood(widget.mood);
      _moodTransition
        ..value = 0
        ..forward();
    }
  }

  _WhirlwindTargets _currentTargets() =>
      _WhirlwindTargets.lerp(_previousTargets, _nextTargets, _moodTransition.value);

  @override
  void dispose() {
    _breath.dispose();
    _ripplePhase.dispose();
    _rotate.dispose();
    _moodTransition.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final baseColor = widget.errorTint ? KodamaColors.error : KodamaColors.accent;

    return SizedBox(
      width: widget.size,
      height: widget.size,
      child: AnimatedBuilder(
        animation: Listenable.merge(
          [_breath, _ripplePhase, _rotate, _moodTransition],
        ),
        builder: (context, _) {
          final targets = _currentTargets();
          final breathValue = _breath.value; // 0..1..0 via reverse
          final rippleAmplitude =
              widget.amplitude > 0.03 ? widget.amplitude : 0.12;
          final breathPulse = targets.breathIntensity * (breathValue * 2 - 1).abs();
          final intensity = targets.intensity * (0.85 + 0.15 * (1 - breathPulse));

          return Stack(
            fit: StackFit.expand,
            children: [
              CustomPaint(
                painter: RipplePainter(
                  color: baseColor.withValues(alpha: targets.intensity * 0.6),
                  phase: _ripplePhase.value,
                  amplitude: rippleAmplitude * targets.intensity,
                ),
              ),
              CustomPaint(
                painter: WhirlwindPainter(
                  color: baseColor,
                  rotation: _rotate.value * 2 * math.pi,
                  intensity: intensity,
                  spread: targets.spread,
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}
