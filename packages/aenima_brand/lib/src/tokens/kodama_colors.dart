import '../primitives/brand_palette.dart';

/// Kodama-specific semantic color tokens (2026-05-12 Kodama Design System
/// v2 — forest-grounded palette, distinct from the parent Aenima Labs
/// theme exposed via [AenimaColors]).
///
/// Used only where a surface deliberately adopts the Kodama identity
/// instead of the app-wide Aenima theme — currently the donor app's lock
/// screen and its bonsai mark. Never access [BrandPalette] primitives from UI
/// code directly; use these tokens instead.
abstract final class KodamaColors {
  /// Deep forest background — the lock screen scaffold color.
  static const background = BrandPalette.kodamaForestDeep;

  /// Parchment — the tree mark and the "KODAMA" wordmark ink.
  static const mark = BrandPalette.kodamaParchment;

  /// Moss — the primary Kodama brand color (most-used token per the design
  /// system; reserved for future headings/signature surfaces).
  static const brand = BrandPalette.kodamaMoss;

  /// Ochre — the donor icon ground.
  static const accent = BrandPalette.kodamaOchre;

  /// Gold leaf — the ensō, the stardust and the listener icon tree. Lighter
  /// and yellower than [accent], which reads brown on forest-deep.
  static const gold = BrandPalette.kodamaGold;

  /// Deeper gold — the stardust mote on parchment.
  static const goldDeep = BrandPalette.kodamaGoldDeep;

  /// Pale gold — the stardust glow on forest-deep.
  static const goldPale = BrandPalette.kodamaGoldPale;

  /// Ice — the cool sparks among the stardust on forest-deep.
  static const ice = BrandPalette.kodamaIce;

  /// Leaf — complete / covered states on forest-deep. Lifted moss; never
  /// the Aenima neon green ([BrandPalette.success]).
  static const success = BrandPalette.kodamaLeaf;

  /// Terra — rare highlight, reserved for error states.
  static const error = BrandPalette.kodamaTerra;
}
