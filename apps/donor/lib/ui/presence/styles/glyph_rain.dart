import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../presence_clock.dart';

/// Columns of falling glyphs — the Matrix mechanic reinterpreted into the
/// Kodama register.
///
/// The original film's rain was half-width katakana, and Kodama is 木霊, a
/// spirit in an old tree, so the alphabet below is kana plus forest kanji.
/// What keeps it out of the "neon / futurism" the design system forbids is
/// everything else: parchment-to-moss ink on forest-deep, and a leaf-fall
/// travel speed rather than a streak.
///
/// Mood is legible from the columns alone — speaking cascades, thinking
/// freezes the fall and re-rolls glyphs in place, listening drifts upward.
const _glyphs = [
  'ア', 'イ', 'ウ', 'エ', 'オ', 'カ', 'キ', 'ク', 'ケ', 'コ', //
  'サ', 'シ', 'ス', 'セ', 'ソ', 'タ', 'チ', 'ツ', 'テ', 'ト', //
  'ナ', 'ニ', 'ヌ', 'ネ', 'ハ', 'ヒ', 'フ', 'ヘ', 'ホ', 'マ', //
  'ミ', 'ム', 'メ', 'モ', 'ヤ', 'ユ', 'ヨ', 'ラ', 'リ', 'ル', //
  'レ', 'ロ', 'ワ', 'ヲ', 'ン', //
  '木', '森', '林', '霊', '声', '記', '憶', '風', '雨', '音', '心', '影',
];

/// Distinct alpha steps a glyph is rendered at. Every step is a separately
/// laid-out paragraph, so this trades a little banding in the trail for a
/// cache that stays small.
const _alphaSteps = 12;

class GlyphRainPainter extends CustomPainter {
  GlyphRainPainter(this.frame);

  final PresenceFrame frame;

  @override
  void paint(Canvas canvas, Size size) {
    final drive = frame.drive;
    if (drive.presence <= 0.01 || size.isEmpty) return;

    final cell = (size.shortestSide / 19).clamp(15.0, 28.0);
    final fontSize = cell * 0.82;
    final columns = math.max(1, (size.width / cell).floor());
    final rows = (size.height / cell).ceil() + 2;
    // Center the grid so the outer margin is even on both sides.
    final xOffset = (size.width - columns * cell) / 2 + cell / 2;

    // Quantized so the ramp only rebuilds a handful of times across a mood
    // cross-fade instead of on every frame.
    final warmth = (drive.warmth * 5).round() / 5;
    final tones = <Color>[
      drive.ink(0.05 + 0.3 * warmth),
      drive.ink(0.4 + 0.3 * warmth),
      drive.ink(0.7 + 0.3 * warmth),
    ];

    // How many columns are running at all. A dormant screen shows one or
    // two; a speaking one runs nearly all of them.
    final density = 0.2 + 0.8 * drive.presence;
    // Falling reverses the trail so it always streams behind the head.
    final trailSign = drive.flow > 0 ? -1 : 1;
    final descent = -frame.flowPhase;
    final voiceLift = 0.72 + 0.4 * drive.voice;

    for (var i = 0; i < columns; i++) {
      if (presenceHash(i, 7) > density) continue;

      final speed = 0.55 + presenceHash(i) * 0.95;
      final trail =
          2 + (presenceHash(i, 2) * 11 * (0.45 + 0.55 * drive.presence)).round();
      final cycle = rows + trail;
      final head =
          (descent * speed * rows + presenceHash(i, 1) * cycle) % cycle;

      final jitter = drive.turbulence *
          cell *
          0.22 *
          math.sin(frame.time * 5.5 + i * 1.7);
      final x = xOffset + i * cell + jitter;

      for (var j = 0; j <= trail; j++) {
        final row = head - j * trailSign;
        if (row < -1 || row > rows) continue;

        final fade = j == 0 ? 1.0 : math.pow(1 - j / (trail + 1), 1.6).toDouble();
        final alpha = (drive.presence * fade * voiceLift).clamp(0.0, 1.0);
        final bucket = (alpha * _alphaSteps).ceil() - 1;
        if (bucket < 0) continue;

        final rowIndex = row.floor();
        // Each cell keeps its glyph as a head passes over it, and re-rolls
        // on churn ticks — so thinking (high mutation, no travel) reads as
        // the same column scrambling in place.
        final churn = (frame.churnPhase + presenceHash(i, rowIndex) * 4).floor();
        final glyph = (presenceHash(i, rowIndex, churn) * _glyphs.length)
            .floor()
            .clamp(0, _glyphs.length - 1);
        final tone = j == 0
            ? 2
            : j < 3
                ? 1
                : 0;

        final paragraph = _GlyphCache.get(
          glyph: glyph,
          tone: tone,
          alphaBucket: bucket,
          fontSize: fontSize,
          width: cell,
          tones: tones,
        );
        canvas.drawParagraph(paragraph, Offset(x - cell / 2, row * cell));
      }
    }
  }

  @override
  bool shouldRepaint(covariant GlyphRainPainter oldDelegate) => true;
}

/// Laid-out glyphs, kept across frames.
///
/// Re-running `TextPainter` for a few hundred glyphs every frame is far too
/// slow, but a glyph only ever appears in one of a small number of
/// tone/alpha combinations, so each combination is laid out once and reused.
/// The whole cache is dropped whenever the ink ramp or the cell size moves.
class _GlyphCache {
  static final Map<int, ui.Paragraph> _paragraphs = {};
  static double _fontSize = -1;
  static double _width = -1;
  static List<Color> _tones = const [];

  /// Above this the cache is dropped wholesale — cheaper and simpler than
  /// tracking use order, and it only ever trips after a long mood drift.
  static const _maxEntries = 1600;

  static ui.Paragraph get({
    required int glyph,
    required int tone,
    required int alphaBucket,
    required double fontSize,
    required double width,
    required List<Color> tones,
  }) {
    if (fontSize != _fontSize ||
        width != _width ||
        !listEquals(tones, _tones) ||
        _paragraphs.length > _maxEntries) {
      _paragraphs.clear();
      _fontSize = fontSize;
      _width = width;
      _tones = tones;
    }

    final key = (glyph * 8 + tone) * (_alphaSteps + 1) + alphaBucket;
    return _paragraphs.putIfAbsent(key, () {
      final color = tones[tone]
          .withValues(alpha: (alphaBucket + 1) / _alphaSteps);
      final builder = ui.ParagraphBuilder(
        ui.ParagraphStyle(textAlign: TextAlign.center, fontSize: fontSize),
      )
        ..pushStyle(ui.TextStyle(color: color, fontSize: fontSize, height: 1))
        ..addText(_glyphs[glyph]);
      return builder.build()..layout(ui.ParagraphConstraints(width: width));
    });
  }
}
