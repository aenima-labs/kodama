import 'package:flutter/material.dart';
import 'package:gpt_markdown/gpt_markdown.dart';

import '../context_ext.dart';

/// Themed markdown renderer for the Aenima Labs design system.
///
/// Wraps `gpt_markdown` (a maintained, actively-developed replacement for the
/// discontinued `flutter_markdown`) and styles it from the brand's semantic
/// color/typography tokens, so compiled-memorome/LLM-authored content matches the rest of
/// the app instead of using default Material styling.
///
/// ```dart
/// AMarkdown(data: fileContent)
/// ```
class AMarkdown extends StatelessWidget {
  const AMarkdown({
    super.key,
    required this.data,
    this.onLinkTap,
  });

  final String data;
  final void Function(String url, String title)? onLinkTap;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final text = context.aText;
    final brightness = Theme.of(context).brightness;

    return GptMarkdownTheme(
      gptThemeData: GptMarkdownThemeData(
        brightness: brightness,
        h1: text.headlineSmall?.copyWith(color: colors.textPrimary),
        h2: text.titleLarge?.copyWith(color: colors.textPrimary),
        h3: text.titleMedium?.copyWith(color: colors.textPrimary),
        h4: text.titleSmall?.copyWith(color: colors.textPrimary),
        h5: text.labelLarge?.copyWith(color: colors.textPrimary),
        h6: text.labelMedium?.copyWith(color: colors.textSecondary),
        linkColor: colors.accent,
        linkHoverColor: colors.accentMuted,
        highlightColor: colors.highlight.withValues(alpha: 0.25),
        hrLineColor: colors.separator,
      ),
      child: SelectionArea(
        child: GptMarkdown(
          data,
          style: text.bodyMedium?.copyWith(color: colors.textPrimary, height: 1.55),
          onLinkTap: onLinkTap,
        ),
      ),
    );
  }
}
