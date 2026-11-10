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
/// radial lanes while Kodama listens, gathers into a loose rocking band while
/// it decides, closes that band into a spinning ring while it thinks, and is
/// carried outward by its voice while it speaks. A syllable reaches the inner
/// shell first and the outer shell later ([PresenceFrame.speechAgo]), so
/// speech visibly travels.
///
/// Each spark is a softened kodama.house spark: a glow around a bead of
/// light with a faint four-point glint, some of them ice-white. Their tint, share of ice and
/// twinkle follow the mood, and the tree carries the site's moving gold
/// sheen.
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

  /// Spark size range as a fraction of the tree's side: about 1–2.7
  /// logical px around the 180 px session tree. The site's glow reaches 5×
  /// that, but its tree is about 2.5× bigger, so on the session tree the
  /// glow stays tighter and fainter or the halos merge into fog. The core
  /// is kept short (the site's star arms reach 2.6×) so a spark reads as a
  /// point of light rather than a drawn star.
  static const _minSpark = 0.0055;
  static const _sparkSpread = 0.0095;
  static const _glowReach = 3.4;
  static const _glowAlpha = 0.7;
  static const _starReach = 1.8;

  /// The cool sparks on kodama.house. Only drawn on the dark paper, where
  /// they glow; on parchment every spark is the palette's mote.
  static const _ice = Color(0xFFD6E8F0);

  /// Share of ice sparks at rest, before [DustDrive.cool] and warm.
  static const _iceShare = 0.18;

  static const _cell = 64.0;
  static const _glowCell = Rect.fromLTWH(0, 0, _cell, _cell);
  static const _starCell = Rect.fromLTWH(_cell, 0, _cell, _cell);

  static ui.Image? _sprite;
  static const _spriteVersion = 8;
  static int _spriteBuilt = 0;

  /// A white soft glow and a white core side by side, tinted per spark by
  /// [Canvas.drawAtlas]. The glow fades linearly from a 0.55 core. The core
  /// is a round bead of light with kodama.house's four-point spark laid
  /// faintly over it, so a spark glints without reading as a drawn star.
  static ui.Image _sparkSprite() {
    final cached = _sprite;
    if (cached != null && _spriteBuilt == _spriteVersion) return cached;
    const half = _cell / 2;
    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder);
    const centre = Offset(half, half);
    canvas.drawRect(
      _glowCell,
      Paint()
        ..shader = ui.Gradient.radial(centre, half, [
          PaintMask.opaque.withValues(alpha: 0.55),
          PaintMask.clear,
        ]),
    );
    const k = half - 10;
    const cx = _cell + half;
    const bead = Offset(cx, half);
    canvas.drawCircle(
      bead,
      k * 0.55,
      Paint()
        ..shader = ui.Gradient.radial(
          bead,
          k * 0.55,
          [PaintMask.opaque, PaintMask.opaque, PaintMask.clear],
          [0, 0.45, 1],
        ),
    );
    final star = Path()
      ..moveTo(cx, half - k)
      ..quadraticBezierTo(cx, half, cx + k, half)
      ..quadraticBezierTo(cx, half, cx, half + k)
      ..quadraticBezierTo(cx, half, cx - k, half)
      ..quadraticBezierTo(cx, half, cx, half - k)
      ..close();
    canvas.drawPath(
      star,
      Paint()
        ..color = PaintMask.opaque.withValues(alpha: 0.3)
        ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 1.5),
    );
    final image = recorder.endRecording().toImageSync(
      (_cell * 2).toInt(),
      _cell.toInt(),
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

    final base = mote ?? _defaultMote;
    // Light motes glow additively on the dark paper; the deep gold used on
    // parchment would vanish under `plus`, so it composites normally.
    final additive = base.computeLuminance() > 0.4;
    final error = frame.drive.errorTint;
    final errorTint = Color.lerp(KodamaColors.error, KodamaColors.mark, 0.45)!;
    // Warm pulls the gold toward rich gold; cool pulls it toward ice and
    // turns more of the sparks ice-white. The nod cools for a moment.
    final cool = (dust.cool + 0.4 * nod).clamp(0.0, 1.0);
    final gold = additive
        ? Color.lerp(
            Color.lerp(base, KodamaColors.gold, 0.8 * dust.warm)!,
            _ice,
            0.35 * cool,
          )!
        : base;
    final iceShare = additive
        ? (_iceShare + 0.5 * cool - 0.15 * dust.warm).clamp(0.0, 0.7)
        : 0.0;

    final glows = <RSTransform>[];
    final stars = <RSTransform>[];
    final glowRects = <Rect>[];
    final starRects = <Rect>[];
    final glowColors = <Color>[];
    final starColors = <Color>[];

    for (var k = 0; k < count; k++) {
      final fadeIn = (shown - k).clamp(0.0, 1.0);
      if (fadeIn <= 0) break;

      final h0 = presenceHash(k, 41);
      final h1 = presenceHash(k, 42);
      final h2 = presenceHash(k, 43);
      final h3 = presenceHash(k, 44);
      final h4 = presenceHash(k, 45);
      final h5 = presenceHash(k, 46);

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
        // Rocking also loosens the band, so deciding reads as dust gathering
        // and thinking as the ring it closes into.
        final thick = 0.08 + 0.22 * dust.rock;
        var q = _V(math.cos(ang) * rr, (h0 - 0.5) * thick, math.sin(ang) * rr);
        // Deciding rocks the band like a balance before it starts to turn.
        final tilt = -0.2 + dust.rock * 0.16 * math.sin(time * 2.4);
        q = _rotateZ(_rotateX(q, 0.42), tilt);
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
      // Each spark twinkles at its own pace; the ring twinkles faster.
      final twinkleRate = (0.45 + 1.05 * h3) * (1 + 2.5 * dust.ring);
      final twinkle =
          1 -
          dust.sparkle * (0.5 + 0.5 * math.sin(time * twinkleRate + h1 * 9));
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
      final spark =
          side *
          (_minSpark + _sparkSpread * h2) *
          (0.7 + 0.4 * depthT) *
          dust.size *
          (1 + 0.45 * wave);
      final rotation = (h4 - 0.5) * 0.3;
      var tone = error ? errorTint : (h5 < iceShare ? _ice : gold);
      // A syllable heats the spark toward parchment white.
      if (wave > 0.01 && additive) {
        tone = Color.lerp(tone, KodamaColors.mark, 0.6 * wave)!;
      }
      final a = alpha.clamp(0.0, 1.0);
      glows.add(
        RSTransform.fromComponents(
          rotation: 0,
          scale: spark * _glowReach * 2 / _cell,
          anchorX: _cell / 2,
          anchorY: _cell / 2,
          translateX: at.dx,
          translateY: at.dy,
        ),
      );
      glowRects.add(_glowCell);
      glowColors.add(tone.withValues(alpha: a * _glowAlpha));
      stars.add(
        RSTransform.fromComponents(
          rotation: rotation,
          scale: spark * _starReach * 2 / (_cell - 20),
          // Anchors are in the source rect's own coordinates.
          anchorX: _cell / 2,
          anchorY: _cell / 2,
          translateX: at.dx,
          translateY: at.dy,
        ),
      );
      starRects.add(_starCell);
      starColors.add(tone.withValues(alpha: a));
    }

    if (glows.isEmpty) return;
    final sprite = _sparkSprite();
    // Modulate tints the white sprite and keeps its alpha. SrcOver here
    // would stamp the colour across the whole cell, which is the square.
    // The paint composites the tinted sparks onto the field.
    final paint = Paint()
      ..filterQuality = FilterQuality.medium
      ..blendMode = additive ? BlendMode.plus : BlendMode.srcOver;
    canvas
      ..drawAtlas(
        sprite,
        glows,
        glowRects,
        glowColors,
        BlendMode.modulate,
        null,
        paint,
      )
      ..drawAtlas(
        sprite,
        stars,
        starRects,
        starColors,
        BlendMode.modulate,
        null,
        paint,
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
      // One layer for the tree, so the sheen lands on the silhouette only.
      canvas.saveLayer(rect, Paint());
      canvas.drawImageRect(
        tree,
        src,
        rect,
        Paint()..filterQuality = FilterQuality.none,
      );
      if (paper != null) {
        // Silhouette first, paper srcIn on top: a dstIn stamp left the
        // antialiased rim of the fill rect behind as hairlines.
        canvas.drawRect(
          rect,
          paper.paint(treeColor)..blendMode = BlendMode.srcIn,
        );
      }
      _paintSheen(canvas, rect);
      canvas.restore();
    }
    dust.paintPass(canvas, size, pass: StardustPass.front);
  }

  /// The gold sheen from kodama.house: a 115° band, three times the tree's
  /// width, sliding to and fro across it. Deep gold at the band's ends, pale
  /// gold at its middle. [DustDrive.glint] sets its strength and each
  /// syllable adds to it, so the tree catches the voice.
  void _paintSheen(Canvas canvas, Rect rect) {
    final dust = frame.dust;
    final glint =
        (dust.glint + 0.5 * dust.speech * frame.speechAgo(0)).clamp(0.0, 1.0) *
        opacity;
    if (glint <= 0.01) return;
    final pos = 0.5 - 0.5 * math.cos(frame.sheenPhase);
    const dir = Offset(0.906, 0.423);
    final span = rect.width * 3;
    final peak = rect.center + dir * ((0.5 - pos) * (span - rect.width));
    final deep = KodamaColors.goldDeep.withValues(alpha: 0.5 * glint);
    final pale = KodamaColors.goldPale.withValues(alpha: 0.85 * glint);
    final clearGold = KodamaColors.gold.withValues(alpha: 0);
    canvas.drawRect(
      rect,
      Paint()
        ..blendMode = BlendMode.srcATop
        ..shader = ui.Gradient.linear(
          peak - dir * (span / 2),
          peak + dir * (span / 2),
          [deep, clearGold, pale, clearGold, deep],
          const [0, 0.35, 0.5, 0.65, 1],
        ),
    );
  }

  @override
  bool shouldRepaint(covariant _TreeThenDustPainter oldDelegate) => true;
}
