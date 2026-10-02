import 'dart:math' as math;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../enso_brush_painter.dart';
import '../../ink/ink_brush.dart';
import '../../motion.dart';
import '../../paper_theme.dart';
import '../presence_clock.dart';

/// The signature presence: a living ensō that shares its brush with the
/// lock screen. Each mood is a different *gesture* of the ring — a dried
/// ghost, a drawing-on, a breath, an opening mouth, a rotating gap — not
/// a dimmer copy of the same picture.
class InkEnsoPainter extends CustomPainter {
  InkEnsoPainter(this.frame, {this.paper});

  final PresenceFrame frame;

  /// When set, the ring is cut out of the paper and dries into it; see
  /// [EnsoBrushPainter.paper].
  final PaperInk? paper;

  static const _radiusFactor = 0.40;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    final center = size.center(Offset.zero);
    final radius = math.min(size.width, size.height) * _radiusFactor;
    final maxW = math.min(size.width, size.height) * 0.055;
    final startAngle = -math.pi / 2 + frame.spinPhase;
    final breath = math.sin(frame.pulsePhase * math.pi * 2) * 0.05;
    final widthScale =
        (0.72 + 0.28 * drive.presence) * (1 + breath + drive.voice * 0.55);
    final dry = ((1 - drive.energy) * 0.22 + (1 - drive.presence) * 0.55).clamp(
      0.0,
      1.0,
    );
    // Warmth is capped short of parchment: the brush gets warmer and
    // heavier as the session heats up, but never turns white. On paper
    // the ring is the lock screen's gold leaf, only tinged by the ramp.
    final ramp = drive.ink(0.55 * drive.warmth);
    final color =
        (paper != null && !drive.errorTint
                ? Color.lerp(ramp, KodamaColors.gold, 0.8)!
                : ramp)
            .withValues(alpha: (0.5 + 0.5 * drive.presence).clamp(0.0, 1.0));
    final seed = 7;

    if (drive.errorTint) {
      _paintFracture(canvas, size, color, widthScale, dry);
      return;
    }

    final waking =
        drive.energy > 0.35 &&
        drive.energy < 0.7 &&
        drive.flow < -0.4 &&
        drive.gap < 0.08;
    final sweep = waking ? _wakingSweep() : 1.0;
    final flickT = drive.voice > 0.32 ? 0.64 : null;

    EnsoBrushPainter(
      color: color,
      sweep: sweep,
      startAngle: startAngle,
      strokeWidth: 3,
      seed: seed,
      radiusFactor: _radiusFactor,
      dry: dry,
      flickT: flickT,
      openGap: drive.gap,
      widthScale: widthScale,
      // Matte ink when cool, leaf as the session warms.
      mottle: 0.3 + 0.6 * drive.warmth,
      paper: paper,
    ).paint(canvas, size);

    if (drive.flow > 0.4) {
      _paintWhiskers(canvas, center, radius, maxW, startAngle);
    }
    if (drive.presence < 0.4 &&
        drive.presence > 0.25 &&
        drive.mutation < 0.2 &&
        drive.flow < 0) {
      _paintTick(canvas, center, radius, maxW, startAngle, color);
    }
  }

  double _wakingSweep() {
    final cycle = frame.pulsePhase % 1.0;
    if (cycle < 0.18) return 0;
    final drawT = ((cycle - 0.18) / 0.62).clamp(0.0, 1.0);
    return SwordDrawCurve(bump: 0.66).transform(drawT);
  }

  void _paintFracture(
    Canvas canvas,
    Size size,
    Color color,
    double widthScale,
    double dry,
  ) {
    for (var i = 0; i < 4; i++) {
      final h = presenceHash(i, 9);
      EnsoBrushPainter(
        color: color.withValues(alpha: color.a * (0.55 + 0.4 * h)),
        sweep: 0.14 + 0.18 * h,
        startAngle: i * math.pi / 2 + (h - 0.5) * 0.55 + frame.spinPhase * 0.35,
        strokeWidth: 3,
        seed: 20 + i,
        radiusFactor:
            _radiusFactor * (1 + (h - 0.5) * 0.1 * frame.drive.turbulence),
        dry: 0.5 + 0.3 * dry,
        openGap: 0.55,
        widthScale: widthScale * (0.8 + 0.4 * h),
        textured: false,
      ).paint(canvas, size);
    }
  }

  void _paintWhiskers(
    Canvas canvas,
    Offset center,
    double radius,
    double maxW,
    double gapAngle,
  ) {
    final drive = frame.drive;
    final count = (3 + 5 * drive.presence).round().clamp(3, 8);
    for (var i = 0; i < count; i++) {
      final h0 = presenceHash(i, 4);
      final h1 = presenceHash(i, 5);
      final travel = (frame.pulsePhase * (0.4 + 0.25 * h0) + h1) % 1.0;
      final angle = gapAngle + (h0 - 0.5) * drive.gap * math.pi * 2.4;
      final dir = Offset(math.cos(angle), math.sin(angle));
      final tangent = Offset(-dir.dy, dir.dx);
      final rOuter = radius * (1.55 - 0.38 * travel);
      final rInner = radius * (1.06 + 0.04 * h1);
      final origin = center + dir * rOuter;
      final span = rOuter - rInner;
      final fade = (1 - travel) * drive.presence * 0.5;
      if (fade < 0.04) continue;
      InkBrush.stroke(
        canvas: canvas,
        color: drive.ink(0.25 + 0.35 * drive.warmth).withValues(alpha: fade),
        seed: i * 13 + 3,
        until: 1,
        dry: 0.72,
        maxWidth: maxW * 0.32,
        sampleCount: 28,
        bristleCount: 5,
        positionAt: (t, lateral) =>
            origin - dir * (span * t) + tangent * lateral,
        widthAt: (t) => maxW * 0.26 * (1 - t * 0.75),
      );
    }
  }

  void _paintTick(
    Canvas canvas,
    Offset center,
    double radius,
    double maxW,
    double gapAngle,
    Color color,
  ) {
    final dir = Offset(math.cos(gapAngle), math.sin(gapAngle));
    final tangent = Offset(-dir.dy, dir.dx);
    final origin = center + dir * radius * 1.14;
    InkBrush.stroke(
      canvas: canvas,
      color: color.withValues(alpha: color.a * 0.7),
      seed: 41,
      until: 1,
      dry: 0.55,
      maxWidth: maxW * 0.45,
      sampleCount: 20,
      bristleCount: 6,
      positionAt: (t, lateral) =>
          origin + dir * (maxW * 2.4 * t) + tangent * lateral,
      widthAt: (t) => maxW * 0.4 * (1 - t * 0.65),
    );
  }

  @override
  bool shouldRepaint(covariant InkEnsoPainter oldDelegate) => true;
}
