import 'dart:math' as math;

import 'package:flutter/material.dart';

/// Paints the ensō — the open brush-circle from the Kodama logo
/// explorations — as the single carrier of session state.
///
/// The ring is a circle with one deliberate gap, like a real ensō brush
/// stroke that never quite closes. Every mood expresses itself through this
/// one shape:
///  - [sweep] draws the ring on/off (waking / locking).
///  - [gapRotation] spins the gap around the ring (thinking/deciding —
///    "searching").
///  - [gapWidth] is how wide the gap is; widening it toward a full break is
///    the error state.
///  - [radiusPulse] is the breathing/ripple-driven radius wobble.
class EnsoPainter extends CustomPainter {
  EnsoPainter({
    required this.color,
    required this.sweep,
    required this.gapWidth,
    required this.gapRotation,
    required this.strokeWidth,
    this.radiusPulse = 0,
  });

  final Color color;

  /// 0..1 — fraction of the drawable ring (full circle minus the gap) that
  /// is currently inked in.
  final double sweep;

  /// Radians — how wide the gap in the ring is. 0 means a fully closed,
  /// steady ring (speaking); larger values read as an opening/break (error).
  final double gapWidth;

  /// Radians — rotates where the gap sits around the ring.
  final double gapRotation;

  final double strokeWidth;

  /// -1..1 — subtle radius modulation from breathing or voice amplitude.
  final double radiusPulse;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final radius = (math.min(size.width, size.height) / 2 - strokeWidth) *
        (1 + radiusPulse * 0.02);
    if (radius <= 0) return;

    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = strokeWidth
      ..strokeCap = StrokeCap.round;

    final clampedSweep = sweep.clamp(0.0, 1.0);
    final fullSweep = (2 * math.pi - gapWidth).clamp(0.0, 2 * math.pi);
    final drawnSweep = fullSweep * clampedSweep;
    if (drawnSweep <= 0) return;

    // A 2π drawArc with round caps leaves a hairline seam at the join.
    // Once the remaining opening is smaller than the caps themselves,
    // draw a true closed circle instead.
    final remaining = 2 * math.pi - drawnSweep;
    final capRadians = strokeWidth / radius;
    if (gapWidth <= 1e-4 && remaining <= capRadians) {
      canvas.drawCircle(center, radius, paint);
      return;
    }

    // Gap is centered at the top of the circle by default, then rotated.
    final startAngle = -math.pi / 2 + gapWidth / 2 + gapRotation;

    canvas.drawArc(
      Rect.fromCircle(center: center, radius: radius),
      startAngle,
      drawnSweep,
      false,
      paint,
    );
  }

  @override
  bool shouldRepaint(covariant EnsoPainter oldDelegate) =>
      oldDelegate.color != color ||
      oldDelegate.sweep != sweep ||
      oldDelegate.gapWidth != gapWidth ||
      oldDelegate.gapRotation != gapRotation ||
      oldDelegate.strokeWidth != strokeWidth ||
      oldDelegate.radiusPulse != radiusPulse;
}
