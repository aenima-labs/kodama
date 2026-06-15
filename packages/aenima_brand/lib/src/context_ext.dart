import 'package:flutter/material.dart';

import 'tokens/aenima_colors.dart';
import 'tokens/aenima_effects.dart';

/// Convenience extensions on [BuildContext] for accessing Aenima design tokens.
///
/// ```dart
/// // Semantic color tokens
/// Container(color: context.aColors.surface)
///
/// // Elevation shadows
/// BoxDecoration(boxShadow: context.aEffects.elevation4)
///
/// // Typography scale
/// Text('Hello', style: context.aText.titleLarge)
/// ```
extension AenimaContext on BuildContext {
  /// Semantic color tokens for the current theme brightness.
  AenimaColors get aColors =>
      Theme.of(this).extension<AenimaColors>() ??
      AenimaColors.dark(); // fallback so hot-reload never throws

  /// Elevation and shadow tokens for the current theme brightness.
  AenimaEffects get aEffects =>
      Theme.of(this).extension<AenimaEffects>() ?? AenimaEffects.dark();

  /// Brand typography scale (color-agnostic).
  TextTheme get aText => Theme.of(this).textTheme;

  /// The active Material 3 [ColorScheme].
  ColorScheme get aScheme => Theme.of(this).colorScheme;
}
