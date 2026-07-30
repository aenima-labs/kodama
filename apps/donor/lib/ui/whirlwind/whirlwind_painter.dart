import 'dart:math' as math;

import 'package:flutter/material.dart';

/// Paints an abstract whirlwind — several curved "gust" strokes swirling
/// around the center — as the session screen's single carrier of state.
/// Replaces the old bonsai-silhouette + ensō-ring composite: no letterform,
/// no tree, just moving wind.
///
/// Every mood expresses itself through the same handful of parameters:
///  - [rotation] (radians) drives the whole formation's spin. Faster
///    rotation reads as more agitated ("thinking"), near-stationary reads
///    as calm or dormant.
///  - [intensity] (0..1) is overall opacity/presence — a quiet moment fades
///    the gusts toward invisible rather than removing them outright.
///  - [spread] (0..1) is how wide and chaotic each gust's curl is; low
///    spread reads as a tight, orderly swirl (speaking, steady), high
///    spread reads as turbulent (error).
class WhirlwindPainter extends CustomPainter {
  WhirlwindPainter({
    required this.color,
    required this.rotation,
    required this.intensity,
    required this.spread,
    this.strokeCount = 5,
  });

  final Color color;
  final double rotation;
  final double intensity;
  final double spread;
  final int strokeCount;

  @override
  void paint(Canvas canvas, Size size) {
    if (intensity <= 0.01) return;
    final center = size.center(Offset.zero);
    final radius = size.shortestSide / 2;

    for (var i = 0; i < strokeCount; i++) {
      final baseAngle = rotation + i * (2 * math.pi / strokeCount);
      final wobble = spread * 0.35 * math.sin(rotation * 2.3 + i * 1.7);
      final angle = baseAngle + wobble;

      final innerR = radius * (0.22 + 0.05 * math.sin(rotation * 1.5 + i));
      final outerR = radius * (0.78 + spread * 0.15);
      final curl = (0.5 + spread * 0.6) * (i.isEven ? 1 : -1);

      final start = Offset(innerR, 0);
      final end = Offset(outerR, 0);
      final ctrl1 = Offset(
        innerR + (outerR - innerR) * 0.35,
        curl * radius * 0.22,
      );
      final ctrl2 = Offset(
        innerR + (outerR - innerR) * 0.75,
        curl * radius * 0.42,
      );

      final path = Path()
        ..moveTo(start.dx, start.dy)
        ..cubicTo(ctrl1.dx, ctrl1.dy, ctrl2.dx, ctrl2.dy, end.dx, end.dy);

      final fade = 0.55 + 0.45 * (1 - i / strokeCount);
      final paint = Paint()
        ..color = color.withValues(alpha: color.a * intensity * fade)
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.4 + 1.6 * (1 - i / strokeCount)
        ..strokeCap = StrokeCap.round;

      canvas.save();
      canvas.translate(center.dx, center.dy);
      canvas.rotate(angle);
      canvas.drawPath(path, paint);
      canvas.restore();
    }
  }

  @override
  bool shouldRepaint(covariant WhirlwindPainter oldDelegate) =>
      oldDelegate.color != color ||
      oldDelegate.rotation != rotation ||
      oldDelegate.intensity != intensity ||
      oldDelegate.spread != spread ||
      oldDelegate.strokeCount != strokeCount;
}
