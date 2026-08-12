import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../presence_clock.dart';

/// The swirling gusts the session screen used to show, kept only so the new
/// styles can be compared against it side by side in the gallery. Delete it
/// and this file once a winner is picked.
///
/// It now reads the shared drive like every other style, so it benefits from
/// the wider mood grammar — but it still cannot express much, which is the
/// point of keeping it visible for the comparison.
class WhirlwindPainter extends CustomPainter {
  WhirlwindPainter(this.frame);

  final PresenceFrame frame;

  static const _strokeCount = 5;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    final center = size.center(Offset.zero);
    final radius = focalRadius(size);
    final rotation = frame.time * 0.7 + frame.churnPhase * 0.25;
    final spread = (0.1 + drive.turbulence * 0.9).clamp(0.0, 1.0);
    final color = drive.ink(0.35 + 0.5 * drive.warmth);

    for (var i = 0; i < _strokeCount; i++) {
      final baseAngle = rotation + i * (2 * math.pi / _strokeCount);
      final wobble = spread * 0.35 * math.sin(rotation * 2.3 + i * 1.7);
      final angle = baseAngle + wobble;

      final innerR = radius * (0.22 + 0.05 * math.sin(rotation * 1.5 + i));
      final outerR = radius * (0.78 + spread * 0.15);
      final curl = (0.5 + spread * 0.6) * (i.isEven ? 1 : -1);

      final path = Path()
        ..moveTo(innerR, 0)
        ..cubicTo(
          innerR + (outerR - innerR) * 0.35,
          curl * radius * 0.22,
          innerR + (outerR - innerR) * 0.75,
          curl * radius * 0.42,
          outerR,
          0,
        );

      final fade = 0.55 + 0.45 * (1 - i / _strokeCount);
      canvas.save();
      canvas.translate(center.dx, center.dy);
      canvas.rotate(angle);
      canvas.drawPath(
        path,
        Paint()
          ..color = color.withValues(
            alpha: (drive.presence * fade * (0.7 + 0.3 * drive.voice))
                .clamp(0.0, 1.0),
          )
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2.4 + 1.6 * (1 - i / _strokeCount)
          ..strokeCap = StrokeCap.round,
      );
      canvas.restore();
    }
  }

  @override
  bool shouldRepaint(covariant WhirlwindPainter oldDelegate) => true;
}
