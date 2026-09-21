import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../presence/presence_clock.dart';
import 'mark_geometry.dart';

/// Motes of light drifting inside an invisible sphere around the canopy.
///
/// The tree itself never moves; the weather around it does. The mood is
/// read straight off the drive: `flow` is the wind's direction, `energy`
/// its strength, `turbulence` its gustiness, `mutation` how much the dust
/// swirls in place when nothing is travelling (thinking), `warmth` its
/// colour, `voice` how brightly it catches the light.
///
/// Pure function of the frame: every mote's home position comes from
/// [presenceHash], its travel from the integrated phases. Nothing is stored
/// between paints.
class StardustSpherePainter extends CustomPainter {
  StardustSpherePainter(this.frame, {this.opacity = 1});

  final PresenceFrame frame;

  /// 0..1. Lock screen fades the field in without hiding the tree.
  final double opacity;

  static const _motes = 36;
  static const _variants = 4;
  static const _spriteSide = 32.0;

  static ui.Image? _sprite;

  /// Four soft blobs in one strip. None is a round disc: each is a slight
  /// ellipse with the bright centre pulled off middle, so a mote reads as
  /// a fleck of gold rather than a coin.
  static ui.Image _moteSprite() {
    final cached = _sprite;
    if (cached != null) return cached;
    const side = 32;
    final recorder = ui.PictureRecorder();
    final canvas = Canvas(recorder);
    const shapes = <(double, double, double, double)>[
      (1.05, 0.78, -1.5, 0.5),
      (0.72, 1.12, 1.0, -1.2),
      (1.18, 0.7, 0.4, 1.6),
      (0.88, 0.92, -0.8, -0.6),
    ];
    for (var i = 0; i < shapes.length; i++) {
      final (sx, sy, ox, oy) = shapes[i];
      final origin = Offset(i * side + side / 2, side / 2);
      canvas.save();
      canvas.translate(origin.dx + ox, origin.dy + oy);
      canvas.scale(sx, sy);
      canvas.translate(-side / 2, -side / 2);
      final center = const Offset(side / 2, side / 2);
      canvas.drawCircle(
        center,
        side / 2,
        Paint()
          ..shader = ui.Gradient.radial(
            center,
            side / 2,
            const [
              Color(0xFFFFFFFF),
              Color(0xB3FFFFFF),
              Color(0x33FFFFFF),
              Color(0x00FFFFFF),
            ],
            const [0.0, 0.16, 0.48, 1.0],
          ),
      );
      canvas.restore();
    }
    final image = recorder.endRecording().toImageSync(side * shapes.length, side);
    _sprite = image;
    return image;
  }

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty || opacity <= 0.01) return;
    final drive = frame.drive;

    final asset = MarkGeometry.assetRect(size);
    final side = asset.width;
    final center = Offset(
      asset.left + side * MarkGeometry.sphereCenter.dx,
      asset.top + side * MarkGeometry.sphereCenter.dy,
    );
    final radius = side * MarkGeometry.sphereRadius;

    // A fixed field. Presence changes brightness, not how many motes
    // exist. [flowPhase] already contains energy and flow, so it must
    // not be multiplied by the current flow again — that replays the
    // whole journey faster every time the mood strengthens.
    final lean = math.sin(frame.time * 0.13) * (0.03 + 0.05 * drive.turbulence);
    final swirl = frame.churnPhase * 0.35;
    final gust = 0.35 + 0.65 * drive.turbulence;
    final transforms = <RSTransform>[];
    final shadowTransforms = <RSTransform>[];
    final rects = <Rect>[];
    final colors = <Color>[];
    final shadowColors = <Color>[];

    for (var k = 0; k < _motes; k++) {
      final h0 = presenceHash(k, 31);
      final h1 = presenceHash(k, 32);
      final h2 = presenceHash(k, 33);
      final h3 = presenceHash(k, 34);
      final h4 = presenceHash(k, 35);

      // Home on a shell just inside the sphere; a few sit deeper so the
      // cloud has a core.
      final shell = 0.55 + 0.45 * math.sqrt(h0);
      final theta = h1 * math.pi * 2 + swirl * (0.6 + 0.8 * h2);
      final phi = math.acos(2 * h2 - 1);
      var x = shell * math.sin(phi) * math.cos(theta);
      var y = shell * math.cos(phi);
      var z = shell * math.sin(phi) * math.sin(theta);

      // Gusts: per-mote wobble, stronger with turbulence.
      final wob = frame.time * (0.4 + 0.6 * h3) + h4 * math.pi * 2;
      x += math.sin(wob) * 0.06 * gust;
      y += math.cos(wob * 0.7) * 0.05 * gust;

      // Wind is the integrated phase, wrapped on the sphere's chord.
      // A small per-mote factor, not the current flow.
      final chord = math.sqrt(math.max(0.08, 1 - z * z));
      final along = -frame.flowPhase * (0.35 + 0.25 * h3);
      x = _wrap(x + lean * (0.4 + 0.6 * h4), chord);
      y = _wrap(y + along, chord);

      // Fade toward the sphere's skin so the wrap never pops.
      final rr = (x * x + y * y + z * z).clamp(0.0, 1.0);
      final skin = 1 - math.pow(rr, 3).toDouble();

      // Perspective: nearer (z > 0) is bigger and brighter.
      final depth = 0.6 + 0.4 * (z + 1) / 2;

      // Twinkle rides on pulsePhase so it quickens with energy and voice.
      final twinkle =
          0.55 + 0.45 * math.sin(frame.pulsePhase * (2.5 + 3 * h4) + h1 * 9);

      final alpha =
          opacity *
          (0.78 + 0.22 * drive.presence * twinkle) *
          skin *
          depth *
          (0.8 + 0.2 * h0);
      if (alpha <= 0.02) continue;

      final at = Offset(center.dx + x * radius, center.dy + y * radius);
      final r = (0.45 + 2.6 * h2) * (0.65 + 0.35 * depth);
      final a = alpha.clamp(0.0, 1.0);
      final gold = Color.lerp(KodamaColors.accent, KodamaColors.mark, 0.28)!
          .withValues(alpha: a);
      final reach = r * 1.45;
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
      shadowTransforms.add(
        RSTransform.fromComponents(
          rotation: spin,
          scale: reach * 2.4 / _spriteSide,
          anchorX: anchorX,
          anchorY: anchorY,
          translateX: at.dx + r * 0.85,
          translateY: at.dy + r * 1.05,
        ),
      );
      rects.add(Rect.fromLTWH(cell, 0, _spriteSide, _spriteSide));
      colors.add(gold);
      shadowColors.add(KodamaColors.background.withValues(alpha: a * 0.38));
    }

    if (transforms.isEmpty) return;
    final sprite = _moteSprite();
    canvas.drawAtlas(
      sprite,
      shadowTransforms,
      rects,
      shadowColors,
      BlendMode.modulate,
      null,
      Paint(),
    );
    canvas.drawAtlas(
      sprite,
      transforms,
      rects,
      colors,
      BlendMode.modulate,
      null,
      Paint(),
    );
  }

  /// Wrap [v] into `[-limit, limit]`.
  static double _wrap(double v, double limit) {
    final span = limit * 2;
    var w = (v + limit) % span;
    if (w < 0) w += span;
    return w - limit;
  }

  @override
  bool shouldRepaint(covariant StardustSpherePainter oldDelegate) => true;
}

/// Tree and stardust in one paint, dust last. A separate image widget
/// composites after [CustomPaint.foregroundPainter], which hid the motes
/// behind the silhouette.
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

  @override
  Widget build(BuildContext context) {
    return CustomPaint(
      size: Size.square(widget.size),
      painter: _TreeThenDustPainter(
        image: _treeAtSize(View.of(context).devicePixelRatio),
        frame: widget.frame,
        opacity: widget.opacity,
      ),
    );
  }
}

class _TreeThenDustPainter extends CustomPainter {
  _TreeThenDustPainter({
    required this.image,
    required this.frame,
    required this.opacity,
  });

  final ui.Image? image;
  final PresenceFrame frame;
  final double opacity;

  @override
  void paint(Canvas canvas, Size size) {
    final tree = image;
    if (tree != null) {
      canvas.drawImageRect(
        tree,
        Rect.fromLTWH(0, 0, tree.width.toDouble(), tree.height.toDouble()),
        Offset.zero & size,
        Paint()..filterQuality = FilterQuality.none,
      );
    }
    StardustSpherePainter(frame, opacity: opacity).paint(canvas, size);
  }

  @override
  bool shouldRepaint(covariant _TreeThenDustPainter oldDelegate) => true;
}
