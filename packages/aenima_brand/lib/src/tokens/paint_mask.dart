import 'dart:ui' show Color;

/// Colors that are never seen: coverage and luminance masks, alpha carriers
/// and sprite cores that a painter tints later (`BlendMode.modulate`,
/// `dstIn`, a color filter). They carry no brand identity, so they live here
/// with the other color definitions instead of as literals in painters.
abstract final class PaintMask {
  /// Fully inked: coverage drawn into a mask layer, or a sprite core.
  static const opaque = Color(0xFFFFFFFF);

  /// No coverage.
  static const clear = Color(0x00FFFFFF);

  static const _soft = Color(0x8CFFFFFF);
  static const _faint = Color(0x26FFFFFF);

  /// White falloff of a stardust mote, core to halo edge.
  static const spriteFalloff = [opaque, opaque, _soft, _faint, clear];

  /// Gray level [v] (0..1) as an opaque color, for drying and grain masks.
  static Color grey(double v) =>
      Color.from(alpha: 1, red: v, green: v, blue: v);

  /// Gray level [v] (0..255) as an opaque color.
  static Color greyByte(int v) => Color.fromARGB(255, v, v, v);

  /// A color whose only meaning is its [alpha], for `dstIn` masks and
  /// paints whose RGB is replaced by a shader.
  static Color coverage(double alpha) => Color.fromRGBO(0, 0, 0, alpha);
}
