import 'dart:math' as math;

import 'package:flutter/animation.dart';

/// Timing and curve tokens for the living-bonsai motion system.
///
/// Every animation in `lib/ui/bonsai/` is built from these — centralising
/// them keeps the motion language consistent and lets the whole feel of the
/// app be re-tuned from one place instead of scattered magic numbers.
abstract final class KMotion {
  /// One full idle breath cycle (inhale + exhale). Slow and organic —
  /// this is the resting pulse of the tree.
  static const breath = Duration(milliseconds: 4200);

  /// How long the ensō ring takes to fully draw itself on (waking) or
  /// undraw (locking / ending a session).
  static const draw = Duration(milliseconds: 1600);

  /// Short settle/snap transition used whenever the bonsai's mood changes
  /// (canopy folding, ring easing to a new shape).
  static const settle = Duration(milliseconds: 600);

  /// One full rotation of the ensō's gap while the mood is "searching"
  /// (thinking/deciding).
  static const thinkRotation = Duration(milliseconds: 3200);

  /// How long the idle ring's brush-tip orbits before planting — one
  /// unhurried turn of a point, then the stroke begins from there.
  static const idleSeek = Duration(milliseconds: 1300);

  /// How long the idle ensō takes to draw itself on, once per cycle — the
  /// ring tracing on like a single unhurried brush stroke.
  static const idleDraw = Duration(milliseconds: 1800);

  /// How long the finished idle ensō rests fully inked before the fade.
  static const idleLinger = Duration(milliseconds: 1200);

  /// How long the fully-drawn idle ensō dries back into the paper, ready
  /// for the next seek: lift and edges first, the belly last. Long enough
  /// to watch it sink in rather than blink out.
  static const idleFade = Duration(milliseconds: 1600);

  /// How long "KODAMA" holds under the tree once a hold completes,
  /// between fade-in and fade-out, just before unlocking.
  static const wordmark = Duration(milliseconds: 900);

  /// Fade onto / off the paper for the lock-screen "KODAMA" beat.
  static const wordmarkFade = Duration(milliseconds: 400);

  static const breathCurve = Curves.easeInOutSine;
  static const drawCurve = Curves.easeOutCubic;
  static const settleCurve = Curves.easeInOutCubic;

  /// Plant, press, then whip most of the ring through in the flick.
  /// Prefer [SwordDrawCurve.forSeed] so the flick does not land at the
  /// same beat every lap.
  static const idleDrawCurve = SwordDrawCurve();
  static const idleFadeCurve = Curves.easeOut;
  static const wordmarkCurve = Curves.easeInOutCubic;
}

/// A brush gesture in three beats: a quick plant, a long pressed belly,
/// then most of the ring in the flick. [bump] is when that flick happens
/// (fraction of draw time).
class SwordDrawCurve extends Curve {
  const SwordDrawCurve({this.bump = 0.72});

  /// 0–1 along draw time. Typical range ~0.64–0.82.
  final double bump;

  factory SwordDrawCurve.forSeed(int seed) {
    final n = math.sin(seed * 19.17 + 8.3) * 43758.5453;
    final u = n - n.floorToDouble();
    return SwordDrawCurve(bump: 0.64 + 0.16 * u);
  }

  @override
  double transformInternal(double t) {
    final tt = t.clamp(0.0, 1.0);
    final b = bump.clamp(0.58, 0.86);

    // Plant lands early so the stroke is never a waiting stub.
    const plantT = 0.12;
    const plantSweep = 0.14;
    // The belly barely travels. The flick carries the rest of the ring.
    const bellySweep = 0.12;
    const atBump = plantSweep + bellySweep;

    if (tt <= plantT) {
      final u = tt / plantT;
      final eased = 1.0 - (1.0 - u) * (1.0 - u);
      return plantSweep * eased;
    }
    if (tt <= b) {
      final u = ((tt - plantT) / (b - plantT)).clamp(0.0, 1.0);
      return plantSweep + bellySweep * u * u * u;
    }
    final u = ((tt - b) / (1.0 - b)).clamp(0.0, 1.0);
    final snap = 1.0 - (1.0 - u) * (1.0 - u) * (1.0 - u) * (1.0 - u);
    return atBump + (1.0 - atBump) * snap;
  }
}
