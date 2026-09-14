import 'dart:math' as math;

import 'package:flutter/material.dart';

/// Sumi-e ensō as a tuft of parallel bristle polylines — the look from
/// when the stroke first read as a real fude. No second filled ribbon
/// (that was the ghost overlay). Size/radius stay with the lock screen.
///
/// [seed] is fixed for one lap so already-inked points never crawl, but
/// changes each cycle so no two strokes match.
class EnsoBrushPainter extends CustomPainter {
  EnsoBrushPainter({
    required this.color,
    required this.sweep,
    required this.startAngle,
    required this.strokeWidth,
    this.seed = 0,
    this.paintTip = false,
    this.radiusFactor = 0.40,
  });

  final Color color;
  final double sweep;
  final double startAngle;
  final double strokeWidth;
  final int seed;
  final bool paintTip;
  final double radiusFactor;

  static const _samples = 160;
  static const _bristles = 15;

  /// Slightly open. Smaller than the old missing-quarter; varies per
  /// [seed] so some laps almost meet and some leave a breath.
  double get _openGap => 0.018 + 0.032 * _r01(16);

  @override
  void paint(Canvas canvas, Size size) {
    final maxW = math.min(size.width, size.height) * 0.055;
    final radius = math.min(size.width, size.height) * radiusFactor;
    if (radius <= 0) return;
    final center = size.center(Offset.zero);

    final clampedSweep = sweep.clamp(0.0, 1.0);
    if (clampedSweep <= 0) {
      if (paintTip) _drawTip(canvas, center, radius, maxW);
      return;
    }

    _drawBristles(
      canvas,
      center,
      radius,
      maxW,
      clampedSweep * (1 - _openGap),
    );
  }

  /// Fine 入筆, a thicker pressed belly, then lift into a dry taper.
  /// Peak location and amount shift with [seed]; low-frequency pressure
  /// noise keeps the belly from reading as a uniform band.
  double _widthAt(double t, double maxW) {
    final tt = t.clamp(0.0, 1.0);
    final peakT = 0.30 + 0.18 * _r01(1);
    final start = 0.10 + 0.05 * _r01(2);
    final peak = 1.18 + 0.34 * _r01(3);
    final end = 0.045 + 0.05 * _r01(4);

    double envelope;
    if (tt < peakT) {
      final rise = Curves.easeOutCubic.transform((tt / peakT).clamp(0.0, 1.0));
      envelope = start + (peak - start) * rise;
    } else {
      final span = (1 - peakT).clamp(1e-4, 1.0);
      final fall = Curves.easeInCubic.transform(
        ((tt - peakT) / span).clamp(0.0, 1.0),
      );
      envelope = peak + (end - peak) * fall;
    }

    final mid = math.sin(tt * math.pi);
    final pressure =
        (_valueNoise(tt * 2.0 + _r01(5), 11) * 2 - 1) * 0.22;
    envelope *= 1 + mid * mid * pressure;
    return maxW * envelope.clamp(0.04, 1.9);
  }

  double _pack(double t) {
    final belly = 0.72 + 0.16 * _r01(8);
    final unpackT = 0.36 + 0.14 * _r01(9);
    final tt = t.clamp(0.0, 1.0);
    double base;
    if (tt < unpackT) {
      base = belly;
    } else {
      final span = (1 - unpackT).clamp(1e-4, 1.0);
      base = belly *
          (1 -
              Curves.easeIn.transform(
                ((tt - unpackT) / span).clamp(0.0, 1.0),
              ));
    }
    final mid = math.sin(tt * math.pi);
    final n = (_valueNoise(tt * 1.8 + _r01(10), 13) * 2 - 1) * 0.08;
    return (base + mid * n).clamp(0.12, 0.92);
  }

  Offset _pos(Offset center, double radius, double angle, double lateral, double t) {
    final a1 = 0.010 + 0.034 * _r01(20);
    final a2 = 0.006 + 0.022 * _r01(21);
    final p1 = _r01(22) * math.pi * 2;
    final p2 = _r01(23) * math.pi * 2;
    final hand = (_valueNoise(t * 1.4 + _r01(24), 25) * 2 - 1) * 0.014;
    final r = radius *
        (1 +
            a1 * math.sin(angle + p1) +
            a2 * math.sin(2 * angle + p2) +
            hand);
    return Offset(
      center.dx + math.cos(angle) * (r + lateral),
      center.dy + math.sin(angle) * (r + lateral),
    );
  }

  void _drawBristles(
    Canvas canvas,
    Offset center,
    double radius,
    double maxW,
    double until,
  ) {
    final arc = 1 - _openGap;
    final peakW = _widthAt(0.38, maxW);
    final hairW = math.max(0.55, (peakW / _bristles) * (0.9 + 0.7 * _pack(0.38)));

    for (var b = 0; b < _bristles; b++) {
      final u = (b + 0.5) / _bristles - 0.5;
      final startT = u.abs() * (0.08 + 0.08 * _r01(30 + b)) * arc;
      final hairBias = (_r01(60 + b) - 0.5) * 0.10;
      final radial = u.abs() * 2;
      final inkFrac = (0.96 -
              0.08 * radial -
              0.14 * radial * _r01(41 + b) +
              0.04 * (_r01(40 + b) - 0.5))
          .clamp(0.78, 0.995);
      final inkEnd = math.max(startT + 0.08 * arc, arc * inkFrac);
      final baseAlpha = 0.62 + 0.30 * _r01(80 + b);
      final path = Path();
      var started = false;

      void addPoint(double t) {
        if (t < startT || t > inkEnd) return;
        if (t > until) return;
        final uStroke = (t / arc).clamp(0.0, 1.0);
        final pack = _pack(uStroke);
        final width = _widthAt(uStroke, maxW);
        final spread = 0.55 + 0.45 * (1 - pack);
        final lateral = u * (1 + hairBias) * width * spread;
        final angle = startAngle + t * 2 * math.pi;
        final p = _pos(center, radius, angle, lateral, uStroke);
        if (!started) {
          path.moveTo(p.dx, p.dy);
          started = true;
        } else {
          path.lineTo(p.dx, p.dy);
        }
      }

      for (var i = 0; i <= _samples; i++) {
        final t = i / _samples;
        if (t > until) {
          addPoint(until);
          break;
        }
        addPoint(t);
      }
      if (!started) continue;

      canvas.drawPath(
        path,
        Paint()
          ..color = color.withValues(alpha: color.a * baseAlpha)
          ..style = PaintingStyle.stroke
          ..strokeWidth = hairW
          ..strokeCap = StrokeCap.butt
          ..strokeJoin = StrokeJoin.round,
      );
    }
  }

  void _drawTip(Canvas canvas, Offset center, double radius, double maxW) {
    final w = _widthAt(0, maxW);
    final p = _pos(center, radius, startAngle, 0, 0);
    canvas.drawCircle(
      p,
      math.max(0.9, w * 0.35),
      Paint()..color = color,
    );
  }

  double _r01(int salt) => _hash(seed.toDouble(), salt);

  double _valueNoise(double x, int salt) {
    final i = x.floor();
    final f = x - i;
    final u = f * f * (3 - 2 * f);
    return _hash(i, salt) * (1 - u) + _hash(i + 1, salt) * u;
  }

  double _hash(num x, int salt) {
    final n = math.sin(
          x.toDouble() * 127.1 +
              salt * 311.7 +
              seed * 19.17 +
              seed * seed * 0.013,
        ) *
        43758.5453;
    return n - n.floorToDouble();
  }

  @override
  bool shouldRepaint(covariant EnsoBrushPainter oldDelegate) =>
      oldDelegate.color != color ||
      oldDelegate.sweep != sweep ||
      oldDelegate.startAngle != startAngle ||
      oldDelegate.strokeWidth != strokeWidth ||
      oldDelegate.seed != seed ||
      oldDelegate.paintTip != paintTip ||
      oldDelegate.radiusFactor != radiusFactor;
}
