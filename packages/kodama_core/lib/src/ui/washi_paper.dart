import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

export 'ink/paper_grain.dart';

/// Marks a subtree that already has a washi sheet behind it, so nested
/// [WashiPaper] widgets can skip a second GPU draw.
class WashiPaperScope extends InheritedWidget {
  const WashiPaperScope({super.key, required super.child});

  @override
  bool updateShouldNotify(covariant WashiPaperScope oldWidget) => false;
}

/// Full-bleed dark washi. The fragment shader is rasterised once per
/// logical size / DPR into a [ui.Image] and then blitted — Impeller has
/// no picture cache, so drawing the shader every composite would re-run
/// it per pixel per frame. Falls back to flat [KodamaColors.background]
/// while the program loads or if it fails (widget tests, missing asset).
///
/// Nested copies under an existing [WashiPaperScope] collapse to nothing
/// so lock screen, onboarding scaffold and the session shell can each
/// ask for paper without stacking two sheets.
class WashiPaper extends StatelessWidget {
  const WashiPaper({
    super.key,
    this.color = KodamaColors.background,
    this.style = defaultStyle,
  });

  final Color color;
  final WashiStyle style;

  static const assetKey = 'packages/kodama_core/shaders/washi.frag';

  /// Flip to compare sheets on the device.
  static const defaultStyle = WashiStyle.felt;

  /// Bake resolution cap. The sheet is soft; 3× buys nothing visible.
  static const maxBakeDpr = 2.0;

  @override
  Widget build(BuildContext context) {
    if (context.findAncestorWidgetOfExactType<WashiPaperScope>() != null) {
      return const SizedBox.shrink();
    }
    return WashiPaperScope(
      child: _WashiPaperSurface(color: color, style: style),
    );
  }
}

/// Which sheet the shader lays down.
enum WashiStyle {
  /// Warped mottle with drifting smoke-like pools.
  smoke,

  /// Fine, even cotton grain — a handmade sheet seen up close.
  felt,
}

class _WashiPaperSurface extends StatefulWidget {
  const _WashiPaperSurface({required this.color, required this.style});

  final Color color;
  final WashiStyle style;

  @override
  State<_WashiPaperSurface> createState() => _WashiPaperSurfaceState();
}

class _WashiPaperSurfaceState extends State<_WashiPaperSurface> {
  static ui.FragmentProgram? _program;
  static Future<ui.FragmentProgram?>? _loading;

  ui.FragmentShader? _shader;

  @override
  void initState() {
    super.initState();
    final existing = _program;
    if (existing != null) {
      _shader = existing.fragmentShader();
      return;
    }
    _ensureProgram();
  }

  Future<void> _ensureProgram() async {
    _loading ??= _load();
    final program = await _loading;
    if (!mounted || program == null) return;
    _adopt(program);
  }

  Future<ui.FragmentProgram?> _load() async {
    // Apps see the shader under the package prefix; the package's own
    // tests see it bare.
    for (final key in [WashiPaper.assetKey, 'shaders/washi.frag']) {
      try {
        final program = await ui.FragmentProgram.fromAsset(key);
        _program = program;
        return program;
      } catch (_) {
        continue;
      }
    }
    _loading = null;
    return null;
  }

  void _adopt(ui.FragmentProgram program) {
    _shader?.dispose();
    setState(() => _shader = program.fragmentShader());
  }

  @override
  void dispose() {
    _shader?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final dpr = MediaQuery.maybeDevicePixelRatioOf(context) ?? 1.0;
    return RepaintBoundary(
      child: LayoutBuilder(
        builder: (context, constraints) {
          final size = constraints.biggest;
          final image = _BakeCache.obtain(
            size: size,
            dpr: dpr,
            color: widget.color,
            style: widget.style,
            shader: _shader,
          );
          return CustomPaint(
            painter: _WashiPainter(image: image, color: widget.color),
            child: const SizedBox.expand(),
          );
        },
      ),
    );
  }
}

class _BakeKey {
  const _BakeKey(
    this.w,
    this.h,
    this.pixelW,
    this.pixelH,
    this.colorValue,
    this.style,
  );

  final int w;
  final int h;
  final int pixelW;
  final int pixelH;
  final int colorValue;
  final WashiStyle style;

  @override
  bool operator ==(Object other) =>
      other is _BakeKey &&
      other.w == w &&
      other.h == h &&
      other.pixelW == pixelW &&
      other.pixelH == pixelH &&
      other.colorValue == colorValue &&
      other.style == style;

  @override
  int get hashCode => Object.hash(w, h, pixelW, pixelH, colorValue, style);
}

class _BakeCache {
  static const _maxEntries = 3;
  static const _recipe = 6;
  static int _loadedRecipe = 0;
  static final _images = <_BakeKey, ui.Image>{};
  static final _order = <_BakeKey>[];

  static ui.Image? obtain({
    required Size size,
    required double dpr,
    required Color color,
    required WashiStyle style,
    required ui.FragmentShader? shader,
  }) {
    if (shader == null || size.isEmpty || !size.isFinite) return null;
    if (_loadedRecipe != _recipe) {
      for (final image in _images.values) {
        image.dispose();
      }
      _images.clear();
      _order.clear();
      _loadedRecipe = _recipe;
    }
    final scale = math.min(dpr, WashiPaper.maxBakeDpr);
    final logicalW = size.width.round().clamp(1, 4096);
    final logicalH = size.height.round().clamp(1, 4096);
    final pixelW = (logicalW * scale).round().clamp(1, 4096);
    final pixelH = (logicalH * scale).round().clamp(1, 4096);
    final key = _BakeKey(
      logicalW,
      logicalH,
      pixelW,
      pixelH,
      color.toARGB32(),
      style,
    );
    final cached = _images[key];
    if (cached != null) return cached;
    try {
      final recorder = ui.PictureRecorder();
      final canvas = Canvas(recorder);
      // Picture.toImageSync does not scale: a logical-size draw into a 2×
      // image occupies one quadrant (bottom-left on Metal). Scale the
      // canvas so the sheet fills the texture; uniforms stay logical so
      // FlutterFragCoord matches the live-shader look.
      canvas.scale(scale);
      shader.setFloat(0, logicalW.toDouble());
      shader.setFloat(1, logicalH.toDouble());
      shader.setFloat(2, 0);
      shader.setFloat(3, 0);
      shader.setFloat(4, color.r);
      shader.setFloat(5, color.g);
      shader.setFloat(6, color.b);
      shader.setFloat(7, 1);
      shader.setFloat(8, style == WashiStyle.felt ? 1 : 0);
      shader.setFloat(9, 0);
      shader.setFloat(10, 0);
      shader.setFloat(11, 0);
      canvas.drawRect(
        Rect.fromLTWH(0, 0, logicalW.toDouble(), logicalH.toDouble()),
        Paint()..shader = shader,
      );
      final picture = recorder.endRecording();
      final image = picture.toImageSync(pixelW, pixelH);
      picture.dispose();
      _put(key, image);
      return image;
    } catch (_) {
      return null;
    }
  }

  static void _put(_BakeKey key, ui.Image image) {
    final existing = _images[key];
    if (existing != null && existing != image) existing.dispose();
    _images[key] = image;
    _order.remove(key);
    _order.add(key);
    while (_order.length > _maxEntries) {
      final evicted = _order.removeAt(0);
      _images.remove(evicted)?.dispose();
    }
  }
}

class _WashiPainter extends CustomPainter {
  _WashiPainter({required this.image, required this.color});

  final ui.Image? image;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.isEmpty) return;
    final image = this.image;
    if (image == null) {
      canvas.drawRect(Offset.zero & size, Paint()..color = color);
      return;
    }
    canvas.drawImageRect(
      image,
      Rect.fromLTWH(0, 0, image.width.toDouble(), image.height.toDouble()),
      Offset.zero & size,
      Paint()..filterQuality = FilterQuality.low,
    );
  }

  @override
  bool shouldRepaint(covariant _WashiPainter oldDelegate) =>
      oldDelegate.image != image || oldDelegate.color != color;
}
