import 'dart:ui';

/// Where the tree sits inside `assets/brand/tree_mark.png` (a 1024 square,
/// tree + pot, no ring), as fractions of the asset side. Measured from the
/// PNG's alpha by `inv brand-tree.explore`; painters use these to place
/// particles around the canopy rather than around the whole box.
abstract final class MarkGeometry {
  /// Asset path inside the `kodama_core` package.
  static const asset = 'assets/brand/tree_mark.png';
  static const goldAsset = 'assets/brand/tree_mark_gold.png';
  static const package = 'kodama_core';

  /// Ink bounding box of tree + pot.
  static const inkLeft = 68 / 1024;
  static const inkTop = 158 / 1024;
  static const inkRight = 955 / 1024;
  static const inkBottom = 939 / 1024;

  /// Top of the pot rim — everything above is trunk and foliage.
  static const potTop = 828 / 1024;

  /// Foliage occupies the upper part of the tree; the trunk below it is
  /// bare, so leaves should not spawn there.
  static const canopyBottom = 600 / 1024;

  /// Centre and radius of the invisible sphere the stardust lives in.
  /// The centre is the ink box of the whole tree, so the silhouette splits
  /// the near and far halves of an orbit. The radius sits outside the foliage.
  static const sphereCenter = Offset(0.50, 0.536);
  static const sphereRadius = 0.58;

  /// Lowest mote height in sphere-radius units, +Y up. Matches
  /// [sphereCenter] at y 0.536 against [inkBottom]: at this line the mote
  /// sits on the bottom of the pot.
  static const dustFloor = (0.536 - inkBottom) / sphereRadius;

  /// Lock and session draw the tree at this size so unlock does not
  /// resize the object you are sitting with.
  static const markSize = 180.0;

  /// Where the tree ends up when the asset is drawn `BoxFit.contain` into
  /// [size]: a square of side `min(w, h)`, centred.
  static Rect assetRect(Size size) {
    final side = size.shortestSide;
    return Rect.fromCenter(
      center: size.center(Offset.zero),
      width: side,
      height: side,
    );
  }

  static Rect canopyRect(Size size) {
    final a = assetRect(size);
    return Rect.fromLTRB(
      a.left + a.width * inkLeft,
      a.top + a.height * inkTop,
      a.left + a.width * inkRight,
      a.top + a.height * canopyBottom,
    );
  }
}
