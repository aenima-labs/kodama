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

  /// How long the fully-drawn idle ensō fades back out, ready for the
  /// next seek.
  static const idleFade = Duration(milliseconds: 250);

  /// How long the K mark takes to transform into the full "KODAMA"
  /// wordmark once a hold completes, just before unlocking.
  static const wordmark = Duration(milliseconds: 900);

  static const breathCurve = Curves.easeInOutSine;
  static const drawCurve = Curves.easeOutCubic;
  static const settleCurve = Curves.easeInOutCubic;

  /// Fast onto the paper, dwell through the belly, flick into the lift —
  /// a sword draw, not a linear clock. Prefer [SwordDrawCurve.forSeed] so
  /// the flick does not land at the same beat every lap.
  static const idleDrawCurve = SwordDrawCurve();
  static const idleFadeCurve = Curves.easeOut;
  static const wordmarkCurve = Curves.easeInOutCubic;
}

/// Slow through the belly, then a flick. [bump] is when that flick
/// happens (fraction of draw time). After it, the lift is quick.
class SwordDrawCurve extends Curve {
  const SwordDrawCurve({this.bump = 0.68});

  /// 0–1 along draw time. Typical range ~0.60–0.78.
  final double bump;

  factory SwordDrawCurve.forSeed(int seed) {
    final n = math.sin(seed * 19.17 + 8.3) * 43758.5453;
    final u = n - n.floorToDouble();
    return SwordDrawCurve(bump: 0.60 + 0.18 * u);
  }

  @override
  double transformInternal(double t) {
    final tt = t.clamp(0.0, 1.0);
    final b = bump.clamp(0.55, 0.82);
    // Most of the ink waits for the flick — a bigger jump after the bump.
    const yBump = 0.38;
    if (tt <= b) {
      final u = tt / b;
      // Crawl the belly, then accelerate hard into the hit.
      return yBump * (0.10 * u + 0.90 * u * u * u);
    }
    final u = ((tt - b) / (1.0 - b)).clamp(0.0, 1.0);
    // Snap through the remaining arc.
    final snap = 1.0 - (1.0 - u) * (1.0 - u) * (1.0 - u);
    return yBump + (1.0 - yBump) * snap;
  }
}
