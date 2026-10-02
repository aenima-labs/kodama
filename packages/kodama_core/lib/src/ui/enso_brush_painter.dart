import 'dart:math' as math;

import 'package:flutter/material.dart';

import 'ink/ink_brush.dart';
import 'ink/stroke_texture.dart';
import 'paper_theme.dart';

/// Sumi-e ensō. Geometry (hand wobble, width envelope, open gap) stays
/// here; ink (ribbon, lift hairs, spatter, baked texture) lives in
/// [InkBrush] so the presence ensō can share it.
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
    this.dry = 0,
    this.flickT,
    this.gapScale = 1,
    this.openGap,
    this.widthScale = 1,
    this.mottle = 0.35,
    this.textured = true,
    this.paper,
  });

  /// 0..1 — how much the ink surface mottles like gold leaf. Low reads as
  /// matte ink on paper; 1 is the hold ring's gold.
  final double mottle;

  /// Off for tiny strokes where a texture bake is not worth it.
  final bool textured;

  /// Cuts the ribbon out of the paper in [color] instead of flat ink; see
  /// [InkBrush.stroke]. Its origin is this painter's top-left.
  final PaperInk? paper;

  final Color color;
  final double sweep;
  final double startAngle;
  final double strokeWidth;
  final int seed;
  final bool paintTip;
  final double radiusFactor;

  /// 0..1 — grows flying-white gaps so a fade dries instead of blinking out.
  final double dry;

  /// When set and [sweep] has passed it, droplets throw off the flick.
  final double? flickT;

  /// Multiplier on the open gap. 0 closes the ring fully.
  final double gapScale;

  /// Override for the seeded default gap (fraction of the circle).
  final double? openGap;

  /// Scales the fude width (breath / voice).
  final double widthScale;

  /// Slightly open. Smaller than the old missing-quarter; varies per
  /// [seed] so some laps almost meet and some leave a breath.
  double get _openGap {
    final base = openGap ?? (0.018 + 0.032 * _r01(16));
    return (base * gapScale.clamp(0.0, 1.0)).clamp(0.0, 0.95);
  }

  // Seeds used by _widthAt / _pos. Hoisted once per paint so the samples
  // don't re-run _r01 for constants.
  late final double _peakT;
  late final double _wStart;
  late final double _wPeak;
  late final double _wEnd;
  late final double _wNoiseOff;
  late final double _posA1;
  late final double _posA2;
  late final double _posP1;
  late final double _posP2;
  late final double _posHandOff;
  bool _hoisted = false;

  void _hoist() {
    if (_hoisted) return;
    _hoisted = true;
    // Blunt plant, pressed belly, and a lift that stays fairly wide — the
    // brush comes off the paper with its hairs still spread; it is the
    // ink running out (the coverage stamp) that thins the end, not the
    // geometry.
    _peakT = 0.30 + 0.18 * _r01(1);
    _wStart = 0.62 + 0.12 * _r01(2);
    _wPeak = 1.18 + 0.34 * _r01(3);
    _wEnd = 0.30 + 0.15 * _r01(4);
    _wNoiseOff = _r01(5);
    _posA1 = 0.010 + 0.034 * _r01(20);
    _posA2 = 0.006 + 0.022 * _r01(21);
    _posP1 = _r01(22) * math.pi * 2;
    _posP2 = _r01(23) * math.pi * 2;
    _posHandOff = _r01(24);
  }

  @override
  void paint(Canvas canvas, Size size) {
    _hoist();
    final maxW = math.min(size.width, size.height) * 0.055 * widthScale;
    final radius = math.min(size.width, size.height) * radiusFactor;
    if (radius <= 0) return;
    final center = size.center(Offset.zero);
    final arc = 1 - _openGap;
    if (arc <= 0.02) return;

    final clampedSweep = sweep.clamp(0.0, 1.0);

    // Texture is keyed on the resting width so breath and voice don't
    // trigger re-bakes; the stamp tolerates the few percent of drift.
    final fill = paper?.paint(color);
    final texture = textured && fill == null
        ? StrokeTextures.enso(
            center: center,
            radius: radius,
            width: math.min(size.width, size.height) * 0.055,
            arc: arc,
            startAngle: startAngle,
            mottle: mottle,
          )
        : null;

    InkBrush.stroke(
      canvas: canvas,
      color: color,
      seed: seed,
      until: clampedSweep,
      dry: dry,
      flickT: flickT,
      paintTip: paintTip,
      maxWidth: maxW,
      texture: texture,
      fill: fill,
      positionAt: (t, lateral) {
        final angle = startAngle + t * arc * 2 * math.pi;
        return _pos(center, radius, angle, lateral, t);
      },
      widthAt: (t) => _widthAt(t, maxW),
    );
  }

  /// Fine 入筆, a thicker pressed belly, then lift into a dry taper.
  /// Peak location and amount shift with [seed]; low-frequency pressure
  /// noise keeps the belly from reading as a uniform band.
  double _widthAt(double t, double maxW) {
    final tt = t.clamp(0.0, 1.0);

    double envelope;
    if (tt < _peakT) {
      final rise = Curves.easeOutCubic.transform((tt / _peakT).clamp(0.0, 1.0));
      envelope = _wStart + (_wPeak - _wStart) * rise;
    } else {
      final span = (1 - _peakT).clamp(1e-4, 1.0);
      final fall = Curves.easeInCubic.transform(
        ((tt - _peakT) / span).clamp(0.0, 1.0),
      );
      envelope = _wPeak + (_wEnd - _wPeak) * fall;
    }

    final mid = math.sin(tt * math.pi);
    final pressure = (_valueNoise(tt * 2.0 + _wNoiseOff, 11) * 2 - 1) * 0.12;
    envelope *= 1 + mid * mid * pressure;
    return maxW * envelope.clamp(0.04, 1.9);
  }

  Offset _pos(
    Offset center,
    double radius,
    double angle,
    double lateral,
    double t,
  ) {
    final hand = (_valueNoise(t * 1.4 + _posHandOff, 25) * 2 - 1) * 0.014;
    final r =
        radius *
        (1 +
            _posA1 * math.sin(angle + _posP1) +
            _posA2 * math.sin(2 * angle + _posP2) +
            hand);
    return Offset(
      center.dx + math.cos(angle) * (r + lateral),
      center.dy + math.sin(angle) * (r + lateral),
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
    final n =
        math.sin(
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
      oldDelegate.radiusFactor != radiusFactor ||
      oldDelegate.dry != dry ||
      oldDelegate.flickT != flickT ||
      oldDelegate.gapScale != gapScale ||
      oldDelegate.openGap != openGap ||
      oldDelegate.widthScale != widthScale ||
      oldDelegate.mottle != mottle ||
      oldDelegate.textured != textured ||
      oldDelegate.paper != paper;
}
