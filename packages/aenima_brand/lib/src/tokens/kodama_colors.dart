import '../primitives/brand_palette.dart';

/// Kodama-specific semantic color tokens (2026-05-12 Kodama Design System
/// v2 — forest-grounded palette, distinct from the parent Aenima Labs
/// theme exposed via [AenimaColors]).
///
/// Used only where a surface deliberately adopts the Kodama identity
/// instead of the app-wide Aenima theme — currently the donor app's lock
/// screen and its K/Æ mark. Never access [BrandPalette] primitives from UI
/// code directly; use these tokens instead.
abstract final class KodamaColors {
  /// Deep forest background — the lock screen scaffold color.
  static const background = BrandPalette.kodamaForestDeep;

  /// Parchment — the K mark and the "KODAMA" wordmark ink.
  static const mark = BrandPalette.kodamaParchment;

  /// Moss — the primary Kodama brand color (most-used token per the design
  /// system; reserved for future headings/signature surfaces).
  static const brand = BrandPalette.kodamaMoss;

  /// Ochre — the ensō ring and the Æ subscript accent.
  static const accent = BrandPalette.kodamaOchre;

  /// Terra — rare highlight, reserved for error states.
  static const error = BrandPalette.kodamaTerra;
}
