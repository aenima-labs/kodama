import 'package:flutter/material.dart';

/// Paints concentric rings expanding outward from the center — the "echo a
/// spirit sends through the forest" (木霊, kodama) — driven by real voice
/// energy rather than a decorative loop.
///
/// A continuously repeating [phase] (0..1) drives several rings staggered
/// in time; [amplitude] (0..1) scales how far and how visibly they travel,
/// so a silent room shows almost nothing and a loud voice sends a strong
/// ripple.
class RipplePainter extends CustomPainter {
  RipplePainter({
    required this.color,
    required this.phase,
    required this.amplitude,
    this.ringCount = 3,
    this.baseRadius = 0.28,
    this.maxRadius = 1.0,
  });

  final Color color;

  /// 0..1, repeating — the animation clock driving ring expansion.
  final double phase;

  /// 0..1 — live amplitude (voice energy) or a low idle default.
  final double amplitude;

  final int ringCount;

  /// Fraction of the smaller canvas dimension where a ring is "born".
  final double baseRadius;

  /// Fraction of the smaller canvas dimension where a ring fully fades out.
  final double maxRadius;

  @override
  void paint(Canvas canvas, Size size) {
    if (amplitude <= 0.02) return;
    final center = size.center(Offset.zero);
    final scale = size.shortestSide / 2;

    for (var i = 0; i < ringCount; i++) {
      final ringPhase = (phase + i / ringCount) % 1.0;
      final radius = (baseRadius + (maxRadius - baseRadius) * ringPhase) * scale;
      // Fade in briefly, then fade out for the rest of the ring's travel.
      final fadeOut = 1 - ringPhase;
      final opacity = (fadeOut * fadeOut) * amplitude.clamp(0, 1);
      if (opacity <= 0.01) continue;

      final paint = Paint()
        ..color = color.withValues(alpha: color.a * opacity)
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.6;
      canvas.drawCircle(center, radius, paint);
    }
  }

  @override
  bool shouldRepaint(covariant RipplePainter oldDelegate) =>
      oldDelegate.color != color ||
      oldDelegate.phase != phase ||
      oldDelegate.amplitude != amplitude;
}
