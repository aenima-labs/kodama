import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../presence_clock.dart';

/// A row of hairline vertical strokes cut into the screen like an
/// inscription — an equaliser in the classical register, with the sharp
/// corners the design system asks for.
///
/// This is the most literal of the five: speaking is unmistakable because
/// the bars track the voice directly. Thinking sends a single travelling
/// wave scanning across the row instead, and listening grows the bars
/// upward off the baseline rather than around it.
class EchoBarsPainter extends CustomPainter {
  EchoBarsPainter(this.frame);

  final PresenceFrame frame;

  static const _barCount = 25;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    final center = size.center(Offset.zero);
    final focal = focalRadius(size);
    final span = math.min(focal * 2.4, size.width * 0.82);
    final maxHeight = focal * 1.5;
    final step = span / (_barCount - 1);
    final barWidth = math.max(1.5, step * 0.22);

    // Where the thinking scan currently sits, sweeping -1..1 and back.
    final scanPosition = math.sin(frame.churnPhase * 0.55);

    for (var b = 0; b < _barCount; b++) {
      // -1 at the left end, 0 in the middle, 1 at the right.
      final position = b / (_barCount - 1) * 2 - 1;
      final envelope =
          math.pow(math.cos(position * math.pi / 2), 1.2).toDouble();

      final voiceTerm =
          drive.voice * envelope * (0.55 + 0.45 * presenceHash(b, 31));
      final scanDistance = (position - scanPosition).abs();
      final scanTerm =
          drive.mutation * math.exp(-scanDistance * scanDistance * 14) * 0.7;
      final shimmer =
          (0.04 + 0.06 * drive.turbulence) * math.sin(frame.time * 1.7 + b * 0.8);

      final extent =
          (0.05 + voiceTerm + scanTerm + shimmer).clamp(0.0, 1.0) * maxHeight;
      final x = center.dx - span / 2 + b * step;
      // Listening lifts the bars off the rule; speaking straddles it.
      final barCenterY = center.dy - extent * 0.5 * drive.flow * 0.5;

      canvas.drawRect(
        Rect.fromCenter(
          center: Offset(x, barCenterY),
          width: barWidth,
          height: math.max(barWidth, extent),
        ),
        Paint()
          ..color = drive
              .ink(0.15 + 0.55 * envelope + 0.3 * drive.warmth)
              .withValues(
                alpha: (drive.presence * (0.3 + 0.7 * envelope))
                    .clamp(0.0, 1.0),
              ),
      );
    }

    // The hairline rule the bars are cut against.
    canvas.drawLine(
      Offset(center.dx - span / 2, center.dy),
      Offset(center.dx + span / 2, center.dy),
      Paint()
        ..color = drive
            .ink(0.1 + 0.3 * drive.warmth)
            .withValues(alpha: drive.presence * 0.4)
        ..strokeWidth = 1,
    );
  }

  @override
  bool shouldRepaint(covariant EchoBarsPainter oldDelegate) => true;
}
