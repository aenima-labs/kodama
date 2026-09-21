import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../presence_clock.dart';

/// The falling-particle mechanic with the glyphs taken out: leaves tumbling
/// down the screen with slow embers drifting up through them.
///
/// This is the most literal reading of the brand's "bark, moss, lacquer, old
/// wood, parchment, candlelight" cue — the leaves carry the mood's flow and
/// the embers carry its warmth. Thinking spins the leaves in place instead
/// of moving them, so the screen churns without going anywhere.
class LeafFallPainter extends CustomPainter {
  LeafFallPainter(this.frame);

  final PresenceFrame frame;

  static const _maxLeaves = 34;
  static const _maxEmbers = 12;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    _paintLeaves(canvas, size);
    _paintEmbers(canvas, size);
  }

  void _paintLeaves(Canvas canvas, Size size) {
    final drive = frame.drive;
    final count = (8 + _maxLeaves * drive.presence).round().clamp(
      4,
      _maxLeaves,
    );
    final descent = -frame.flowPhase;
    // Leaves start and finish out of frame so none of them pop in.
    final margin = size.height * 0.12;
    final travel = size.height + margin * 2;

    for (var k = 0; k < count; k++) {
      final h0 = presenceHash(k);
      final h1 = presenceHash(k, 1);
      final h2 = presenceHash(k, 2);
      final h3 = presenceHash(k, 3);
      final spinDir = h0 > 0.5 ? 1.0 : -1.0;

      final phase = (descent * (0.5 + h0) + h1) % 1.0;
      final y = phase * travel - margin;

      final sway =
          math.sin(frame.time * (0.35 + h0 * 0.5) + h1 * math.pi * 2) *
          (10 + 30 * drive.turbulence);
      final x = h2 * size.width + sway;

      // Tumble is driven by churn as well as time, so a mood that changes
      // fast without travelling (thinking) still reads as motion.
      final spin =
          spinDir * (frame.time * 0.25 + frame.churnPhase * 0.9) +
          h1 * math.pi * 2;
      final length = (11 + 17 * h3) * (0.72 + 0.28 * drive.presence);
      // Scaling the width by the spin fakes the leaf turning edge-on.
      final width = length * 0.34 * (0.3 + 0.7 * math.cos(spin * 1.3).abs());

      final tone = drive.ink(0.1 + 0.45 * h2 + 0.35 * drive.warmth);
      final alpha =
          (drive.presence * (0.3 + 0.55 * h0) * (0.8 + 0.4 * drive.voice))
              .clamp(0.0, 1.0);

      canvas.save();
      canvas.translate(x, y);
      canvas.rotate(spin);
      canvas.drawPath(
        _leafPath(length, width),
        Paint()..color = tone.withValues(alpha: alpha),
      );
      canvas.drawLine(
        Offset(0, -length / 2),
        Offset(0, length / 2),
        Paint()
          ..color = drive
              .ink(0.65 + 0.3 * drive.warmth)
              .withValues(alpha: alpha * 0.5)
          ..strokeWidth = 0.8,
      );
      canvas.restore();
    }
  }

  /// Embers always rise, whatever the flow is doing — they are the fire the
  /// session is sitting beside, not part of the weather.
  void _paintEmbers(Canvas canvas, Size size) {
    final drive = frame.drive;
    final count = (2 + 6 * drive.presence + 5 * drive.voice).round().clamp(
      0,
      _maxEmbers,
    );

    for (var k = 0; k < count; k++) {
      final h0 = presenceHash(k, 11);
      final h1 = presenceHash(k, 12);
      final h2 = presenceHash(k, 13);

      final phase = (frame.pulsePhase * (0.1 + 0.09 * h0) + h1) % 1.0;
      final y = size.height * (1.05 - phase * 1.1);
      final x =
          h1 * size.width +
          math.sin(frame.time * (0.5 + h2) + h0 * 6) * (8 + 18 * h2);

      // Brightest mid-flight, gone by the time they reach the top.
      final life = math.sin(phase * math.pi);
      final alpha = (drive.presence * life * (0.35 + 0.5 * h2)).clamp(0.0, 1.0);
      if (alpha <= 0.01) continue;

      final radius = 1.1 + 1.6 * h0;
      final tone = drive.ink(0.55 + 0.45 * h2);
      canvas.drawCircle(
        Offset(x, y),
        radius * 2.6,
        Paint()
          ..color = tone.withValues(alpha: alpha * 0.35)
          ..maskFilter = MaskFilter.blur(BlurStyle.normal, radius * 1.6),
      );
      canvas.drawCircle(
        Offset(x, y),
        radius,
        Paint()..color = tone.withValues(alpha: alpha),
      );
    }
  }

  Path _leafPath(double length, double width) => Path()
    ..moveTo(0, -length / 2)
    ..quadraticBezierTo(width, 0, 0, length / 2)
    ..quadraticBezierTo(-width, 0, 0, -length / 2)
    ..close();

  @override
  bool shouldRepaint(covariant LeafFallPainter oldDelegate) => true;
}
