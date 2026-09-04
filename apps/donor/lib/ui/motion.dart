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

  /// How long the idle ensō takes to draw itself on, once per cycle — the
  /// ring tracing on like a single unhurried brush stroke.
  static const idleDraw = Duration(milliseconds: 1800);

  /// How long the fully-drawn idle ensō lingers before fading back out,
  /// ready for the next redraw. Slow and ambient, standing in for the
  /// removed tap-hint ripples.
  static const idleFade = Duration(milliseconds: 3200);

  /// How long the K mark takes to transform into the full "KODAMA"
  /// wordmark once a hold completes, just before unlocking.
  static const wordmark = Duration(milliseconds: 900);

  static const breathCurve = Curves.easeInOutSine;
  static const drawCurve = Curves.easeOutCubic;
  static const settleCurve = Curves.easeInOutCubic;
  static const idleDrawCurve = Curves.easeOutCubic;
  static const idleFadeCurve = Curves.easeIn;
  static const wordmarkCurve = Curves.easeInOutCubic;
}
