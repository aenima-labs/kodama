import 'package:flutter/material.dart';

import '../primitives/brand_palette.dart';
import 'kodama_colors.dart';

/// Semantic color tokens for the Aenima Labs design system.
///
/// Consumed via [BuildContext.aColors] (see context_ext.dart). Never access
/// [BrandPalette] primitives from UI code directly.
///
/// Usage:
/// ```dart
/// Container(color: context.aColors.surface)
/// Text('Hello', style: TextStyle(color: context.aColors.textPrimary))
/// ```
@immutable
class AenimaColors extends ThemeExtension<AenimaColors> {
  const AenimaColors({
    required this.background,
    required this.surface,
    required this.surfaceVariant,
    required this.accent,
    required this.accentMuted,
    required this.highlight,
    required this.textPrimary,
    required this.textSecondary,
    required this.textTertiary,
    required this.textInverse,
    required this.textOnAccent,
    required this.separator,
    required this.overlay,
    required this.error,
    required this.success,
    required this.warning,
    required this.elevation2,
    required this.elevation4,
    required this.elevation8,
    required this.mediaBackdrop,
    required this.onMedia,
    required this.mediaScrim,
    required this.onMediaMuted,
    required this.qrSurface,
    required this.shadow,
    required this.printPaper,
    required this.printInk,
  });

  // ---- Backgrounds ---------------------------------------------------------

  /// Main page background (Deep Navy in dark, Warm White in light).
  final Color background;

  /// Card / content surface (Charcoal in dark, Light Gray in light).
  final Color surface;

  /// Raised or tinted surface variant (slightly lighter than surface).
  final Color surfaceVariant;

  // ---- Accents / interactive -----------------------------------------------

  /// Primary interactive color (Nordic Sage).
  final Color accent;

  /// Muted / secondary interactive (Sage Light tint).
  final Color accentMuted;

  /// Highlight / call-to-action (Warm Copper).
  final Color highlight;

  // ---- Text ----------------------------------------------------------------

  /// High-emphasis body text (Warm White on dark, Deep Navy on light).
  final Color textPrimary;

  /// Medium-emphasis text (65 % opacity).
  final Color textSecondary;

  /// Low-emphasis / hint / placeholder text (40 % opacity).
  final Color textTertiary;

  /// Inverted text (Dark text on light backgrounds or vice-versa).
  final Color textInverse;

  /// Text that sits on accent/highlight color (always white).
  final Color textOnAccent;

  // ---- Structure -----------------------------------------------------------

  /// Dividers and hairline borders.
  final Color separator;

  /// Modal scrim / backdrop overlay.
  final Color overlay;

  // ---- Semantic states -----------------------------------------------------

  final Color error;
  final Color success;
  final Color warning;

  // ---- Elevation overlays --------------------------------------------------

  /// 2 dp elevation surface overlay (very subtle).
  final Color elevation2;

  /// 4 dp elevation surface overlay.
  final Color elevation4;

  /// 8 dp elevation surface overlay.
  final Color elevation8;

  // ---- Media and fixed surfaces ----------------------------------------------
  //
  // The same in every theme: photos and video sit on black, and a QR code
  // needs a light quiet zone around it whatever the app looks like.

  /// Backdrop behind full-screen photos and video.
  final Color mediaBackdrop;

  /// Foreground on [mediaBackdrop] (app bar title, icons).
  final Color onMedia;

  /// Caption bar laid over media.
  final Color mediaScrim;

  /// Caption text on [mediaScrim].
  final Color onMediaMuted;

  /// Quiet zone behind a QR code. Must stay light for scanners.
  final Color qrSurface;

  /// A family photo shown as a print: its paper border, and the caption ink
  /// on that paper. The same in every theme, like a print on a table.
  final Color printPaper;
  final Color printInk;

  /// Base color of drop shadows.
  final Color shadow;

  // ---- Factories -----------------------------------------------------------

  factory AenimaColors.dark() => AenimaColors(
        background: BrandPalette.deepNavy,
        surface: BrandPalette.charcoal,
        surfaceVariant: BrandPalette.surfaceRaised,
        accent: BrandPalette.nordicSage,
        accentMuted: BrandPalette.sageLight,
        highlight: BrandPalette.warmCopper,
        textPrimary: BrandPalette.warmWhite,
        textSecondary: BrandPalette.onDark65,
        textTertiary: BrandPalette.onDark40,
        textInverse: BrandPalette.deepNavy,
        textOnAccent: BrandPalette.white,
        separator: BrandPalette.onDark12,
        overlay: BrandPalette.scrimDark,
        error: BrandPalette.error,
        success: BrandPalette.success,
        warning: BrandPalette.warning,
        elevation2: BrandPalette.onDark06,
        elevation4: BrandPalette.onDark12,
        elevation8: BrandPalette.onDark24,
        mediaBackdrop: BrandPalette.black,
        onMedia: BrandPalette.white,
        mediaScrim: BrandPalette.black.withValues(alpha: 0.87),
        onMediaMuted: BrandPalette.white.withValues(alpha: 0.70),
        qrSurface: BrandPalette.white,
        shadow: BrandPalette.black,
        printPaper: BrandPalette.printPaper,
        printInk: BrandPalette.printInk,
      );

  factory AenimaColors.light() => AenimaColors(
        background: BrandPalette.warmWhite,
        surface: BrandPalette.lightGray,
        surfaceVariant: BrandPalette.white,
        accent: BrandPalette.nordicSage,
        accentMuted: BrandPalette.sageDeep,
        highlight: BrandPalette.warmCopper,
        textPrimary: BrandPalette.onLight88,
        textSecondary: BrandPalette.onLight65,
        textTertiary: BrandPalette.onLight40,
        textInverse: BrandPalette.warmWhite,
        textOnAccent: BrandPalette.white,
        separator: BrandPalette.onLight12,
        overlay: BrandPalette.scrimLight,
        error: BrandPalette.error,
        success: BrandPalette.success,
        warning: BrandPalette.warning,
        elevation2: BrandPalette.onLight06,
        elevation4: BrandPalette.onLight12,
        elevation8: BrandPalette.onLight24,
        mediaBackdrop: BrandPalette.black,
        onMedia: BrandPalette.white,
        mediaScrim: BrandPalette.black.withValues(alpha: 0.87),
        onMediaMuted: BrandPalette.white.withValues(alpha: 0.70),
        qrSurface: BrandPalette.white,
        shadow: BrandPalette.black,
        printPaper: BrandPalette.printPaper,
        printInk: BrandPalette.printInk,
      );

  /// Kodama forest/parchment register (see [KodamaColors]), packaged as a
  /// full [AenimaColors] set so every semantic-token-driven component
  /// (`AButton`, `ACard`, `AEmptyState`, form fields, …) picks up the
  /// donor app's Kodama identity automatically when this is installed as
  /// the active [ThemeExtension] — see `KodamaTheme`.
  ///
  /// [brightness] picks which side of the sheet is the ground: dark is
  /// parchment ink on forest, light is forest ink on parchment.
  factory AenimaColors.kodama({
    Brightness brightness = Brightness.dark,
  }) {
    final dark = brightness == Brightness.dark;
    final ground = dark ? KodamaColors.background : KodamaColors.mark;
    final ink = dark ? KodamaColors.mark : KodamaColors.background;
    return AenimaColors(
      background: ground,
      surface: Color.alphaBlend(ink.withValues(alpha: 0.08), ground),
      surfaceVariant: Color.alphaBlend(ink.withValues(alpha: 0.14), ground),
      accent: KodamaColors.accent,
      accentMuted: KodamaColors.accent.withValues(alpha: 0.55),
      highlight: KodamaColors.brand,
      textPrimary: ink,
      textSecondary: ink.withValues(alpha: 0.65),
      textTertiary: ink.withValues(alpha: 0.40),
      textInverse: ground,
      textOnAccent: KodamaColors.mark,
      separator: ink.withValues(alpha: 0.14),
      overlay: ground.withValues(alpha: 0.65),
      error: KodamaColors.error,
      success: KodamaColors.success,
      warning: BrandPalette.warning,
      elevation2: ink.withValues(alpha: 0.06),
      elevation4: ink.withValues(alpha: 0.12),
      elevation8: ink.withValues(alpha: 0.22),
      mediaBackdrop: BrandPalette.black,
      onMedia: BrandPalette.white,
      mediaScrim: BrandPalette.black.withValues(alpha: 0.87),
      onMediaMuted: BrandPalette.white.withValues(alpha: 0.70),
      qrSurface: BrandPalette.white,
      shadow: BrandPalette.black,
      printPaper: BrandPalette.printPaper,
      printInk: BrandPalette.printInk,
    );
  }

  // ---- ThemeExtension API --------------------------------------------------

  @override
  AenimaColors copyWith({
    Color? background,
    Color? surface,
    Color? surfaceVariant,
    Color? accent,
    Color? accentMuted,
    Color? highlight,
    Color? textPrimary,
    Color? textSecondary,
    Color? textTertiary,
    Color? textInverse,
    Color? textOnAccent,
    Color? separator,
    Color? overlay,
    Color? error,
    Color? success,
    Color? warning,
    Color? elevation2,
    Color? elevation4,
    Color? elevation8,
    Color? mediaBackdrop,
    Color? onMedia,
    Color? mediaScrim,
    Color? onMediaMuted,
    Color? qrSurface,
    Color? shadow,
    Color? printPaper,
    Color? printInk,
  }) {
    return AenimaColors(
      background: background ?? this.background,
      surface: surface ?? this.surface,
      surfaceVariant: surfaceVariant ?? this.surfaceVariant,
      accent: accent ?? this.accent,
      accentMuted: accentMuted ?? this.accentMuted,
      highlight: highlight ?? this.highlight,
      textPrimary: textPrimary ?? this.textPrimary,
      textSecondary: textSecondary ?? this.textSecondary,
      textTertiary: textTertiary ?? this.textTertiary,
      textInverse: textInverse ?? this.textInverse,
      textOnAccent: textOnAccent ?? this.textOnAccent,
      separator: separator ?? this.separator,
      overlay: overlay ?? this.overlay,
      error: error ?? this.error,
      success: success ?? this.success,
      warning: warning ?? this.warning,
      elevation2: elevation2 ?? this.elevation2,
      elevation4: elevation4 ?? this.elevation4,
      elevation8: elevation8 ?? this.elevation8,
      mediaBackdrop: mediaBackdrop ?? this.mediaBackdrop,
      onMedia: onMedia ?? this.onMedia,
      mediaScrim: mediaScrim ?? this.mediaScrim,
      onMediaMuted: onMediaMuted ?? this.onMediaMuted,
      qrSurface: qrSurface ?? this.qrSurface,
      shadow: shadow ?? this.shadow,
      printPaper: printPaper ?? this.printPaper,
      printInk: printInk ?? this.printInk,
    );
  }

  @override
  AenimaColors lerp(AenimaColors? other, double t) {
    if (other is! AenimaColors) return this;
    return AenimaColors(
      background: Color.lerp(background, other.background, t)!,
      surface: Color.lerp(surface, other.surface, t)!,
      surfaceVariant: Color.lerp(surfaceVariant, other.surfaceVariant, t)!,
      accent: Color.lerp(accent, other.accent, t)!,
      accentMuted: Color.lerp(accentMuted, other.accentMuted, t)!,
      highlight: Color.lerp(highlight, other.highlight, t)!,
      textPrimary: Color.lerp(textPrimary, other.textPrimary, t)!,
      textSecondary: Color.lerp(textSecondary, other.textSecondary, t)!,
      textTertiary: Color.lerp(textTertiary, other.textTertiary, t)!,
      textInverse: Color.lerp(textInverse, other.textInverse, t)!,
      textOnAccent: Color.lerp(textOnAccent, other.textOnAccent, t)!,
      separator: Color.lerp(separator, other.separator, t)!,
      overlay: Color.lerp(overlay, other.overlay, t)!,
      error: Color.lerp(error, other.error, t)!,
      success: Color.lerp(success, other.success, t)!,
      warning: Color.lerp(warning, other.warning, t)!,
      elevation2: Color.lerp(elevation2, other.elevation2, t)!,
      elevation4: Color.lerp(elevation4, other.elevation4, t)!,
      elevation8: Color.lerp(elevation8, other.elevation8, t)!,
      mediaBackdrop: Color.lerp(mediaBackdrop, other.mediaBackdrop, t)!,
      onMedia: Color.lerp(onMedia, other.onMedia, t)!,
      mediaScrim: Color.lerp(mediaScrim, other.mediaScrim, t)!,
      onMediaMuted: Color.lerp(onMediaMuted, other.onMediaMuted, t)!,
      qrSurface: Color.lerp(qrSurface, other.qrSurface, t)!,
      shadow: Color.lerp(shadow, other.shadow, t)!,
      printPaper: Color.lerp(printPaper, other.printPaper, t)!,
      printInk: Color.lerp(printInk, other.printInk, t)!,
    );
  }
}
