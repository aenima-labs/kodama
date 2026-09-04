import 'package:flutter/material.dart';

import '../tokens/aenima_colors.dart';
import '../tokens/aenima_effects.dart';
import 'aenima_theme.dart';

/// Theme for surfaces that deliberately adopt the Kodama forest/parchment
/// identity instead of the app-wide Aenima Labs theme — the donor app's
/// lock/conversation screens and (per the 2026-09 onboarding redesign) the
/// self-portrait flow built on top of them.
///
/// Layered on top of [AenimaTheme.dark] rather than built from scratch, so
/// every Material/Aenima widget not explicitly re-themed here (dialogs,
/// bottom sheets, etc.) still gets a sane, on-brand fallback.
abstract final class KodamaTheme {
  static ThemeData get dark {
    final colors = AenimaColors.kodama();
    final effects = AenimaEffects.kodama();
    final base = AenimaTheme.dark;
    final textTheme = base.textTheme.apply(
      bodyColor: colors.textPrimary,
      displayColor: colors.textPrimary,
    );

    return base.copyWith(
      textTheme: textTheme,
      scaffoldBackgroundColor: colors.background,
      appBarTheme: base.appBarTheme.copyWith(
        backgroundColor: Colors.transparent,
        foregroundColor: colors.textPrimary,
        titleTextStyle: textTheme.titleLarge?.copyWith(
          color: colors.textPrimary,
          fontWeight: FontWeight.w600,
        ),
        iconTheme: IconThemeData(color: colors.textSecondary),
      ),
      cardTheme: base.cardTheme.copyWith(color: colors.surface),
      inputDecorationTheme: base.inputDecorationTheme.copyWith(
        fillColor: colors.elevation4,
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.separator),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.accent, width: 1.5),
        ),
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.separator),
        ),
        hintStyle: textTheme.bodyMedium?.copyWith(color: colors.textTertiary),
        labelStyle: textTheme.bodyMedium?.copyWith(color: colors.textSecondary),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: colors.accent,
          textStyle: textTheme.labelLarge,
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: colors.accent,
          side: BorderSide(color: colors.accent),
        ),
      ),
      sliderTheme: base.sliderTheme.copyWith(
        activeTrackColor: colors.accent,
        inactiveTrackColor: colors.separator,
        thumbColor: colors.accent,
        overlayColor: colors.accent.withValues(alpha: 0.2),
        valueIndicatorColor: colors.accent,
        valueIndicatorTextStyle: textTheme.labelLarge?.copyWith(color: colors.textOnAccent),
      ),
      iconTheme: IconThemeData(color: colors.textSecondary),
      dividerTheme: base.dividerTheme.copyWith(color: colors.separator),
      snackBarTheme: base.snackBarTheme.copyWith(
        backgroundColor: colors.surfaceVariant,
        contentTextStyle: textTheme.bodyMedium?.copyWith(color: colors.textPrimary),
      ),
      extensions: [colors, effects],
    );
  }
}
