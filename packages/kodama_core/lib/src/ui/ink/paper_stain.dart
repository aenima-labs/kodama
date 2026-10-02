import 'dart:ui' as ui;

import 'package:flutter/widgets.dart';

/// Photographed cold-press paper: ambientCG "Paper001" colour map
/// (https://ambientcg.com/view?id=Paper001), CC0. 4096×2402 and seamless,
/// so it repeats across any screen instead of being stretched.
abstract final class PaperTexture {
  static const asset = 'assets/brand/paper/paper_cold_press.jpg';
  static const package = 'kodama_core';
  static const source = 'https://ambientcg.com/view?id=Paper001';

  /// Logical px per texture pixel: 1:1 device pixels on a 2× screen.
  static const scale = 0.5;

  /// Rec. 709 luminance of the file, 0..255: mean and standard deviation.
  static const meanLuma = 243.6;
  static const spreadLuma = 3.2;

  static AssetImage get image => const AssetImage(asset, package: package);
}

/// Recolours the paper into any palette colour, so the ground and the
/// marks on it are all the same sheet: only the colour changes, the tooth
/// runs straight through.
abstract final class PaperStain {
  /// Grain on the ground, in 0..255 levels of luminance. The same absolute
  /// swing reads on parchment and on forest-deep; a relative one vanishes
  /// on a dark ground.
  static const groundLevels = 3.5;

  /// Grain on ink. Stronger than the ground so gold reads as leaf and dark
  /// ink shows the tooth through it, as brushed ink does.
  static const inkLevels = 9.0;

  /// `colour + gain * (luma - mean)` per channel, where the gain turns the
  /// paper's own spread into [levels].
  static ColorFilter tint(Color colour, {required double levels}) {
    final gain = levels / PaperTexture.spreadLuma;
    List<double> row(double c) => [
      0.2126 * gain,
      0.7152 * gain,
      0.0722 * gain,
      0,
      c * 255 - gain * PaperTexture.meanLuma,
    ];

    return ColorFilter.matrix(<double>[
      ...row(colour.r),
      ...row(colour.g),
      ...row(colour.b),
      0, 0, 0, 1, 0, //
    ]);
  }

  /// Paint that fills any shape with the paper [texture] in [colour].
  /// [placement] maps texture pixels to the canvas's current coordinates;
  /// paint the ground with the same placement and the tooth lines up.
  static Paint paint({
    required ui.Image texture,
    required Matrix4 placement,
    required Color colour,
    required double levels,
  }) {
    return Paint()
      ..isAntiAlias = true
      ..shader = ImageShader(
        texture,
        TileMode.repeated,
        TileMode.repeated,
        placement.storage,
        filterQuality: FilterQuality.medium,
      )
      ..colorFilter = tint(colour, levels: levels);
  }
}
