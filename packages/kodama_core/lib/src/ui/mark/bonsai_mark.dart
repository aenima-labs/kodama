import 'package:flutter/material.dart';

import '../ink/ink_mark.dart';
import 'mark_geometry.dart';

/// Still bonsai silhouette. Listener uses the gold raster. Grain stays
/// off — it belongs on the icon washi, not on the pot. The ochre disc is
/// an icon-only lockup, not drawn here (it swallowed the stardust).
class BonsaiMark extends StatelessWidget {
  const BonsaiMark({super.key, required this.size, this.gold = false});

  final double size;

  /// Listener gold raster instead of parchment ink.
  final bool gold;

  @override
  Widget build(BuildContext context) {
    return InkMark(
      asset: gold ? MarkGeometry.goldAsset : MarkGeometry.asset,
      package: MarkGeometry.package,
      size: size,
    );
  }
}
