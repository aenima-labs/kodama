import 'package:flutter/material.dart';

/// Raw Aenima Labs brand colors extracted from the Brand Visual Identity deck
/// (2026-06-11_Aenima_Brand_VisualIdentity_v4.pptx, slide 11).
///
/// These are private primitives. UI code must never reference this class
/// directly — use [AenimaColors] semantic tokens instead.
abstract final class BrandPalette {
  // ---- Named palette -------------------------------------------------------

  static const deepNavy = Color(0xFF1A1A2E);
  static const charcoal = Color(0xFF2D2D3F);
  static const nordicSage = Color(0xFF6B8F8E);
  static const sageLight = Color(0xFFB8D4CC);
  static const warmCopper = Color(0xFFC9956B);
  static const warmWhite = Color(0xFFF5F3EF);
  static const lightGray = Color(0xFFE8E6E1);

  // ---- Neutrals and shared surfaces ----------------------------------------

  static const black = Color(0xFF000000);
  static const white = Color(0xFFFFFFFF);

  /// Raised dark surface (cards on the navy ground); also the Material
  /// `surfaceContainerHighest` of the dark scheme.
  static const surfaceRaised = Color(0xFF363650);

  /// Deep sage — muted accent on the light ground and the dark scheme's
  /// primary container.
  static const sageDeep = Color(0xFF4F7170);

  // Material ColorScheme containers that are not a named brand color.
  static const copperDeep = Color(0xFF3B2B1A);
  static const sageWell = Color(0xFF1E3535);
  static const errorWell = Color(0xFF3D0505);
  static const errorOnWell = Color(0xFFFFB4AB);
  static const outlineDark = Color(0xFF4A4A5E);
  static const copperWash = Color(0xFFFFE0C8);
  static const copperInk = Color(0xFF3A1800);
  static const errorWash = Color(0xFFFFDAD6);
  static const errorInk = Color(0xFF410002);
  static const surfaceLight = Color(0xFFD8D6D1);
  static const inkMuted = Color(0xFF3A3A4E);
  static const outlineLight = Color(0xFF8A8A9A);

  // ---- Photo prints ----------------------------------------------------------

  /// A family photo shown as a print: its paper border and the caption ink
  /// on that paper (AenimaColors.printPaper / printInk).
  static const printPaper = Color(0xFFFBF8F2);
  static const printInk = Color(0xFF4A453E);

  // ---- Semantic states -----------------------------------------------------

  static const error = Color(0xFFE05555);
  static const success = Color(0xFF4BB34B);
  static const warning = Color(0xFFFFA000);

  // ---- Kodama palette (2026-05-12 Kodama Design System v2) -----------------
  //
  // A distinct, forest-grounded register for the Kodama donor app's lock
  // screen and mark — separate from the Aenima Labs palette above. Wood /
  // stone / leaf tones only; no neon, no gradients.

  static const kodamaForestDeep = Color(0xFF1F2418);
  static const kodamaParchment = Color(0xFFF4EDE0);
  static const kodamaMoss = Color(0xFF3D4A2F);
  static const kodamaOchre = Color(0xFF8A6F3F);

  /// Gold leaf. Yellower and lighter than [kodamaOchre], which reads brown
  /// on forest-deep. Used for the ensō and the stardust.
  static const kodamaGold = Color(0xFFC9A24E);

  /// Deeper leaf gold — the stardust mote on parchment, where pale gold would
  /// vanish.
  static const kodamaGoldDeep = Color(0xFFA9833A);

  /// Pale gold — the stardust glow on forest-deep.
  static const kodamaGoldPale = Color(0xFFE3CE95);

  /// Ice — the cool sparks on kodama.house, drawn among the gold stardust
  /// on forest-deep.
  static const kodamaIce = Color(0xFFD6E8F0);

  /// Lifted moss — complete / covered states on forest-deep. Same hue as
  /// [kodamaMoss], light enough to read as a leaf rather than the Aenima
  /// neon [success] green. Design System v2: wood / stone / leaf only.
  static const kodamaLeaf = Color(0xFF8A936F);

  /// Terra — "rare highlight, error states, sacred accents" per the Kodama
  /// Design System v2.
  static const kodamaTerra = Color(0xFF6B1F1F);

  // ---- On-dark alpha ramps (white on navy) ---------------------------------

  static Color get onDark88 => Colors.white.withValues(alpha: 0.88);
  static Color get onDark65 => Colors.white.withValues(alpha: 0.65);
  static Color get onDark40 => Colors.white.withValues(alpha: 0.40);
  static Color get onDark24 => Colors.white.withValues(alpha: 0.24);
  static Color get onDark12 => Colors.white.withValues(alpha: 0.12);
  static Color get onDark06 => Colors.white.withValues(alpha: 0.06);

  // ---- On-light alpha ramps (navy on white) --------------------------------

  static Color get onLight88 => deepNavy.withValues(alpha: 0.88);
  static Color get onLight65 => deepNavy.withValues(alpha: 0.65);
  static Color get onLight40 => deepNavy.withValues(alpha: 0.40);
  static Color get onLight24 => deepNavy.withValues(alpha: 0.24);
  static Color get onLight12 => deepNavy.withValues(alpha: 0.12);
  static Color get onLight06 => deepNavy.withValues(alpha: 0.06);

  // ---- Overlay/scrim -------------------------------------------------------

  static Color get scrimLight => deepNavy.withValues(alpha: 0.55);
  static Color get scrimDark => Colors.black.withValues(alpha: 0.60);
}
