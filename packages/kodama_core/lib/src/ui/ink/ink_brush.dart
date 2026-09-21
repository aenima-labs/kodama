import 'dart:math' as math;

import 'package:flutter/material.dart';

import 'stroke_texture.dart';

/// Shared sumi-e stroke, built in layers like the real thing:
///
///   body     one opaque ribbon, edges finely serrated where the paper tooth
///            catches the brush;
///   coverage the [InkTexture] is sampled as a shader on that path, so the
///            flying white is carved *inside* the stroke. The polar bake is
///            never drawn as a rectangle — Impeller was leaking it as a
///            white square whenever dstIn/saveLayer was used to stamp;
///   spatter  droplets thrown off the flick.
///
/// Everything drawn is the same ink. The growing tip is rounded; the
/// plant tapers on so it never sits on the polar seam.
///
/// Geometry is supplied by the caller ([positionAt] / [widthAt]) so the
/// lock-screen ensō and the presence ensō share the ink, not the path.
abstract final class InkBrush {
  static const bristles = 15;
  static const samples = 160;

  /// Paints one stroke. [until] is 0..1 along the envelope; [dry] 0..1
  /// opens the flying white (a fade that dries rather than blinks out).
  static void stroke({
    required Canvas canvas,
    required Color color,
    required int seed,
    required Offset Function(double t, double lateral) positionAt,
    required double Function(double t) widthAt,
    double Function(double t)? packAt,
    required double until,
    double dry = 0,
    double? flickT,
    bool paintTip = false,
    double maxWidth = 8,
    int sampleCount = samples,
    int bristleCount = bristles,
    InkTexture? texture,
  }) {
    final clamped = until.clamp(0.0, 1.0);
    if (clamped <= 0) {
      if (paintTip) {
        _drawTip(canvas, color, positionAt, widthAt);
      }
      return;
    }
    final dried = dry.clamp(0.0, 1.0);
    final path = _ribbonPath(
      seed: seed,
      positionAt: positionAt,
      widthAt: widthAt,
      until: clamped,
      sampleCount: sampleCount,
    );
    if (path != null) {
      canvas.drawPath(path, _inkPaint(color, texture, dried));
    }
    if (flickT != null && clamped >= flickT) {
      _drawSpatter(
        canvas: canvas,
        color: color,
        seed: seed,
        positionAt: positionAt,
        widthAt: widthAt,
        flickT: flickT.clamp(0.0, 1.0),
      );
    }
  }

  /// Coverage lives in the texture's alpha. Sampling it as a shader on
  /// the ribbon path means Impeller never composites a rectangle — the
  /// polar bake cannot leak as a square.
  static Paint _inkPaint(Color color, InkTexture? texture, double dry) {
    if (texture == null) {
      return Paint()
        ..color = color.withValues(alpha: color.a * (1 - 0.35 * dry))
        ..isAntiAlias = true;
    }

    final bounds = texture.bounds;
    final image = texture.image;
    final center = bounds.center;
    final matrix = Matrix4.identity()
      ..translateByDouble(center.dx, center.dy, 0, 1)
      ..rotateZ(texture.rotation)
      ..translateByDouble(-center.dx, -center.dy, 0, 1)
      ..translateByDouble(bounds.left, bounds.top, 0, 1)
      ..scaleByDouble(
        bounds.width / image.width,
        bounds.height / image.height,
        1,
        1,
      );

    // Soft ramp: mid-alphas are bristle streaks (paper showing through).
    // A steep threshold flattened every hair into a solid bar.
    const gain = 1.2;
    final threshold = 0.06 + 0.28 * dry;
    final offset = -threshold * gain;
    return Paint()
      ..isAntiAlias = true
      ..shader = ImageShader(
        image,
        TileMode.decal,
        TileMode.decal,
        matrix.storage,
      )
      ..colorFilter = ColorFilter.matrix(<double>[
        0, 0, 0, 0, color.r * 255, //
        0, 0, 0, 0, color.g * 255, //
        0, 0, 0, 0, color.b * 255, //
        0, 0, 0, gain * color.a, offset * 255 * color.a,
      ]);
  }

  /// The plant tapers on; a back-cap would sit on the polar seam and
  /// read as a cut of the wrong colour.
  static double entryPool(double t) {
    if (t > 0.06) return 1;
    final u = t / 0.06;
    return 0.12 + 0.88 * u * (2 - u);
  }

  /// Where the lift begins, as a fraction of the stroke.
  static const _liftStart = 0.68;

  static Path? _ribbonPath({
    required int seed,
    required Offset Function(double t, double lateral) positionAt,
    required double Function(double t) widthAt,
    required double until,
    required int sampleCount,
  }) {
    final outer = <Offset>[];
    final inner = <Offset>[];
    for (var i = 0; i <= sampleCount; i++) {
      var t = i / sampleCount;
      if (t > until) t = until;
      final half = widthAt(t) * entryPool(t) / 2;
      final lift = ((t - _liftStart) / (1 - _liftStart)).clamp(0.0, 1.0);
      final drift = 0.04 * (1 + 0.4 * lift);
      final tooth = 0.03 * (1 + 1.2 * lift);
      final o =
          1 +
          drift * (_noise(t * 14 + seed * 0.7, 1) - 0.5) * 2 +
          tooth * (_hash(i.toDouble(), 5 + seed) - 0.5) * 2;
      final n =
          1 +
          drift * (_noise(t * 13 + seed * 0.7, 3) - 0.5) * 2 +
          tooth * (_hash(i.toDouble(), 9 + seed) - 0.5) * 2;
      outer.add(positionAt(t, half * o));
      inner.add(positionAt(t, -half * n));
      if (t >= until) break;
    }
    if (outer.length < 2) return null;

    final tipAlong =
        positionAt(until, 0) - positionAt(math.max(0.0, until - 0.02), 0);

    final path = Path()..moveTo(outer.first.dx, outer.first.dy);
    for (var i = 1; i < outer.length; i++) {
      path.lineTo(outer[i].dx, outer[i].dy);
    }
    _endCap(path, outer.last, inner.last, tipAlong);
    for (var i = inner.length - 2; i >= 0; i--) {
      path.lineTo(inner[i].dx, inner[i].dy);
    }
    path.close();
    return path;
  }

  /// Semicircle from the current point [from] to [to], on the side of
  /// [outward]. A radial close reads as a cut; a brush sits round.
  static void _endCap(Path path, Offset from, Offset to, Offset outward) {
    final radius = (from - to).distance / 2;
    if (radius < 0.35 || outward.distanceSquared < 1e-8) {
      path.lineTo(to.dx, to.dy);
      return;
    }
    final across = to - from;
    final cross = across.dx * outward.dy - across.dy * outward.dx;
    path.arcToPoint(to, radius: Radius.circular(radius), clockwise: cross < 0);
  }

  static void _drawSpatter({
    required Canvas canvas,
    required Color color,
    required int seed,
    required Offset Function(double t, double lateral) positionAt,
    required double Function(double t) widthAt,
    required double flickT,
  }) {
    final p = positionAt(flickT, 0);
    final p2 = positionAt((flickT + 0.012).clamp(0.0, 1.0), 0);
    var tx = p2.dx - p.dx;
    var ty = p2.dy - p.dy;
    final tLen = math.sqrt(tx * tx + ty * ty);
    if (tLen < 1e-4) {
      tx = 1;
      ty = 0;
    } else {
      tx /= tLen;
      ty /= tLen;
    }
    final nx = -ty;
    final ny = tx;
    final w = widthAt(flickT);
    final count = 4 + (_r01(seed, 3) * 4).round();
    for (var k = 0; k < count; k++) {
      final h0 = _r01(seed, 110 + k);
      final h1 = _r01(seed, 140 + k);
      final h2 = _r01(seed, 170 + k);
      // Thrown forward and outward from the lift, close to the stroke —
      // droplets, not a trail across the sheet.
      final along = (0.6 + 1.6 * h0) * w;
      final side = (0.3 + 1.1 * h1) * w * (h2 > 0.5 ? 1 : -1);
      final radius = w * (0.05 + 0.11 * h2) * (1 - 0.4 * h0);
      canvas.drawCircle(
        Offset(p.dx + tx * along + nx * side, p.dy + ty * along + ny * side),
        radius,
        Paint()..color = color.withValues(alpha: color.a * (0.25 + 0.55 * h0)),
      );
    }
  }

  static void _drawTip(
    Canvas canvas,
    Color color,
    Offset Function(double t, double lateral) positionAt,
    double Function(double t) widthAt,
  ) {
    final w = widthAt(0);
    final p = positionAt(0, 0);
    canvas.drawCircle(p, math.max(0.9, w * 0.35), Paint()..color = color);
  }

  static double _r01(int seed, int salt) {
    final n =
        math.sin(seed * 19.17 + salt * 311.7 + seed * seed * 0.013) *
        43758.5453;
    return n - n.floorToDouble();
  }

  /// Smooth 0..1 value noise along one axis.
  static double _noise(double x, int salt) {
    final i = x.floorToDouble();
    final f = x - i;
    final u = f * f * (3 - 2 * f);
    return _hash(i, salt) * (1 - u) + _hash(i + 1, salt) * u;
  }

  static double _hash(double x, int salt) {
    final n = math.sin(x * 127.1 + salt * 311.7) * 43758.5453;
    return n - n.floorToDouble();
  }
}
