import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../primitives/brand_palette.dart';
import '../tokens/aenima_colors.dart';
import '../tokens/aenima_effects.dart';
import '../tokens/aenima_typography.dart';

/// Entry point for the Aenima Labs design system.
///
/// Apply to [MaterialApp] via:
/// ```dart
/// MaterialApp(
///   theme:     AenimaTheme.light,
///   darkTheme: AenimaTheme.dark,
///   themeMode: ThemeMode.system,
/// )
/// ```
abstract final class AenimaTheme {
  static final _textTheme = AenimaTypography.buildTextTheme();

  // ---- Dark theme ----------------------------------------------------------

  static ThemeData get dark => _build(
        brightness: Brightness.dark,
        colorScheme: _darkColorScheme,
        colors: AenimaColors.dark(),
        effects: AenimaEffects.dark(),
        systemUiStyle: SystemUiOverlayStyle.light.copyWith(
          statusBarColor: Colors.transparent,
          systemNavigationBarColor: BrandPalette.deepNavy,
        ),
      );

  // ---- Light theme ---------------------------------------------------------

  static ThemeData get light => _build(
        brightness: Brightness.light,
        colorScheme: _lightColorScheme,
        colors: AenimaColors.light(),
        effects: AenimaEffects.light(),
        systemUiStyle: SystemUiOverlayStyle.dark.copyWith(
          statusBarColor: Colors.transparent,
          systemNavigationBarColor: BrandPalette.warmWhite,
        ),
      );

  // ---- Internal builder ----------------------------------------------------

  static ThemeData _build({
    required Brightness brightness,
    required ColorScheme colorScheme,
    required AenimaColors colors,
    required AenimaEffects effects,
    required SystemUiOverlayStyle systemUiStyle,
  }) {
    return ThemeData(
      useMaterial3: true,
      brightness: brightness,
      colorScheme: colorScheme,
      textTheme: _textTheme,

      // ---- System chrome ---------------------------------------------------
      appBarTheme: AppBarTheme(
        backgroundColor: Colors.transparent,
        foregroundColor: colors.textPrimary,
        elevation: 0,
        scrolledUnderElevation: 0,
        systemOverlayStyle: systemUiStyle,
        titleTextStyle: _textTheme.titleLarge?.copyWith(
          color: colors.textPrimary,
          fontWeight: FontWeight.w600,
        ),
      ),

      // ---- Cards -----------------------------------------------------------
      cardTheme: CardThemeData(
        color: colors.surface,
        elevation: 0,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(12),
        ),
        margin: EdgeInsets.zero,
      ),

      // ---- Scaffold --------------------------------------------------------
      scaffoldBackgroundColor: colors.background,

      // ---- Dialogs / sheets ------------------------------------------------
      dialogTheme: DialogThemeData(
        backgroundColor: colors.surface,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
        titleTextStyle: _textTheme.titleLarge?.copyWith(color: colors.textPrimary),
        contentTextStyle: _textTheme.bodyMedium?.copyWith(color: colors.textSecondary),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: colors.surface,
        shape: const RoundedRectangleBorder(
          borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
        ),
      ),

      // ---- Inputs ----------------------------------------------------------
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: colors.elevation4,
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.separator),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.separator),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.accent, width: 1.5),
        ),
        errorBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: BorderSide(color: colors.error),
        ),
        hintStyle: _textTheme.bodyMedium?.copyWith(color: colors.textTertiary),
        labelStyle: _textTheme.bodyMedium?.copyWith(color: colors.textSecondary),
      ),

      // ---- Buttons ---------------------------------------------------------
      elevatedButtonTheme: ElevatedButtonThemeData(
        style: ElevatedButton.styleFrom(
          backgroundColor: colors.accent,
          foregroundColor: colors.textOnAccent,
          elevation: 0,
          padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 14),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          textStyle: _textTheme.labelLarge,
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: colors.accent,
          side: BorderSide(color: colors.accent),
          padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 14),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          textStyle: _textTheme.labelLarge,
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: colors.accent,
          textStyle: _textTheme.labelLarge,
        ),
      ),

      // ---- Icon ------------------------------------------------------------
      iconTheme: IconThemeData(color: colors.textSecondary),

      // ---- Divider ---------------------------------------------------------
      dividerTheme: DividerThemeData(
        color: colors.separator,
        thickness: 1,
        space: 1,
      ),

      // ---- Snack bar -------------------------------------------------------
      snackBarTheme: SnackBarThemeData(
        backgroundColor: colors.surfaceVariant,
        contentTextStyle: _textTheme.bodyMedium?.copyWith(color: colors.textPrimary),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
        behavior: SnackBarBehavior.floating,
      ),

      // ---- Extensions (brand tokens) ---------------------------------------
      extensions: [colors, effects],
    );
  }

  // ---- Color schemes -------------------------------------------------------

  static final _darkColorScheme = ColorScheme(
    brightness: Brightness.dark,
    primary: BrandPalette.nordicSage,
    onPrimary: BrandPalette.white,
    primaryContainer: BrandPalette.charcoal,
    onPrimaryContainer: BrandPalette.sageLight,
    secondary: BrandPalette.warmCopper,
    onSecondary: BrandPalette.white,
    secondaryContainer: BrandPalette.copperDeep,
    onSecondaryContainer: BrandPalette.warmCopper,
    tertiary: BrandPalette.sageLight,
    onTertiary: BrandPalette.deepNavy,
    tertiaryContainer: BrandPalette.sageWell,
    onTertiaryContainer: BrandPalette.sageLight,
    error: BrandPalette.error,
    onError: BrandPalette.white,
    errorContainer: BrandPalette.errorWell,
    onErrorContainer: BrandPalette.errorOnWell,
    surface: BrandPalette.charcoal,
    onSurface: BrandPalette.warmWhite,
    surfaceContainerHighest: BrandPalette.surfaceRaised,
    onSurfaceVariant: BrandPalette.lightGray,
    outline: BrandPalette.outlineDark,
    outlineVariant: BrandPalette.charcoal,
    shadow: BrandPalette.black,
    scrim: BrandPalette.black,
    inverseSurface: BrandPalette.warmWhite,
    onInverseSurface: BrandPalette.deepNavy,
    inversePrimary: BrandPalette.sageDeep,
  );

  static final _lightColorScheme = ColorScheme(
    brightness: Brightness.light,
    primary: BrandPalette.nordicSage,
    onPrimary: BrandPalette.white,
    primaryContainer: BrandPalette.sageLight,
    onPrimaryContainer: BrandPalette.deepNavy,
    secondary: BrandPalette.warmCopper,
    onSecondary: BrandPalette.white,
    secondaryContainer: BrandPalette.copperWash,
    onSecondaryContainer: BrandPalette.copperInk,
    tertiary: BrandPalette.sageDeep,
    onTertiary: BrandPalette.white,
    tertiaryContainer: BrandPalette.sageLight,
    onTertiaryContainer: BrandPalette.deepNavy,
    error: BrandPalette.error,
    onError: BrandPalette.white,
    errorContainer: BrandPalette.errorWash,
    onErrorContainer: BrandPalette.errorInk,
    surface: BrandPalette.lightGray,
    onSurface: BrandPalette.deepNavy,
    surfaceContainerHighest: BrandPalette.surfaceLight,
    onSurfaceVariant: BrandPalette.inkMuted,
    outline: BrandPalette.outlineLight,
    outlineVariant: BrandPalette.lightGray,
    shadow: BrandPalette.black,
    scrim: BrandPalette.black,
    inverseSurface: BrandPalette.deepNavy,
    onInverseSurface: BrandPalette.warmWhite,
    inversePrimary: BrandPalette.sageLight,
  );
}
