import 'dart:math' as math;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import 'ink/ink_brush.dart';
import 'paper_theme.dart';

/// The page rail's marker, one horizontal gold dab under the current tab.
///
/// The donor rail paints this at full [width] and slides it with the icons,
/// clipping whatever still sits past the screen edge. [revealed] is an
/// optional shorter length, measured from the right, for a caller that
/// wants both caps inside a narrow strip instead of that clip.
///
/// Lay it out [width] × [height], right-aligned under the tab.
class PaneIndicator extends StatefulWidget {
  const PaneIndicator({
    super.key,
    this.width = 56,
    this.height = 48,
    this.revealed,
    this.colour,
    this.seed = 11,
  });

  final double width;
  final double height;

  /// Visible width from the right. Null shows the whole dab.
  final double? revealed;
  /// Dab color. Defaults to the paper's ring gold.
  final Color? colour;

  /// Fixes the brush's wobble so the dab does not change between frames.
  final int seed;

  /// How much of the dab stays visible when the rail is collapsed.
  /// The whole shortened stroke sits inside this strip.
  static const double peek = 20;

  @override
  State<PaneIndicator> createState() => _PaneIndicatorState();
}

class _PaneIndicatorState extends State<PaneIndicator> with PaperTextureState {
  final _key = GlobalKey();

  @override
  Widget build(BuildContext context) {
    final texture = paperTexture;
    return CustomPaint(
      key: _key,
      size: Size(widget.width, widget.height),
      painter: _IndicatorPainter(
        revealed: widget.revealed,
        colour: widget.colour ?? PaperPalette.of(context).ring,
        seed: widget.seed,
        paper: texture == null ? null : PaperInk.at(texture, _key),
      ),
    );
  }
}

/// The panel behind an open rail, cut from the same sheet as the page so
/// it reads as the page's own margin rather than a flat band laid over
/// the tooth. Transparent at the left edge, [opacity] from [fade] (a
/// fraction of the width) onward.
class PaperRailFade extends StatefulWidget {
  const PaperRailFade({
    super.key,
    required this.colour,
    required this.fade,
    this.opacity = 0.92,
  });

  final Color colour;
  final double fade;
  final double opacity;

  @override
  State<PaperRailFade> createState() => _PaperRailFadeState();
}

class _PaperRailFadeState extends State<PaperRailFade> with PaperTextureState {
  @override
  Widget build(BuildContext context) {
    final solid = PaintMask.coverage(widget.opacity);
    return ShaderMask(
      blendMode: BlendMode.dstIn,
      shaderCallback: (rect) => LinearGradient(
        stops: [0, widget.fade, 1],
        colors: [Colors.transparent, solid, solid],
      ).createShader(rect),
      child: PaperGround(colour: widget.colour, texture: paperTexture),
    );
  }
}

class _IndicatorPainter extends CustomPainter {
  _IndicatorPainter({
    required this.revealed,
    required this.colour,
    required this.seed,
    required this.paper,
  });

  final double? revealed;
  final Color colour;
  final int seed;
  final PaperInk? paper;

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final mid = size.height / 2;
    const edge = 3.0;
    const belly = 42.0;
    // Rise over run. Positive lifts the right end.
    const tilt = 0.2;
    final shown = (revealed ?? w).clamp(0.0, w);
    final x1 = w - edge;
    final span = math.max(12.0, shown - edge * 2);
    final x0 = math.max(edge, x1 - span);
    final dx = x1 - x0;
    final rise = dx * tilt;
    // Right cap stays, and sits higher than the left. Both caps stay
    // inside the visible strip, so the paint is never sliced.
    final start = Offset(x0, mid + rise / 2);
    final end = Offset(x1, mid - rise / 2);
    final along = end - start;
    final len = along.distance;
    if (len < 1) return;
    final normal = Offset(-along.dy / len, along.dx / len);

    InkBrush.stroke(
      canvas: canvas,
      color: colour,
      seed: seed,
      until: 1,
      maxWidth: belly,
      sampleCount: 40,
      bristleCount: 6,
      widthAt: (t) => belly * (0.9 + 0.1 * math.sin(math.pi * t)),
      positionAt: (t, lateral) => start + along * t + normal * lateral,
      fill: paper?.paint(colour),
    );
  }

  @override
  bool shouldRepaint(covariant _IndicatorPainter oldDelegate) =>
      oldDelegate.revealed != revealed ||
      oldDelegate.colour != colour ||
      oldDelegate.seed != seed ||
      oldDelegate.paper?.texture != paper?.texture;
}
