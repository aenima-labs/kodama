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

  /// One ripple's expand-and-fade cycle — the "echo" the tree sends out
  /// (see the kodama etymology: 木霊, the echo a spirit sends through the
  /// forest).
  static const ripple = Duration(milliseconds: 2400);

  /// Short settle/snap transition used whenever the bonsai's mood changes
  /// (canopy folding, ring easing to a new shape).
  static const settle = Duration(milliseconds: 600);

  /// One full rotation of the ensō's gap while the mood is "searching"
  /// (thinking/deciding).
  static const thinkRotation = Duration(milliseconds: 3200);

  /// One full idle revolution of the ensō's gap around the lock screen's K
  /// mark — slow and ambient, standing in for the removed tap-hint ripples.
  static const orbit = Duration(milliseconds: 12000);

  /// How long the K mark takes to transform into the full "KODAMA"
  /// wordmark once a hold completes, just before unlocking.
  static const wordmark = Duration(milliseconds: 900);

  /// One full revolution of the whirlwind's calm ambient spin — used for
  /// the low-energy session moods (waking, listening, heard-but-silent,
  /// speaking). Slower than [thinkRotation], which drives the agitated
  /// thinking/deciding spin.
  static const whirlCalm = Duration(milliseconds: 9000);

  static const breathCurve = Curves.easeInOutSine;
  static const drawCurve = Curves.easeOutCubic;
  static const rippleCurve = Curves.easeOut;
  static const settleCurve = Curves.easeInOutCubic;
  static const orbitCurve = Curves.linear;
  static const wordmarkCurve = Curves.easeInOutCubic;
}
