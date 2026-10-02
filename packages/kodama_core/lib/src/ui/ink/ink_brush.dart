import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import 'paper_stain.dart';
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
  ///
  /// [fill] replaces the ink for the ribbon and the spatter: the paper
  /// sheet recoloured to gold ([PaperInk.paint]). [texture] is then
  /// ignored, and [dry] no longer carves bristle channels: the ink sinks
  /// into the paper instead — see [_paintDrying].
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
    Paint? fill,
  }) {
    final clamped = until.clamp(0.0, 1.0);
    if (clamped <= 0) {
      if (paintTip) {
        _drawTip(canvas, color, positionAt, widthAt);
      }
      return;
    }
    final dried = dry.clamp(0.0, 1.0);
    final ribbon = _ribbon(
      seed: seed,
      positionAt: positionAt,
      widthAt: widthAt,
      until: clamped,
      sampleCount: sampleCount,
    );
    final drops = flickT != null && clamped >= flickT
        ? _spatterDrops(
            seed: seed,
            positionAt: positionAt,
            widthAt: widthAt,
            flickT: flickT.clamp(0.0, 1.0),
          )
        : const <_Drop>[];

    // On paper the ribbon always goes through the drying mask, even at
    // dry 0 where the threshold still clears every inked pixel. Switching
    // pipelines on the first drying frame composited the same ink
    // differently for one frame — a flick just as the ink started to dry.
    if (fill != null) {
      if (dried < 1 && ribbon != null) {
        _paintDrying(canvas, ribbon, drops, fill, dried, widthAt);
      } else if (ribbon == null) {
        for (final drop in drops) {
          canvas.drawCircle(drop.centre, drop.radius, fill);
        }
      }
      return;
    }
    if (ribbon != null) {
      canvas.drawPath(ribbon.path, fill ?? _inkPaint(color, texture, dried));
    }
    for (final drop in drops) {
      canvas.drawCircle(
        drop.centre,
        drop.radius,
        fill ??
            (Paint()
              ..color = color.withValues(
                alpha: color.a * (0.25 + 0.55 * drop.load),
              )),
      );
    }
  }

  // Drying mask, in 0..1 grey. Base for anything inked, plus the brush's
  // load (heavy at the plant and the pressed belly, light in the lift and
  // at the edges), plus the paper tooth. A rising threshold then keeps
  // only what is still wet: the lift, the edges and the peaks of the tooth
  // go first, the pooled belly last.
  static const _dryBase = 0.06;
  static const _dryLoad = 0.70;
  static const _dryEdge = 0.55;
  static const _dryGrain = 0.22;
  static const _dryGrainSpread = 0.08;
  static const _dryDropLoad = 0.25;

  /// How sharply ink gives way at the threshold. Softer reads as a fade;
  /// harder as a stencil.
  static const _drySharpness = 7.0;

  /// Composites the ribbon through a mask that dries with [dry]. Plain
  /// layers and blend modes: grey load and grain summed with `plus`, the
  /// threshold applied as the mask layer's colour filter, the paper ink
  /// laid `srcIn` over what survives.
  static void _paintDrying(
    Canvas canvas,
    _Ribbon ribbon,
    List<_Drop> drops,
    Paint fill,
    double dry,
    double Function(double t) widthAt,
  ) {
    var bounds = ribbon.path.getBounds();
    for (final drop in drops) {
      bounds = bounds.expandToInclude(
        Rect.fromCircle(center: drop.centre, radius: drop.radius),
      );
    }
    bounds = bounds.inflate(2);

    Paint grey(double v) => Paint()
      ..color = Color.from(alpha: 1, red: v, green: v, blue: v)
      ..isAntiAlias = true;
    final grain = Paint()
      ..shader = fill.shader
      ..colorFilter = _grainFilter
      ..blendMode = BlendMode.plus
      ..isAntiAlias = true;

    canvas.saveLayer(bounds, Paint());

    // The threshold filter turns untouched layer pixels into ink whenever
    // its bias is positive, so the stroke's bounds show up as a rectangle
    // beside the ribbon. Coverage drawn first, then the mask via dstIn,
    // keeps only the ribbon and the droplets.
    final cover = Paint()
      ..color = const Color(0xFFFFFFFF)
      ..isAntiAlias = true;
    canvas.drawPath(ribbon.path, cover);
    for (final drop in drops) {
      canvas.drawCircle(drop.centre, drop.radius, cover);
    }

    canvas.saveLayer(bounds, Paint()..blendMode = BlendMode.dstIn);
    canvas.saveLayer(bounds, Paint()..colorFilter = _dryThreshold(dry));
    canvas.drawPath(ribbon.path, grey(_dryBase));
    canvas.drawVertices(
      _loadVertices(ribbon, widthAt),
      BlendMode.dst,
      Paint()..blendMode = BlendMode.plus,
    );
    for (final drop in drops) {
      canvas.drawCircle(
        drop.centre,
        drop.radius,
        grey(_dryBase + _dryDropLoad * drop.load),
      );
    }
    canvas.drawPath(ribbon.path, grain);
    for (final drop in drops) {
      canvas.drawCircle(drop.centre, drop.radius, grain);
    }
    canvas.restore();
    canvas.restore();

    final ink = Paint()
      ..shader = fill.shader
      ..colorFilter = fill.colorFilter
      ..color = fill.color
      ..isAntiAlias = true
      ..blendMode = BlendMode.srcIn;
    canvas.drawPath(ribbon.path, ink);
    for (final drop in drops) {
      canvas.drawCircle(drop.centre, drop.radius, ink);
    }
    canvas.restore();
  }

  /// Paper luminance as grey around [_dryGrain], one [_dryGrainSpread]
  /// per standard deviation of the sheet.
  static final _grainFilter = () {
    const c = 255 * _dryGrainSpread / PaperTexture.spreadLuma;
    const offset = 255 * _dryGrain - c * PaperTexture.meanLuma;
    return const ColorFilter.matrix(<double>[
      0.2126 * c, 0.7152 * c, 0.0722 * c, 0, offset, //
      0.2126 * c, 0.7152 * c, 0.0722 * c, 0, offset, //
      0.2126 * c, 0.7152 * c, 0.0722 * c, 0, offset, //
      0, 0, 0, 0, 255, //
    ]);
  }();

  /// Grey to alpha: opaque above the threshold, gone below it. At [dry] 0
  /// every inked pixel clears it; at 1 none does.
  static ColorFilter _dryThreshold(double dry) {
    final threshold = -0.05 + 1.12 * dry;
    const k = _drySharpness;
    return ColorFilter.matrix(<double>[
      0, 0, 0, 0, 0, //
      0, 0, 0, 0, 0, //
      0, 0, 0, 0, 0, //
      k, 0, 0, 0, -k * threshold * 255,
    ]);
  }

  /// The brush's load as vertex greys: along the stroke from width, the
  /// plant and the lift; across it from centre to edge.
  static ui.Vertices _loadVertices(
    _Ribbon ribbon,
    double Function(double t) widthAt,
  ) {
    final n = ribbon.ts.length;
    var maxWidth = 1e-6;
    final widths = <double>[];
    for (final t in ribbon.ts) {
      final w = widthAt(t) * entryPool(t);
      widths.add(w);
      maxWidth = math.max(maxWidth, w);
    }
    final loads = <double>[
      for (var i = 0; i < n; i++)
        _loadAt(ribbon.ts[i], widths[i] / maxWidth) * _dryLoad,
    ];
    Color g(double v) => Color.from(alpha: 1, red: v, green: v, blue: v);

    final positions = <Offset>[];
    final colors = <Color>[];
    void tri(Offset a, double va, Offset b, double vb, Offset c, double vc) {
      positions.addAll([a, b, c]);
      colors.addAll([g(va), g(vb), g(vc)]);
    }

    for (var i = 0; i < n - 1; i++) {
      final la = loads[i];
      final lb = loads[i + 1];
      final ea = la * _dryEdge;
      final eb = lb * _dryEdge;
      for (final edge in [ribbon.outer, ribbon.inner]) {
        tri(edge[i], ea, ribbon.centre[i], la, edge[i + 1], eb);
        tri(ribbon.centre[i], la, ribbon.centre[i + 1], lb, edge[i + 1], eb);
      }
    }
    return ui.Vertices(ui.VertexMode.triangles, positions, colors: colors);
  }

  /// 0..1 ink left in the brush at [t] with relative width [width]. The
  /// brush runs dry along the stroke, so the lift has least to give up
  /// and the plant most.
  static double _loadAt(double t, double width) {
    final lift = ((t - _liftStart) / (1 - _liftStart)).clamp(0.0, 1.0);
    return ((0.2 + 0.3 * width + 0.5 * (1 - t)) * (1 - 0.45 * lift)).clamp(
      0.0,
      1.0,
    );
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

  static _Ribbon? _ribbon({
    required int seed,
    required Offset Function(double t, double lateral) positionAt,
    required double Function(double t) widthAt,
    required double until,
    required int sampleCount,
  }) {
    final outer = <Offset>[];
    final inner = <Offset>[];
    final centre = <Offset>[];
    final ts = <double>[];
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
      centre.add(positionAt(t, 0));
      ts.add(t);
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
    return _Ribbon(path, ts, outer, centre, inner);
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

  static List<_Drop> _spatterDrops({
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
    final drops = <_Drop>[];
    for (var k = 0; k < count; k++) {
      final h0 = _r01(seed, 110 + k);
      final h1 = _r01(seed, 140 + k);
      final h2 = _r01(seed, 170 + k);
      // Thrown forward and outward from the lift, close to the stroke —
      // droplets, not a trail across the sheet.
      final along = (0.6 + 1.6 * h0) * w;
      final side = (0.3 + 1.1 * h1) * w * (h2 > 0.5 ? 1 : -1);
      final radius = w * (0.05 + 0.11 * h2) * (1 - 0.4 * h0);
      drops.add(
        _Drop(
          Offset(p.dx + tx * along + nx * side, p.dy + ty * along + ny * side),
          radius,
          h0,
        ),
      );
    }
    return drops;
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

/// The ribbon outline plus the samples it was built from.
class _Ribbon {
  const _Ribbon(this.path, this.ts, this.outer, this.centre, this.inner);

  final Path path;
  final List<double> ts;
  final List<Offset> outer;
  final List<Offset> centre;
  final List<Offset> inner;
}

/// A droplet thrown off the flick. [load] 0..1 is how much ink it carries.
class _Drop {
  const _Drop(this.centre, this.radius, this.load);

  final Offset centre;
  final double radius;
  final double load;
}
