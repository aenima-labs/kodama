import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../paper_theme.dart';
import '../presence/presence_clock.dart';
import 'mark_geometry.dart';

/// Motes of light in an invisible sphere around the tree.
///
/// The tree itself never moves; the air around it does. Each mood is one
/// verb (see [DustDrive]): the dust rests in a loose sphere, flows in along
/// radial lanes while Kodama listens, hangs while it decides, gathers into a
/// spinning ring while it thinks, and is carried outward by its voice while
/// it speaks. A syllable reaches the inner shell first and the outer shell
/// later ([PresenceFrame.speechAgo]), so speech visibly travels.
///
/// Motes behind the tree are painted first, so the silhouette splits the
/// field into a far and a near half. Sizes are fractions of the tree, not
/// logical pixels, so the dust reads the same on a laptop as on a phone.
///
/// Pure function of the frame: every mote's home comes from [presenceHash],
/// its travel from the integrated phases. Nothing is stored between paints.
class StardustSpherePainter extends CustomPainter {
  StardustSpherePainter(this.frame, {this.opacity = 1, this.mote});

  final PresenceFrame frame;

  /// 0..1. Lock screen fades the field in without hiding the tree.
  final double opacity;

  /// Mote tint. Defaults to pale gold, which glows on a dark ground.
  final Color? mote;

  static const _defaultMote = KodamaColors.goldPale;

  /// Phones draw fewer motes; laptops and the web have the headroom.
  static int get pool => switch (defaultTargetPlatform) {
    TargetPlatform.iOS || TargetPlatform.android => 100,
    _ => 130,
  };

  /// Mote radius range as a fraction of the tree's side: about 2.4–5.6
  /// logical px around the 180 px session tree.
  static const _minRadius = 0.0133;
  static const _radiusSpread = 0.0178;

  static const _variants = 4;
  static const _spriteSide = 64.0;

  static ui.Image? _sprite;
  static const _spriteVersion = 6;
  static int _spriteBuilt = 0;

  /// Four soft blobs in one strip. None is a round disc: each is a slight
  /// ellipse with the bright centre pulled off middle, so a mote reads as
  /// a fleck of gold rather than a coin.
  static ui.Image _moteSprite() {
    final cached = _sprite;
    if (cached != null && _spriteBuilt == _spriteVersion) return cached;
    const side = 64;
    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder);
    const shapes = <(double, double, double, double)>[
      (0.96, 0.84, -0.5, 0.2),
      (0.86, 1.0, 0.4, -0.4),
      (1.0, 0.8, 0.2, 0.5),
      (0.9, 0.9, -0.3, -0.2),
    ];
    for (var i = 0; i < shapes.length; i++) {
      final (sx, sy, ox, oy) = shapes[i];
      final origin = Offset(i * side + side / 2, side / 2);
      canvas.save();
      canvas.clipRect(
        Rect.fromLTWH(i * side.toDouble(), 0, side.toDouble(), side.toDouble()),
      );
      canvas.translate(origin.dx + ox, origin.dy + oy);
      canvas.scale(sx, sy);
      canvas.translate(-side / 2, -side / 2);
      final center = const Offset(side / 2, side / 2);
      // Core stays crisp; the rest of the circle is a dim halo that
      // ends before the cell edge.
      const glow = side * 0.46;
      canvas.drawCircle(
        center,
        glow,
        Paint()
          ..shader = ui.Gradient.radial(
            center,
            glow,
            PaintMask.spriteFalloff,
            const [0.0, 0.30, 0.52, 0.78, 1.0],
          ),
      );
      canvas.restore();
    }
    final image = recorder.endRecording().toImageSync(
      side * shapes.length,
      side,
    );
    _sprite = image;
    _spriteBuilt = _spriteVersion;
    return image;
  }

  @override
  void paint(Canvas canvas, Size size) => paintPass(canvas, size);

  /// [pass] selects the far or near half. Omit it to draw both, far first.
  void paintPass(Canvas canvas, Size size, {StardustPass? pass}) {
    if (size.isEmpty || opacity <= 0.01) return;
    if (pass != StardustPass.front) {
      _paintHalf(canvas, size, behind: true);
    }
    if (pass != StardustPass.behind) {
      _paintHalf(canvas, size, behind: false);
    }
  }

  void _paintHalf(Canvas canvas, Size size, {required bool behind}) {
    final dust = frame.dust;
    final count = pool;
    final shown = count * dust.density;
    if (shown <= 0) return;

    final asset = MarkGeometry.assetRect(size);
    final side = asset.width;
    final center = Offset(
      asset.left + side * MarkGeometry.sphereCenter.dx,
      asset.top + side * MarkGeometry.sphereCenter.dy,
    );
    final radius = side * MarkGeometry.sphereRadius;
    final time = frame.time;
    final nod = frame.nod;
    final moving = 1 - dust.hang;
    const floor = MarkGeometry.dustFloor;

    var tint = mote ?? _defaultMote;
    if (frame.drive.errorTint) {
      tint = Color.lerp(KodamaColors.error, KodamaColors.mark, 0.45)!;
    }
    // Light motes glow additively on the dark paper; the deep gold used on
    // parchment would vanish under `plus`, so it composites normally.
    final additive = tint.computeLuminance() > 0.4;

    final transforms = <RSTransform>[];
    final rects = <Rect>[];
    final colors = <Color>[];

    for (var k = 0; k < count; k++) {
      final fadeIn = (shown - k).clamp(0.0, 1.0);
      if (fadeIn <= 0) break;

      final h0 = presenceHash(k, 41);
      final h1 = presenceHash(k, 42);
      final h2 = presenceHash(k, 43);
      final h3 = presenceHash(k, 44);
      final h4 = presenceHash(k, 45);

      final theta = h1 * math.pi * 2;
      final phi = math.acos((2 * h2 - 1).clamp(-1.0, 1.0));
      final heading = _rotateY(
        _onShell(1, theta, phi),
        frame.dustSpin * (0.8 + 0.4 * h3) + h4,
      );

      // Each mote rides its own lane from the inner shell to the outer one
      // (or back), wrapping and fading at both ends.
      final lane = _frac(h0 + frame.dustLane * (0.75 + 0.5 * h3));
      final laneR = 0.36 + 0.72 * lane;
      final laneFade =
          _smoothstep(0, 0.14, lane) * (1 - _smoothstep(0.82, 1, lane));
      final shellR = 0.6 + 0.42 * math.sqrt(h0);
      var r = shellR + (laneR - shellR) * dust.flow;
      final laneAlpha = 1 + (laneFade - 1) * dust.flow;
      r *=
          1 +
          0.04 *
              dust.breath *
              math.sin(time * math.pi * 2 / 5 + h4 * 0.6) *
              (1 - dust.flow) *
              moving;
      r *= 1 - 0.1 * dust.listen - 0.08 * dust.hang;
      var p = heading * r;

      if (dust.ring > 0.001) {
        final ang = h1 * math.pi * 2 + frame.dustRing * (0.9 + 0.2 * h3);
        final rr = 0.86 + 0.07 * (h2 - 0.5);
        var q = _V(math.cos(ang) * rr, (h0 - 0.5) * 0.08, math.sin(ang) * rr);
        q = _rotateZ(_rotateX(q, 0.42), -0.2);
        p = p + (q + p * -1) * dust.ring;
      }

      var y =
          p.y +
          0.1 * dust.ring +
          dust.hang * 0.018 * math.sin(time * 1.6 + h3 * math.pi * 2) -
          dust.sink * 0.35 * (0.5 + 0.5 * h2) -
          0.11 * nod * (0.6 + 0.4 * h2);
      var x = p.x;
      if (dust.jitter > 0.001) {
        x += dust.jitter * 0.03 * math.sin(time * 23 + h1 * 40);
        y += dust.jitter * 0.03 * math.cos(time * 19 + h2 * 40);
      }
      p = _V(x, y, p.z);

      final dist = p.len;
      if (dist < 1e-6) continue;
      final wave =
          dust.speech * frame.speechAgo(math.max(0.0, dist - 0.3) * 0.42);
      p = p * (1 + 0.16 * wave);
      if (behind != (p.z < 0)) continue;

      final micGlow =
          dust.listen * frame.mic * (1 - _smoothstep(0.4, 0.95, dist));
      // Fade out under the pot instead of piling up on its bottom edge.
      final above = _smoothstep(floor - 0.12, floor + 0.02, p.y);
      final depthT = ((p.z / dist).clamp(-1.0, 1.0) + 1) / 2;
      final twinkle =
          1 -
          dust.ring *
              0.45 *
              (0.5 + 0.5 * math.sin(time * (6 + 7 * h4) + h1 * 20));
      final alpha =
          opacity *
          fadeIn *
          above *
          laneAlpha *
          (dust.bright + 0.55 * wave + 0.5 * micGlow) *
          (0.7 + 0.3 * depthT) *
          twinkle *
          (1 - 0.45 * nod);
      if (alpha <= 0.02) continue;

      // +Y is up on screen. z > 0 is toward the camera.
      final at = Offset(center.dx + p.x * radius, center.dy - p.y * radius);
      final rPx =
          side *
          (_minRadius + _radiusSpread * h2) *
          (0.7 + 0.4 * depthT) *
          dust.size *
          (1 + 0.45 * wave);
      final variant = (h3 * _variants).floor().clamp(0, _variants - 1);
      final cell = variant * _spriteSide;
      transforms.add(
        RSTransform.fromComponents(
          rotation: (h4 - 0.5) * 0.5,
          scale: rPx * 2.3 / _spriteSide,
          anchorX: cell + _spriteSide / 2,
          anchorY: _spriteSide / 2,
          translateX: at.dx,
          translateY: at.dy,
        ),
      );
      rects.add(Rect.fromLTWH(cell, 0, _spriteSide, _spriteSide));
      colors.add(tint.withValues(alpha: alpha.clamp(0.0, 1.0)));
    }

    if (transforms.isEmpty) return;
    // Modulate tints the soft sprite with gold and keeps its alpha.
    // SrcOver here would stamp the color across the whole cell, which is
    // the square. The paint composites that tinted sprite onto the field.
    canvas.drawAtlas(
      _moteSprite(),
      transforms,
      rects,
      colors,
      BlendMode.modulate,
      null,
      Paint()
        ..filterQuality = FilterQuality.medium
        ..blendMode = additive ? BlendMode.plus : BlendMode.srcOver,
    );
  }

  @override
  bool shouldRepaint(covariant StardustSpherePainter oldDelegate) => true;
}

/// Far half of the sphere, or the near half in front of the tree.
enum StardustPass { behind, front }

class _V {
  const _V(this.x, this.y, this.z);

  final double x;
  final double y;
  final double z;

  double get len => math.sqrt(x * x + y * y + z * z);

  _V operator +(_V o) => _V(x + o.x, y + o.y, z + o.z);

  _V operator *(double s) => _V(x * s, y * s, z * s);
}

_V _onShell(double shell, double theta, double phi) {
  final s = math.sin(phi);
  return _V(
    shell * s * math.cos(theta),
    shell * math.cos(phi),
    shell * s * math.sin(theta),
  );
}

_V _rotateX(_V v, double a) {
  final c = math.cos(a);
  final s = math.sin(a);
  return _V(v.x, v.y * c - v.z * s, v.y * s + v.z * c);
}

_V _rotateY(_V v, double a) {
  final c = math.cos(a);
  final s = math.sin(a);
  return _V(v.x * c + v.z * s, v.y, -v.x * s + v.z * c);
}

_V _rotateZ(_V v, double a) {
  final c = math.cos(a);
  final s = math.sin(a);
  return _V(v.x * c - v.y * s, v.x * s + v.y * c, v.z);
}

double _frac(double v) => v - v.floorToDouble();

double _smoothstep(double e0, double e1, double x) {
  final t = ((x - e0) / (e1 - e0)).clamp(0.0, 1.0);
  return t * t * (3 - 2 * t);
}

/// Tree and stardust in one paint. Far motes, then the tree, then near
/// motes, so the silhouette hides the far half of the orbit. A separate
/// image widget composites after [CustomPaint.foregroundPainter], which
/// hid every mote behind the silhouette.
class BonsaiStardust extends StatefulWidget {
  const BonsaiStardust({
    super.key,
    required this.frame,
    required this.size,
    this.gold = false,
    this.opacity = 1,
  });

  final PresenceFrame frame;
  final double size;

  /// Gold raster instead of parchment. Under a [PaperSheet] the tree is
  /// cut out of the paper in the palette's colour either way.
  final bool gold;
  final double opacity;

  @override
  State<BonsaiStardust> createState() => _BonsaiStardustState();
}

class _BonsaiStardustState extends State<BonsaiStardust> {
  ImageStream? _stream;
  ImageStreamListener? _listener;
  ui.Image? _source;
  ui.Image? _scaled;
  int _scaledSide = 0;
  double _scaledDpr = 0;

  @override
  void initState() {
    super.initState();
    _resolve();
  }

  @override
  void didUpdateWidget(covariant BonsaiStardust oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.gold != widget.gold) _resolve();
    if (oldWidget.size != widget.size) _scaledSide = 0;
  }

  void _resolve() {
    final next = AssetImage(
      widget.gold ? MarkGeometry.goldAsset : MarkGeometry.asset,
      package: MarkGeometry.package,
    ).resolve(const ImageConfiguration());
    if (next.key == _stream?.key) return;
    if (_listener != null) _stream?.removeListener(_listener!);
    _listener = ImageStreamListener((info, _) {
      if (!mounted) return;
      setState(() {
        _source = info.image;
        _scaledSide = 0;
      });
    });
    _stream = next..addListener(_listener!);
  }

  /// Rasterise the tree once at device pixels. A logical-pixel bake gets
  /// scaled up on a retina screen and the silhouette goes soft.
  ui.Image? _treeAtSize(double dpr) {
    final src = _source;
    final side = (widget.size * dpr).round();
    if (src == null || side <= 0) return null;
    if (_scaled != null && _scaledSide == side && _scaledDpr == dpr) {
      return _scaled;
    }
    final recorder = ui.PictureRecorder();
    paintImage(
      canvas: Canvas(recorder),
      rect: Rect.fromLTWH(0, 0, side.toDouble(), side.toDouble()),
      image: src,
      fit: BoxFit.contain,
      filterQuality: FilterQuality.high,
    );
    final previous = _scaled;
    final baked = recorder.endRecording().toImageSync(side, side);
    _scaled = baked;
    _scaledSide = side;
    _scaledDpr = dpr;
    if (previous != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) => previous.dispose());
    }
    return baked;
  }

  @override
  void dispose() {
    if (_listener != null) _stream?.removeListener(_listener!);
    final scaled = _scaled;
    if (scaled != null) {
      WidgetsBinding.instance.addPostFrameCallback((_) => scaled.dispose());
    }
    super.dispose();
  }

  final _paintKey = GlobalKey();

  @override
  Widget build(BuildContext context) {
    final sheet = PaperSheet.maybeOf(context);
    return CustomPaint(
      key: _paintKey,
      size: Size.square(widget.size),
      painter: _TreeThenDustPainter(
        image: _treeAtSize(View.of(context).devicePixelRatio),
        frame: widget.frame,
        opacity: widget.opacity,
        paper: sheet?.inkFor(_paintKey),
        treeColor: sheet?.palette.tree ?? KodamaColors.gold,
        mote: sheet?.palette.mote,
      ),
    );
  }
}

class _TreeThenDustPainter extends CustomPainter {
  _TreeThenDustPainter({
    required this.image,
    required this.frame,
    required this.opacity,
    required this.paper,
    required this.treeColor,
    required this.mote,
  });

  final ui.Image? image;
  final PresenceFrame frame;
  final double opacity;
  final PaperInk? paper;
  final Color treeColor;
  final Color? mote;

  @override
  void paint(Canvas canvas, Size size) {
    final dust = StardustSpherePainter(frame, opacity: opacity, mote: mote);
    dust.paintPass(canvas, size, pass: StardustPass.behind);
    final tree = image;
    if (tree != null) {
      final rect = Offset.zero & size;
      final src = Rect.fromLTWH(
        0,
        0,
        tree.width.toDouble(),
        tree.height.toDouble(),
      );
      final paper = this.paper;
      if (paper == null) {
        canvas.drawImageRect(
          tree,
          src,
          rect,
          Paint()..filterQuality = FilterQuality.none,
        );
      } else {
        // Silhouette first, paper srcIn on top: a dstIn stamp left the
        // antialiased rim of the fill rect behind as hairlines.
        canvas.saveLayer(rect, Paint());
        canvas.drawImageRect(
          tree,
          src,
          rect,
          Paint()..filterQuality = FilterQuality.none,
        );
        canvas.drawRect(
          rect,
          paper.paint(treeColor)..blendMode = BlendMode.srcIn,
        );
        canvas.restore();
      }
    }
    dust.paintPass(canvas, size, pass: StardustPass.front);
  }

  @override
  bool shouldRepaint(covariant _TreeThenDustPainter oldDelegate) => true;
}
