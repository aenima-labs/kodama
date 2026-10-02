import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../paper_theme.dart';
import '../presence/presence_clock.dart';
import 'mark_geometry.dart';

/// Motes of light drifting inside an invisible sphere around the tree.
///
/// The tree itself never moves; the weather around it does. Stardust reads
/// the dust weights on the drive (`drift`, `orbit`, `blow`, `lift`,
/// `density`, `speech`) and the phases the clock integrates for them.
/// Other presence styles keep using `flow` and `energy`.
///
/// The field is a sphere. Motes behind the tree are painted first so an
/// orbit in one direction is all that shows; nearer motes are larger.
///
/// Pure function of the frame: every mote's home position comes from
/// [presenceHash], its travel from the integrated phases. Nothing is stored
/// between paints.
class StardustSpherePainter extends CustomPainter {
  StardustSpherePainter(this.frame, {this.opacity = 1, this.mote});

  final PresenceFrame frame;

  /// 0..1. Lock screen fades the field in without hiding the tree.
  final double opacity;

  /// Mote tint. Defaults to pale gold, which glows on a dark ground.
  final Color? mote;

  static final _defaultMote = Color.lerp(
    KodamaColors.gold,
    const Color(0xFFFFF6D8),
    0.4,
  )!;

  static const _pool = 56;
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
            const [
              Color(0xFFFFFFFF),
              Color(0xFFFFFFFF),
              Color(0x8CFFFFFF),
              Color(0x26FFFFFF),
              Color(0x00FFFFFF),
            ],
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
    final drive = frame.drive;
    final shown = _pool * drive.density;
    if (shown <= 0) return;

    final asset = MarkGeometry.assetRect(size);
    final side = asset.width;
    final center = Offset(
      asset.left + side * MarkGeometry.sphereCenter.dx,
      asset.top + side * MarkGeometry.sphereCenter.dy,
    );
    final radius = side * MarkGeometry.sphereRadius;
    final wind = _windDir(frame.blowAngle);
    final gust = drive.speech * drive.voice;

    final transforms = <RSTransform>[];
    final rects = <Rect>[];
    final colors = <Color>[];

    for (var k = 0; k < _pool; k++) {
      final fadeIn = (shown - k).clamp(0.0, 1.0);
      if (fadeIn <= 0) break;

      final h0 = presenceHash(k, 31);
      final h1 = presenceHash(k, 32);
      final h2 = presenceHash(k, 33);
      final h3 = presenceHash(k, 34);
      final h4 = presenceHash(k, 35);
      final h5 = presenceHash(k, 36);

      final shell = 0.55 + 0.45 * math.sqrt(h0);
      final theta = h1 * math.pi * 2;
      final phi = math.acos((2 * h2 - 1).clamp(-1.0, 1.0));
      var p = _onShell(shell, theta, phi);

      p = _rotate(p, _axis(h3, h4, h5), frame.driftPhase * (0.7 + 0.6 * h3));
      p = _rotate(p, const _V(0, 1, 0), frame.orbitPhase * (0.85 + 0.3 * h4));
      p = _lift(p, frame.liftPhase * (0.75 + 0.5 * h2));

      final strength = _fanStrength(p, wind);
      final blowAxis = p.cross(wind);
      if (blowAxis.len > 1e-4 && frame.blowPhase != 0) {
        p = _rotate(
          p,
          blowAxis,
          frame.blowPhase * strength * (0.75 + 0.5 * h5),
        );
      }

      p = _abovePot(p, MarkGeometry.dustFloor);

      final layerZ = p.z;
      if (behind != (layerZ < 0)) continue;

      final wob = frame.time * (0.4 + 0.6 * h3) + h4 * math.pi * 2;
      final wobAmp = 0.045 * (0.35 + 0.65 * drive.turbulence);
      p +=
          _V(math.sin(wob), math.cos(wob * 0.7), math.sin(wob * 0.45 + 1.3)) *
          wobAmp;
      p *= 1 + 0.12 * gust;
      p = _abovePot(p, MarkGeometry.dustFloor);

      final len2 = p.x * p.x + p.y * p.y + p.z * p.z;
      final len = math.sqrt(len2);
      if (len < 1e-6) continue;
      final unitY = (p.y / len).clamp(-1.0, 1.0);
      final unitZ = (p.z / len).clamp(-1.0, 1.0);

      final depthT = (unitZ + 1) / 2;
      final twinkle =
          0.88 + 0.12 * math.sin(frame.pulsePhase * (2.5 + 3 * h4) + h1 * 9);
      // High floor in every mood. Nearer motes are a little brighter;
      // nothing else is allowed to fade one out.
      final alpha =
          opacity *
          (0.92 + 0.08 * twinkle) *
          (0.78 + 0.22 * depthT) *
          fadeIn *
          _liftMask(unitY, drive.lift) *
          (1 + 0.25 * gust);
      if (alpha <= 0.02) continue;

      // +Y is up on screen. z > 0 is toward the camera.
      final at = Offset(center.dx + p.x * radius, center.dy - p.y * radius);
      final r = (1.2 + 1.55 * h2) * (0.68 + 0.36 * depthT) * (1 + 0.1 * gust);
      final a = alpha.clamp(0.0, 1.0);
      final gold = (mote ?? _defaultMote).withValues(alpha: a);
      final reach = r * 1.15;
      final variant = (h3 * _variants).floor().clamp(0, _variants - 1);
      final cell = variant * _spriteSide;
      final spin = (h4 - 0.5) * 0.5;
      final anchorX = cell + _spriteSide / 2;
      const anchorY = _spriteSide / 2;
      transforms.add(
        RSTransform.fromComponents(
          rotation: spin,
          scale: reach * 2 / _spriteSide,
          anchorX: anchorX,
          anchorY: anchorY,
          translateX: at.dx,
          translateY: at.dy,
        ),
      );
      rects.add(Rect.fromLTWH(cell, 0, _spriteSide, _spriteSide));
      colors.add(gold);
    }

    if (transforms.isEmpty) return;
    final sprite = _moteSprite();
    // Modulate tints the soft sprite with gold and keeps its alpha.
    // SrcOver here would stamp the color across the whole cell, which is
    // the square. The paint composites that tinted sprite onto the field.
    canvas.drawAtlas(
      sprite,
      transforms,
      rects,
      colors,
      BlendMode.modulate,
      null,
      Paint()..filterQuality = FilterQuality.medium,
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

  _V cross(_V o) => _V(y * o.z - z * o.y, z * o.x - x * o.z, x * o.y - y * o.x);
}

_V _onShell(double shell, double theta, double phi) {
  final s = math.sin(phi);
  return _V(
    shell * s * math.cos(theta),
    shell * math.cos(phi),
    shell * s * math.sin(theta),
  );
}

_V _axis(double a, double b, double c) {
  final v = _V(a * 2 - 1, b * 2 - 1, c * 2 - 1);
  if (v.len < 0.2) return const _V(0.2, 1, 0.15);
  return v;
}

/// Heading measured from straight up. [angle] is negative, so the tilt
/// stays toward screen-left and never flips across the vertical.
_V _windDir(double angle) => _V(math.sin(angle), math.cos(angle), 0);

/// How hard the fan pushes [p]. Full along the heading, gone once the
/// mote faces the other way.
double _fanStrength(_V p, _V wind) {
  final len = p.len;
  if (len < 1e-6) return 0;
  final along = (p.x * wind.x + p.y * wind.y + p.z * wind.z) / len;
  final t = ((along - 0.15) / 0.7).clamp(0.0, 1.0);
  return t * t * (3 - 2 * t);
}

_V _rotate(_V v, _V axis, double ang) {
  final l = axis.len;
  if (l < 1e-8 || ang == 0) return v;
  final k = axis * (1 / l);
  final c = math.cos(ang);
  final s = math.sin(ang);
  final dot = v.x * k.x + v.y * k.y + v.z * k.z;
  final crossed = k.cross(v);
  return v * c + crossed * s + k * (dot * (1 - c));
}

/// Shift height by [distance] and wrap past the top back to the bottom.
_V _lift(_V p, double distance) {
  if (distance == 0) return p;
  final len = p.len;
  if (len < 1e-6) return p;
  final unitY = _wrapUnit((p.y / len).clamp(-1.0, 1.0) + distance);
  final horiz = math.sqrt(math.max(0.0, 1 - unitY * unitY));
  final hlen = math.sqrt(p.x * p.x + p.z * p.z);
  if (hlen < 1e-6) return _V(horiz * len, unitY * len, 0);
  final scale = horiz * len / hlen;
  return _V(p.x * scale, unitY * len, p.z * scale);
}

/// Keep [p] on or above [floorY]. A mote that would pass under the pot
/// rides the pot's bottom edge instead, keeping its horizontal heading.
_V _abovePot(_V p, double floorY) {
  if (p.y >= floorY) return p;
  final len = p.len;
  final horiz = math.sqrt(math.max(0.0, len * len - floorY * floorY));
  final hlen = math.sqrt(p.x * p.x + p.z * p.z);
  if (hlen < 1e-6) return _V(horiz, floorY, 0);
  final scale = horiz / hlen;
  return _V(p.x * scale, floorY, p.z * scale);
}

double _wrapUnit(double v) {
  const span = 2.0;
  var w = (v + 1) % span;
  if (w < 0) w += span;
  return w - 1;
}

/// 0 at the bottom (just wrapped in) and at the top (about to leave),
/// 1 through the middle. [lift] blends the mask off when recirculation
/// is not the current wind.
double _liftMask(double unitY, double lift) {
  if (lift <= 0) return 1;
  final appear = _smoothstep(-1.0, -0.35, unitY);
  final vanish = 1 - _smoothstep(0.4, 0.95, unitY);
  return 1 - lift * (1 - appear * vanish);
}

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
