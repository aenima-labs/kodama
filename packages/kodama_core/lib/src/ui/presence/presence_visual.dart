import 'package:flutter/material.dart';

import 'presence_clock.dart';
import 'presence_mood.dart';
import 'styles/echo_bars.dart';
import 'styles/echo_rings.dart';
import 'styles/glyph_rain.dart';
import 'styles/leaf_fall.dart';
import 'styles/sumi_ink.dart';
import 'styles/whirlwind.dart';

/// The available presence animations. All of them read the same drive, so
/// switching between them changes the vocabulary without changing what the
/// screen is saying.
enum PresenceStyle {
  glyphRain('Glyph rain', 'Falling kana and forest kanji'),
  leafFall('Leaf & ember fall', 'Tumbling leaves, embers rising through'),
  sumiInk('Sumi-e ink bloom', 'A wet brush blot that breathes'),
  echoBars('Carved echo bars', 'An inscription that answers the voice'),
  echoRings('Echo rings', 'Concentric 木霊 echoes from a core'),
  whirlwind('Whirlwind', 'The original gusts, kept for comparison');

  const PresenceStyle(this.label, this.blurb);

  /// Shown in the gallery.
  final String label;
  final String blurb;

  static const fallback = PresenceStyle.glyphRain;

  /// Resolves a persisted [name] back to a style, falling back when the
  /// stored value predates a rename or a deletion.
  static PresenceStyle fromName(String? name) => values.firstWhere(
        (style) => style.name == name,
        orElse: () => fallback,
      );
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

  CustomPainter _painterFor(PresenceFrame frame) => switch (style) {
        PresenceStyle.glyphRain => GlyphRainPainter(frame),
        PresenceStyle.leafFall => LeafFallPainter(frame),
        PresenceStyle.sumiInk => SumiInkPainter(frame),
        PresenceStyle.echoBars => EchoBarsPainter(frame),
        PresenceStyle.echoRings => EchoRingsPainter(frame),
        PresenceStyle.whirlwind => WhirlwindPainter(frame),
      };

  @override
  Widget build(BuildContext context) {
    return PresenceClock(
      mood: mood,
      amplitude: amplitude,
      errorTint: errorTint,
      builder: (context, frame) {
        final Widget canvas = RepaintBoundary(
          child: SizedBox.expand(
            child: CustomPaint(painter: _painterFor(frame)),
          ),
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
