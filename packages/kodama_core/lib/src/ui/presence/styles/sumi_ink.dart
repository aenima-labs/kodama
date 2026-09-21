import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../presence_clock.dart';

/// A single wet brush blot that breathes with the voice — the most classical
/// register of the five, closer to a monograph plate than to a UI.
///
/// The blot's outline is a circle deformed by a few low harmonics; churn
/// moves those harmonics, so thinking makes the edge crawl while the blot
/// stays put, and speaking pushes the whole shape open on each syllable.
class SumiInkPainter extends CustomPainter {
  SumiInkPainter(this.frame);

  final PresenceFrame frame;

  /// Perimeter samples. Enough that the straight segments between them read
  /// as a wet edge rather than a polygon.
  static const _samples = 96;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    final center = size.center(Offset.zero).translate(0, drive.flow * -6);
    final base = focalRadius(size) * (0.48 + 0.2 * drive.presence);
    final breath = math.sin(frame.pulsePhase * math.pi * 2) * 0.05;
    final bloom = 1 + breath + drive.voice * 0.42;

    final outer = _blotPath(center, base * bloom, 0);
    final inner = _blotPath(center, base * bloom * 0.56, 7);

    // The bleed: ink wicking out into the paper past the stroke itself.
    canvas.drawPath(
      outer,
      Paint()
        ..color = drive
            .ink(0.15 + 0.35 * drive.warmth)
            .withValues(alpha: drive.presence * 0.3)
        ..maskFilter = MaskFilter.blur(BlurStyle.normal, base * 0.16),
    );
    canvas.drawPath(
      outer,
      Paint()
        ..color = drive
            .ink(0.2 + 0.4 * drive.warmth)
            .withValues(alpha: drive.presence * 0.5),
    );
    canvas.drawPath(
      inner,
      Paint()
        ..color = drive
            .ink(0.55 + 0.45 * drive.warmth)
            .withValues(alpha: drive.presence * (0.45 + 0.4 * drive.voice)),
    );

    _paintSpatter(canvas, center, base);
  }

  /// A circle pushed around by four harmonics. [seed] shifts them so the
  /// inner core is not a scale copy of the outline.
  Path _blotPath(Offset center, double radius, int seed) {
    final drive = frame.drive;
    final wobble = 0.05 + 0.11 * drive.turbulence;
    final path = Path();

    for (var i = 0; i <= _samples; i++) {
      final angle = i / _samples * math.pi * 2;
      var deform = 0.0;
      for (var k = 2; k <= 5; k++) {
        deform +=
            wobble /
            (k - 1) *
            math.sin(
              k * angle + frame.churnPhase * (0.3 + k * 0.16) + seed + k * 1.7,
            );
      }
      final r = radius * (1 + deform);
      final point = Offset(
        center.dx + math.cos(angle) * r,
        center.dy + math.sin(angle) * r,
      );
      if (i == 0) {
        path.moveTo(point.dx, point.dy);
      } else {
        path.lineTo(point.dx, point.dy);
      }
    }
    return path..close();
  }

  /// Droplets thrown off the brush. They only really appear once there is
  /// voice behind the stroke.
  void _paintSpatter(Canvas canvas, Offset center, double base) {
    final drive = frame.drive;
    final count = (3 * drive.presence + 6 * drive.voice).round().clamp(0, 9);

    for (var k = 0; k < count; k++) {
      final h0 = presenceHash(k, 21);
      final h1 = presenceHash(k, 22);
      final angle = h0 * math.pi * 2 + frame.time * 0.05;
      final distance = base * (1.25 + 0.75 * h1 + 0.3 * drive.voice);
      final radius = base * (0.015 + 0.045 * h1);
      canvas.drawCircle(
        Offset(
          center.dx + math.cos(angle) * distance,
          center.dy + math.sin(angle) * distance,
        ),
        radius,
        Paint()
          ..color = drive
              .ink(0.35 + 0.5 * drive.warmth)
              .withValues(alpha: drive.presence * (0.2 + 0.5 * h0)),
      );
    }
  }

  @override
  bool shouldRepaint(covariant SumiInkPainter oldDelegate) => true;
}
