import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../presence_clock.dart';

/// Concentric rings travelling out from a small core — 木霊 read literally:
/// the echo a spirit sends through the forest.
///
/// This is the old `RipplePainter` promoted to a style of its own and driven
/// far harder by the voice, with the gusts it used to sit under removed.
/// Listening inverts the travel so the rings converge inward instead, which
/// reads as the room being drawn in.
class EchoRingsPainter extends CustomPainter {
  EchoRingsPainter(this.frame);

  final PresenceFrame frame;

  static const _ringCount = 5;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    final center = size.center(Offset.zero);
    final focal = focalRadius(size);
    final reach = math.min(size.shortestSide * 0.5, focal * 2.6);
    final inward = drive.flow > 0;

    for (var i = 0; i < _ringCount; i++) {
      // Age, always advancing: a ring fades as it gets older whichever way
      // it is travelling.
      final age = (frame.pulsePhase * 0.42 + i / _ringCount) % 1.0;
      final travel = inward ? 1 - age : age;

      final wobble =
          1 + drive.turbulence * 0.06 * math.sin(frame.time * 4 + i * 2.1);
      final radius = (focal * 0.22 + (reach - focal * 0.22) * travel) * wobble;
      final fade = (1 - age) * (1 - age);
      final alpha = (drive.presence * fade * (0.3 + 0.85 * drive.voice)).clamp(
        0.0,
        1.0,
      );
      if (alpha <= 0.01) continue;

      canvas.drawCircle(
        center,
        radius,
        Paint()
          ..color = drive
              .ink(0.25 + 0.55 * drive.warmth)
              .withValues(alpha: alpha)
          ..style = PaintingStyle.stroke
          ..strokeWidth = 0.8 + 2 * fade,
      );
    }

    // The source the echoes leave from.
    final coreRadius =
        focal * 0.12 * (1 + drive.voice * 0.6 + drive.turbulence * 0.1);
    canvas.drawCircle(
      center,
      coreRadius,
      Paint()
        ..color = drive
            .ink(0.6 + 0.4 * drive.warmth)
            .withValues(alpha: drive.presence * (0.4 + 0.5 * drive.voice)),
    );
  }

  @override
  bool shouldRepaint(covariant EchoRingsPainter oldDelegate) => true;
}
