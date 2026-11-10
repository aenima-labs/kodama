import 'dart:math' as math;

import 'package:flutter/foundation.dart';

import 'presence_mood.dart';

/// What the stardust is doing, one axis per motion so each mood is a
/// different *verb* rather than the same spin at another speed.
///
/// | mood         | verb      | what moves                                  |
/// |--------------|-----------|---------------------------------------------|
/// | idle         | rest      | loose sphere, slow spin, a breath           |
/// | waking       | gather    | dust drawn in fast while the session opens  |
/// | listening    | draw in   | radial inflow; the listener's voice pulls   |
/// | deciding     | weigh     | a band gathers, rocks but does not turn     |
/// | thinking     | turn over | the band closes into a ring and spins       |
/// | speaking     | carry out | outflow carried by Kodama's voice           |
/// | heard, quiet | nod       | listening plus a one-shot dip ([DustLatch]) |
/// | interrupted  | settle    | sinks and dims                              |
/// | error        | shiver    | jitter in the terra register                |
///
/// Light carries the mood as much as motion does. Listening and deciding
/// run cool (more ice-white sparks), thinking and speaking warm toward rich
/// gold, and brightness rises with engagement. The tree's gold sheen
/// ([sheen], [glint]) sweeps fast while thinking, freezes while deciding and
/// catches each syllable while speaking.
///
/// [PresenceClock] eases each axis toward the mood's target at its own
/// rate ([settle]), so voice onset is quick and a change of formation is
/// slow, and an interrupted transition never snaps.
@immutable
class DustDrive {
  const DustDrive({
    this.spin = 0,
    this.lane = 0,
    this.flow = 0,
    this.ring = 0,
    this.hang = 0,
    this.sink = 0,
    this.bright = 0.5,
    this.size = 1,
    this.density = 0.8,
    this.breath = 0,
    this.speech = 0,
    this.listen = 0,
    this.jitter = 0,
    this.rock = 0,
    this.cool = 0,
    this.warm = 0,
    this.sparkle = 0.4,
    this.sheen = 1,
    this.glint = 0.5,
  });

  /// Radians per second around the vertical axis.
  final double spin;

  /// Signed radial travel along each mote's lane, in lane lengths per
  /// second: negative drifts in toward the canopy, positive carries out.
  final double lane;

  /// 0..1 blend from resting shell positions (0) to radial lanes (1).
  final double flow;

  /// 0..1 blend into the thinking ring.
  final double ring;

  /// 0..1 freeze. Spin, ring and lanes stop; motes bob in place.
  final double hang;

  /// 0..1 how far the field has settled downward.
  final double sink;

  /// Base mote alpha before voice and depth.
  final double bright;

  /// Mote size multiplier.
  final double size;

  /// Fraction of the mote pool drawn. The boundary mote fades in.
  final double density;

  /// 0..1 resting breath, a slow swell of the shell.
  final double breath;

  /// 0..1 how much Kodama's voice carries the dust (speaking only).
  final double speech;

  /// 0..1 how much the listener's voice pulls the dust (listening only).
  final double listen;

  /// 0..1 error shiver.
  final double jitter;

  /// 0..1 balance-like rocking of the ring plane (deciding).
  final double rock;

  /// 0..1 toward ice-white: more ice sparks, gold tinted silver.
  final double cool;

  /// 0..1 gold tint from pale toward rich gold.
  final double warm;

  /// 0..1 depth of each spark's twinkle.
  final double sparkle;

  /// Speed of the tree's gold sheen, in sweeps per [sheenSeconds].
  final double sheen;

  /// 0..1 strength of the sheen's highlight on the tree.
  final double glint;

  /// One full sweep of the sheen at [sheen] 1, as on kodama.house.
  static const sheenSeconds = 9.0;

  /// Target per mood. Axes in [holdsFor] keep their current value, so
  /// deciding freezes whatever formation it interrupts.
  static DustDrive forMood(SessionMood mood) => switch (mood) {
    SessionMood.dormant => const DustDrive(
      spin: 0.04,
      bright: 0.32,
      size: 0.85,
      density: 0.55,
      breath: 0.5,
      sink: 0.12,
      cool: 0.2,
      sparkle: 0.3,
      sheen: 0.5,
      glint: 0.3,
    ),
    SessionMood.waking => const DustDrive(
      spin: 0.3,
      lane: -0.35,
      flow: 1,
      bright: 0.62,
      density: 0.9,
      warm: 0.3,
      sheen: 2,
      glint: 0.6,
    ),
    SessionMood.idle || SessionMood.heardButSilent => const DustDrive(
      spin: 0.12,
      bright: 0.55,
      breath: 1,
      warm: 0.15,
    ),
    SessionMood.listening => const DustDrive(
      spin: 0.05,
      lane: -0.2,
      flow: 1,
      bright: 0.68,
      density: 0.85,
      listen: 1,
      cool: 0.8,
      sparkle: 0.35,
      sheen: 0.6,
      glint: 0.45,
    ),
    SessionMood.deciding => const DustDrive(
      hang: 1,
      ring: 0.85,
      rock: 1,
      bright: 0.42,
      size: 0.95,
      density: 0.85,
      cool: 0.5,
      sparkle: 0.12,
      sheen: 0,
      glint: 0.35,
    ),
    SessionMood.thinking => const DustDrive(
      spin: 1.25,
      ring: 1,
      bright: 0.9,
      size: 0.9,
      density: 0.95,
      warm: 1,
      sparkle: 0.65,
      sheen: 3.5,
      glint: 0.8,
    ),
    SessionMood.speaking => const DustDrive(
      spin: 0.16,
      lane: 0.1,
      flow: 1,
      bright: 0.6,
      size: 1.05,
      density: 1,
      speech: 1,
      warm: 0.6,
      sparkle: 0.3,
      sheen: 1.2,
      glint: 0.5,
    ),
    SessionMood.interrupted => const DustDrive(
      hang: 1,
      sink: 1,
      bright: 0.25,
      size: 0.9,
      cool: 0.4,
      sparkle: 0.1,
      sheen: 0,
      glint: 0.2,
    ),
    SessionMood.error => const DustDrive(bright: 0.8, jitter: 1, glint: 0.3),
  };

  /// Axes a mood leaves where they are.
  static Set<DustAxis> holdsFor(SessionMood mood) => switch (mood) {
    SessionMood.interrupted => const {DustAxis.flow, DustAxis.ring},
    SessionMood.deciding || SessionMood.thinking => const {DustAxis.flow},
    _ => const {},
  };

  /// Seconds to cover ~63% of the way to a new target, per axis.
  static double settle(DustAxis axis) => switch (axis) {
    DustAxis.spin => 0.5,
    DustAxis.lane => 0.45,
    DustAxis.flow => 0.6,
    DustAxis.ring => 0.9,
    DustAxis.hang => 0.25,
    DustAxis.sink => 0.9,
    DustAxis.bright => 0.35,
    DustAxis.size => 0.6,
    DustAxis.density => 0.8,
    DustAxis.breath => 0.8,
    DustAxis.speech => 0.15,
    DustAxis.listen => 0.3,
    DustAxis.jitter => 0.2,
    DustAxis.rock => 0.6,
    DustAxis.cool => 0.5,
    DustAxis.warm => 0.6,
    DustAxis.sparkle => 0.5,
    DustAxis.sheen => 0.4,
    DustAxis.glint => 0.4,
  };

  double operator [](DustAxis axis) => switch (axis) {
    DustAxis.spin => spin,
    DustAxis.lane => lane,
    DustAxis.flow => flow,
    DustAxis.ring => ring,
    DustAxis.hang => hang,
    DustAxis.sink => sink,
    DustAxis.bright => bright,
    DustAxis.size => size,
    DustAxis.density => density,
    DustAxis.breath => breath,
    DustAxis.speech => speech,
    DustAxis.listen => listen,
    DustAxis.jitter => jitter,
    DustAxis.rock => rock,
    DustAxis.cool => cool,
    DustAxis.warm => warm,
    DustAxis.sparkle => sparkle,
    DustAxis.sheen => sheen,
    DustAxis.glint => glint,
  };

  /// One [dt] step from this drive toward [target], leaving [holds] alone.
  DustDrive approach(
    DustDrive target,
    double dt, {
    Set<DustAxis> holds = const {},
  }) {
    double step(DustAxis axis) {
      final from = this[axis];
      if (holds.contains(axis)) return from;
      final k = 1 - math.exp(-dt / settle(axis));
      return from + (target[axis] - from) * k;
    }

    return DustDrive(
      spin: step(DustAxis.spin),
      lane: step(DustAxis.lane),
      flow: step(DustAxis.flow),
      ring: step(DustAxis.ring),
      hang: step(DustAxis.hang),
      sink: step(DustAxis.sink),
      bright: step(DustAxis.bright),
      size: step(DustAxis.size),
      density: step(DustAxis.density),
      breath: step(DustAxis.breath),
      speech: step(DustAxis.speech),
      listen: step(DustAxis.listen),
      jitter: step(DustAxis.jitter),
      rock: step(DustAxis.rock),
      cool: step(DustAxis.cool),
      warm: step(DustAxis.warm),
      sparkle: step(DustAxis.sparkle),
      sheen: step(DustAxis.sheen),
      glint: step(DustAxis.glint),
    );
  }
}

enum DustAxis {
  spin,
  lane,
  flow,
  ring,
  hang,
  sink,
  bright,
  size,
  density,
  breath,
  speech,
  listen,
  jitter,
  rock,
  cool,
  warm,
  sparkle,
  sheen,
  glint,
}

/// Decides which mood the dust shows, so states shorter than their own
/// gesture still land.
///
/// The backend's `deciding` often lasts a few hundred milliseconds, and
/// `heard_but_silent` is followed by `listening` almost at once. The latch
/// holds deciding and waking for a minimum dwell, and turns heard-but-silent
/// into a one-shot [nod] over listening that plays in full whatever follows.
/// Speaking and error cut any hold, so nothing delays the voice.
class DustLatch {
  DustLatch(SessionMood initial) : _shown = _resting(initial);

  static const nodSeconds = 1.6;

  static double minDwell(SessionMood mood) => switch (mood) {
    SessionMood.deciding => 0.9,
    SessionMood.waking => 1.2,
    _ => 0,
  };

  SessionMood _shown;
  SessionMood? _lastWire;
  double _since = 0;
  double _nodAt = double.negativeInfinity;

  SessionMood get shown => _shown;

  /// 0..1..0 over [nodSeconds] after a heard-but-silent, else 0.
  double nodAt(double time) {
    final t = (time - _nodAt) / nodSeconds;
    if (t < 0 || t > 1) return 0;
    return math.sin(math.pi * t);
  }

  /// Advances to [time] (seconds) with the session's current [wire] mood.
  SessionMood step(SessionMood wire, double time) {
    if (wire != _lastWire && wire == SessionMood.heardButSilent) {
      _nodAt = time;
    }
    _lastWire = wire;
    final target = _resting(wire);
    if (target != _shown) {
      final held = time - _since;
      final cuts =
          target == SessionMood.speaking || target == SessionMood.error;
      if (cuts || held >= minDwell(_shown)) {
        _shown = target;
        _since = time;
      }
    }
    return _shown;
  }

  static SessionMood _resting(SessionMood mood) =>
      mood == SessionMood.heardButSilent ? SessionMood.listening : mood;
}
