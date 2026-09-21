import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/widgets.dart';

/// A baked ink texture and where to stamp it.
class InkTexture {
  const InkTexture({
    required this.image,
    required this.bounds,
    required this.rotation,
  });

  final ui.Image image;

  /// Logical rect the image covers; also the saveLayer bounds.
  final Rect bounds;

  /// Radians about [bounds].center — puts the texture's plant on the lap's.
  final double rotation;
}

/// Bakes [InkTexture]s for ensō rings and keeps a few around. The fragment
/// program loads once; until it does (or if it never does, as in widget
/// tests) callers get null and paint flat ink.
abstract final class StrokeTextures {
  static const assetKey = 'packages/kodama_core/shaders/stroke_texture.frag';
  static const maxBakeDpr = 2.0;
  static const _maxEntries = 6;
  static const _recipe = 4;

  static ui.FragmentProgram? _program;
  static Future<void>? _loading;
  static bool _failed = false;

  static final _images = <_Key, ui.Image>{};
  static final _order = <_Key>[];

  static void warmUp() {
    if (_program != null || _failed) return;
    _loading ??= _load();
  }

  static Future<void> _load() async {
    // Apps see the shader under the package prefix; the package's own
    // tests see it bare.
    for (final key in [assetKey, 'shaders/stroke_texture.frag']) {
      try {
        _program = await ui.FragmentProgram.fromAsset(key);
        return;
      } catch (_) {
        continue;
      }
    }
    _failed = true;
  }

  static double _devicePixelRatio() {
    final view = WidgetsBinding.instance.platformDispatcher.implicitView;
    return view?.devicePixelRatio ?? 2.0;
  }

  /// Texture for a ring of [radius] and belly [width] around [center].
  static InkTexture? enso({
    required Offset center,
    required double radius,
    required double width,
    required double arc,
    required double startAngle,
    double mottle = 0.35,
    int seed = 0,
  }) {
    warmUp();
    final program = _program;
    if (program == null || radius <= 0 || width <= 0) return null;

    final half = radius + width * 2.4;
    final side = (half * 2).ceil().clamp(2, 4096);
    final bounds = Rect.fromCenter(
      center: center,
      width: side.toDouble(),
      height: side.toDouble(),
    );
    final scale = math.min(_devicePixelRatio(), maxBakeDpr);
    final pixel = (side * scale).round().clamp(2, 4096);
    final key = _Key(
      side: side,
      pixel: pixel,
      radius: radius.round(),
      width: (width * 2).round(),
      arc: (arc * 10).round(),
      mottle: (mottle * 10).round(),
      seed: seed,
      recipe: _recipe,
    );
    var image = _images[key];
    if (image == null) {
      image = _bake(program, key, scale);
      if (image == null) return null;
      _put(key, image);
    }
    return InkTexture(image: image, bounds: bounds, rotation: startAngle);
  }

  static ui.Image? _bake(ui.FragmentProgram program, _Key key, double scale) {
    try {
      final shader = program.fragmentShader();
      final side = key.side.toDouble();
      shader.setFloat(0, side);
      shader.setFloat(1, side);
      shader.setFloat(2, side / 2);
      shader.setFloat(3, side / 2);
      shader.setFloat(4, key.radius.toDouble());
      shader.setFloat(5, key.width / 2);
      shader.setFloat(6, key.arc / 10);
      shader.setFloat(7, key.mottle / 10);
      shader.setFloat(8, key.seed.toDouble());
      shader.setFloat(9, 0);
      shader.setFloat(10, 0);
      shader.setFloat(11, 0);
      final recorder = ui.PictureRecorder();
      final canvas = Canvas(recorder)..scale(scale);
      canvas.drawRect(
        Rect.fromLTWH(0, 0, side, side),
        Paint()..shader = shader,
      );
      final picture = recorder.endRecording();
      final image = picture.toImageSync(key.pixel, key.pixel);
      picture.dispose();
      shader.dispose();
      return image;
    } catch (_) {
      return null;
    }
  }

  static void _put(_Key key, ui.Image image) {
    _images[key] = image;
    _order
      ..remove(key)
      ..add(key);
    while (_order.length > _maxEntries) {
      _images.remove(_order.removeAt(0))?.dispose();
    }
  }
}

class _Key {
  const _Key({
    required this.side,
    required this.pixel,
    required this.radius,
    required this.width,
    required this.arc,
    required this.mottle,
    required this.seed,
    required this.recipe,
  });

  final int side;
  final int pixel;
  final int radius;
  final int width;
  final int arc;
  final int mottle;
  final int seed;
  final int recipe;

  @override
  bool operator ==(Object other) =>
      other is _Key &&
      other.side == side &&
      other.pixel == pixel &&
      other.radius == radius &&
      other.width == width &&
      other.arc == arc &&
      other.mottle == mottle &&
      other.seed == seed &&
      other.recipe == recipe;

  @override
  int get hashCode =>
      Object.hash(side, pixel, radius, width, arc, mottle, seed, recipe);
}
