import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import 'presence_mood.dart';

/// The single signal every presence style reads.
///
/// The first presence visual collapsed all nine moods into three numbers
/// (intensity / spread / breath), which is why speaking and listening looked
/// identical — they differed only by `spread: 0.1` versus `0.2`. The drive
/// splits the mood into independent axes instead, so a style can express
/// "moving fast" separately from "changing fast" separately from "moving in
/// which direction". The ink ensō also reads [gap] and [gapSpin] so each
/// mood is a different *gesture* of the ring, not a dimmer copy of the same
/// picture.
///
/// [PresenceClock] cross-fades between the outgoing and incoming mood's
/// values over [KMotion.settle] on every mood change, so nothing ever snaps.
@immutable
class PresenceDrive {
  const PresenceDrive({
    required this.presence,
    required this.energy,
    required this.flow,
    required this.turbulence,
    required this.mutation,
    required this.warmth,
    this.gap = 0.03,
    this.gapSpin = 0,
    this.voice = 0,
    this.errorTint = false,
  });

  /// 0..1 — overall opacity/weight of the whole formation. A quiet moment
  /// fades toward invisible rather than removing anything outright.
  final double presence;

  /// 0..1 — how fast things travel.
  final double energy;

  /// -1..1 — travel direction: -1 falling, 0 held in place, +1 rising.
  final double flow;

  /// 0..1 — jitter, wobble and chaos layered on top of the motion.
  final double turbulence;

  /// 0..1 — how fast content changes *without* moving: glyphs re-rolling,
  /// ink edges churning. High mutation with low energy reads as thought.
  final double mutation;

  /// 0..1 — position along the ink ramp: 0 moss, 0.5 ochre, 1 parchment.
  final double warmth;

  /// 0..1 — how open the ensō is, as a fraction of the circle. Closed
  /// (near 0) for idle/speaking; a breath of gap for dormant; a wide
  /// mouth toward the top for listening.
  final double gap;

  /// 0..1 — rotation rate of the gap, in turns per [KMotion.thinkRotation].
  /// Thinking is 1; deciding is a decelerating remnant; everything else is 0.
  final double gapSpin;

  /// 0..1 — smoothed live voice energy. Set per frame by [PresenceClock]
  /// rather than by the mood, so it survives the mood cross-fade.
  final double voice;

  /// Swaps the ink ramp to the terra register for [SessionMood.error].
  final bool errorTint;

  static PresenceDrive forMood(SessionMood mood) {
    switch (mood) {
      case SessionMood.dormant:
        return const PresenceDrive(
          presence: 0.18,
          energy: 0.05,
          flow: -0.15,
          turbulence: 0.05,
          mutation: 0.04,
          warmth: 0.0,
          gap: 0.05,
        );
      case SessionMood.waking:
        return const PresenceDrive(
          presence: 0.55,
          energy: 0.5,
          flow: -0.55,
          turbulence: 0.22,
          mutation: 0.35,
          warmth: 0.35,
          gap: 0.03,
        );
      case SessionMood.idle:
        return const PresenceDrive(
          presence: 0.5,
          energy: 0.22,
          flow: -0.35,
          turbulence: 0.08,
          mutation: 0.12,
          warmth: 0.25,
          gap: 0.02,
        );
      // Listening reverses the flow: everything drifts gently upward, as if
      // the room's air were being drawn in. The ensō opens toward the top.
      case SessionMood.listening:
        return const PresenceDrive(
          presence: 0.8,
          energy: 0.38,
          flow: 0.7,
          turbulence: 0.1,
          mutation: 0.2,
          warmth: 0.5,
          gap: 0.18,
        );
      // Thinking freezes travel and cranks mutation: the gap rotates.
      case SessionMood.thinking:
        return const PresenceDrive(
          presence: 0.9,
          energy: 0.12,
          flow: 0.0,
          turbulence: 0.45,
          mutation: 1.0,
          warmth: 0.7,
          gap: 0.08,
          gapSpin: 1.0,
        );
      case SessionMood.deciding:
        return const PresenceDrive(
          presence: 0.72,
          energy: 0.06,
          flow: 0.0,
          turbulence: 0.18,
          mutation: 0.45,
          warmth: 0.6,
          gap: 0.06,
          gapSpin: 0.22,
        );
      case SessionMood.heardButSilent:
        return const PresenceDrive(
          presence: 0.32,
          energy: 0.18,
          flow: -0.25,
          turbulence: 0.05,
          mutation: 0.08,
          warmth: 0.2,
          gap: 0.035,
        );
      case SessionMood.speaking:
        return const PresenceDrive(
          presence: 1.0,
          energy: 1.0,
          flow: -1.0,
          turbulence: 0.18,
          mutation: 0.55,
          warmth: 1.0,
          gap: 0.015,
        );
      // Interrupted is a held breath: almost as still as dormant, but a
      // little more present so the formation is still there under the scrim.
      case SessionMood.interrupted:
        return const PresenceDrive(
          presence: 0.22,
          energy: 0.04,
          flow: 0.0,
          turbulence: 0.02,
          mutation: 0.03,
          warmth: 0.05,
          gap: 0.04,
        );
      case SessionMood.error:
        return const PresenceDrive(
          presence: 0.95,
          energy: 0.7,
          flow: -0.6,
          turbulence: 1.0,
          mutation: 0.8,
          warmth: 0.5,
          gap: 0.22,
          gapSpin: 0.35,
        );
    }
  }

  static double _lerp(double a, double b, double t) => a + (b - a) * t;

  static PresenceDrive lerp(PresenceDrive a, PresenceDrive b, double t) {
    final eased = Curves.easeInOutCubic.transform(t.clamp(0, 1));
    return PresenceDrive(
      presence: _lerp(a.presence, b.presence, eased),
      energy: _lerp(a.energy, b.energy, eased),
      flow: _lerp(a.flow, b.flow, eased),
      turbulence: _lerp(a.turbulence, b.turbulence, eased),
      mutation: _lerp(a.mutation, b.mutation, eased),
      warmth: _lerp(a.warmth, b.warmth, eased),
      gap: _lerp(a.gap, b.gap, eased),
      gapSpin: _lerp(a.gapSpin, b.gapSpin, eased),
      voice: _lerp(a.voice, b.voice, eased),
      errorTint: b.errorTint,
    );
  }

  PresenceDrive withVoice(double value, {required bool errorTint}) =>
      PresenceDrive(
        presence: presence,
        energy: energy,
        flow: flow,
        turbulence: turbulence,
        mutation: mutation,
        warmth: warmth,
        gap: gap,
        gapSpin: gapSpin,
        voice: value,
        errorTint: errorTint,
      );

  /// The ink ramp, sampled at [t] (0..1): moss at the cold end, ochre in the
  /// middle, parchment at the hot end — the wood/stone/leaf register the
  /// Kodama design system asks for. Error swaps the whole ramp to terra.
  Color ink(double t) {
    final clamped = t.clamp(0.0, 1.0);
    final cold = errorTint ? KodamaColors.error : KodamaColors.brand;
    final mid = errorTint
        ? Color.lerp(KodamaColors.error, KodamaColors.accent, 0.55)!
        : KodamaColors.accent;
    final hot = errorTint
        ? Color.lerp(KodamaColors.error, KodamaColors.mark, 0.7)!
        : KodamaColors.mark;
    return clamped < 0.5
        ? Color.lerp(cold, mid, clamped * 2)!
        : Color.lerp(mid, hot, (clamped - 0.5) * 2)!;
  }

  /// The ink ramp sampled at the mood's own [warmth], shifted by [offset].
  /// Styles use this for their "body" tone so the whole formation warms up
  /// together as the session gets more active.
  Color inkAtWarmth([double offset = 0]) => ink(warmth + offset);
}
