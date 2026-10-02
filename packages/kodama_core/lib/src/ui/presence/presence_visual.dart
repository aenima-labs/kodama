import 'package:flutter/material.dart';

import '../mark/mark_geometry.dart';
import '../paper_theme.dart';
import '../mark/stardust_sphere_painter.dart';
import 'presence_clock.dart';
import 'presence_mood.dart';
import 'styles/echo_rings.dart';
import 'styles/ink_enso.dart';
import 'styles/leaf_fall.dart';
import 'styles/sumi_ink.dart';

/// The available presence animations. All of them read the same drive, so
/// switching between them changes the vocabulary without changing what the
/// screen is saying.
enum PresenceStyle {
  bonsaiStardust(
    'Bonsai & stardust',
    'The tree you unlocked, motes in a sphere around the canopy',
  ),
  inkEnso('Ink ensō', 'A living brush-ring, one gesture per state'),
  leafFall('Leaf & ember fall', 'Tumbling leaves, embers rising through'),
  sumiInk('Sumi-e ink bloom', 'A wet brush blot that breathes'),
  echoRings('Echo rings', 'Concentric 木霊 echoes from a core');

  const PresenceStyle(this.label, this.blurb);

  /// Shown in the gallery.
  final String label;
  final String blurb;

  static const fallback = PresenceStyle.bonsaiStardust;

  /// Resolves a persisted [name] back to a style, falling back when the
  /// stored value predates a rename or a deletion.
  static PresenceStyle fromName(String? name) =>
      values.firstWhere((style) => style.name == name, orElse: () => fallback);
}

/// The single living object the session screen revolves around. State is
/// carried entirely by motion — see [SessionMood] — with no text anywhere.
class PresenceVisual extends StatelessWidget {
  const PresenceVisual({
    super.key,
    required this.style,
    required this.mood,
    this.amplitude = 0,
    this.errorTint = false,
    this.holdProgress = 0,
  });

  final PresenceStyle style;
  final SessionMood mood;

  /// 0..1 live voice energy, from LiveKit's active-speaker level.
  final double amplitude;

  /// Swaps the ink ramp to terra for [SessionMood.error].
  final bool errorTint;

  /// 0..1 progress of the hold-to-end gesture. The formation fades and
  /// shrinks as the donor holds, so completing the hold *is* the action.
  final double holdProgress;

  CustomPainter _painterFor(PresenceFrame frame, PaperInk? paper) =>
      switch (style) {
        PresenceStyle.bonsaiStardust => StardustSpherePainter(frame),
        PresenceStyle.inkEnso => InkEnsoPainter(frame, paper: paper),
        PresenceStyle.leafFall => LeafFallPainter(frame),
        PresenceStyle.sumiInk => SumiInkPainter(frame),
        PresenceStyle.echoRings => EchoRingsPainter(frame),
      };

  @override
  Widget build(BuildContext context) {
    return PresenceClock(
      mood: mood,
      amplitude: amplitude,
      errorTint: errorTint,
      builder: (context, frame) {
        final Widget canvas = RepaintBoundary(
          child: style == PresenceStyle.bonsaiStardust
              ? _BonsaiStardust(frame: frame)
              : _StyleCanvas(painter: (paper) => _painterFor(frame, paper)),
        );
        if (holdProgress <= 0) return canvas;
        return Opacity(
          opacity: (1 - holdProgress * 0.7).clamp(0.0, 1.0),
          child: Transform.scale(scale: 1 - holdProgress * 0.15, child: canvas),
        );
      },
    );
  }
}

/// Full-bleed canvas for a style painter, handing it the paper under a
/// [PaperSheet] so ink can be cut from the same sheet as the ground.
class _StyleCanvas extends StatefulWidget {
  const _StyleCanvas({required this.painter});

  final CustomPainter Function(PaperInk? paper) painter;

  @override
  State<_StyleCanvas> createState() => _StyleCanvasState();
}

class _StyleCanvasState extends State<_StyleCanvas> {
  final _key = GlobalKey();

  @override
  Widget build(BuildContext context) {
    final paper = PaperSheet.maybeOf(context)?.inkFor(_key);
    return SizedBox.expand(
      key: _key,
      child: CustomPaint(painter: widget.painter(paper)),
    );
  }
}

class _BonsaiStardust extends StatelessWidget {
  const _BonsaiStardust({required this.frame});

  final PresenceFrame frame;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final maxSide = constraints.biggest.shortestSide;
        final side = MarkGeometry.markSize < maxSide
            ? MarkGeometry.markSize
            : maxSide;
        return Center(
          child: SizedBox(
            width: side,
            height: side,
            child: BonsaiStardust(frame: frame, size: side),
          ),
        );
      },
    );
  }
}
