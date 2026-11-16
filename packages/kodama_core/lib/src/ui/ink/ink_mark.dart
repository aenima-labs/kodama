import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart' show PaintMask;
import 'package:flutter/material.dart';

import 'paper_grain.dart';

/// Optional paper-grain veil over a brand PNG. Off for the bonsai: the pot
/// is a large solid and the grain reads as a second colour.
class InkMark extends StatelessWidget {
  const InkMark({
    super.key,
    required this.asset,
    required this.size,
    this.fit = BoxFit.contain,
    this.alignment = Alignment.center,
    this.package,
    this.grain = false,
  });

  final String asset;

  /// Set when [asset] ships inside a package (e.g. `kodama_core`) rather
  /// than the host app's own bundle.
  final String? package;
  final double size;
  final BoxFit fit;
  final Alignment alignment;

  /// When true, a faint paper-grain veil modulates the ink. Off for the
  /// bonsai: the pot is a large solid and the grain reads as a second colour.
  final bool grain;

  static ui.Image? _grainTile;
  static bool _grainFailed = false;

  static ui.Image? _tile() {
    if (_grainTile != null || _grainFailed) return _grainTile;
    try {
      const s = 96;
      final recorder = ui.PictureRecorder();
      final canvas = Canvas(
        recorder,
        Rect.fromLTWH(0, 0, s.toDouble(), s.toDouble()),
      );
      for (var y = 0; y < s; y++) {
        for (var x = 0; x < s; x++) {
          final g =
              paperGrain(x * 0.41, y * 0.23) * 0.6 +
              paperGrain(x * 1.9 + 7, y * 1.7) * 0.4;
          final l = 0.86 + 0.14 * g;
          final v = (l * 255).round().clamp(0, 255);
          canvas.drawRect(
            Rect.fromLTWH(x.toDouble(), y.toDouble(), 1, 1),
            Paint()..color = PaintMask.greyByte(v),
          );
        }
      }
      _grainTile = recorder.endRecording().toImageSync(s, s);
    } catch (_) {
      _grainFailed = true;
    }
    return _grainTile;
  }

  @override
  Widget build(BuildContext context) {
    final image = Image.asset(
      asset,
      package: package,
      width: size,
      height: size,
      fit: fit,
      alignment: alignment,
      // Brand PNGs are 1024 squares drawn at 22–180 px: `medium` is
      // mipmapped, `high` is bicubic without mips and aliases when shrinking.
      filterQuality: FilterQuality.medium,
      errorBuilder: (context, error, stack) => const SizedBox.shrink(),
    );
    if (!grain) return image;
    final tile = _tile();
    if (tile == null) return image;
    return ShaderMask(
      blendMode: BlendMode.modulate,
      shaderCallback: (bounds) => ui.ImageShader(
        tile,
        TileMode.repeated,
        TileMode.repeated,
        Matrix4.identity().storage,
      ),
      child: image,
    );
  }
}
