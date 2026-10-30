import 'package:flutter/material.dart';

import '../primitives/brand_palette.dart';
import 'kodama_colors.dart';

/// Elevation and shadow tokens for the Aenima Labs design system.
///
/// Consumed via [BuildContext.aEffects] (see context_ext.dart).
@immutable
class AenimaEffects extends ThemeExtension<AenimaEffects> {
  const AenimaEffects({
    required this.elevation2,
    required this.elevation4,
    required this.elevation8,
    required this.elevation16,
    required this.accentGlow,
  });

  /// Subtle card lift (2 dp equivalent).
  final List<BoxShadow> elevation2;

  /// Raised surface / menu (4 dp equivalent).
  final List<BoxShadow> elevation4;

  /// Floating panel / bottom sheet (8 dp equivalent).
  final List<BoxShadow> elevation8;

  /// Modal / dialog (16 dp equivalent).
  final List<BoxShadow> elevation16;

  /// Soft glow used for the primary action button.
  final List<BoxShadow> accentGlow;

  // ---- Factories -----------------------------------------------------------

  factory AenimaEffects.dark() => AenimaEffects(
        elevation2: [
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.20),
            blurRadius: 4,
            offset: const Offset(0, 2),
          ),
        ],
        elevation4: [
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.28),
            blurRadius: 8,
            offset: const Offset(0, 4),
          ),
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.14),
            blurRadius: 2,
            offset: Offset.zero,
          ),
        ],
        elevation8: [
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.32),
            blurRadius: 16,
            offset: const Offset(0, 8),
          ),
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.16),
            blurRadius: 4,
            offset: Offset.zero,
          ),
        ],
        elevation16: [
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.40),
            blurRadius: 32,
            offset: const Offset(0, 16),
          ),
          BoxShadow(
            color: BrandPalette.black.withValues(alpha: 0.20),
            blurRadius: 8,
            offset: Offset.zero,
          ),
        ],
        accentGlow: [
          BoxShadow(
            color: BrandPalette.nordicSage.withValues(alpha: 0.45),
            blurRadius: 16,
            offset: const Offset(0, 4),
          ),
        ],
      );

  factory AenimaEffects.light() => AenimaEffects(
        elevation2: [
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.08),
            blurRadius: 4,
            offset: const Offset(0, 2),
          ),
        ],
        elevation4: [
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.12),
            blurRadius: 8,
            offset: const Offset(0, 4),
          ),
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.06),
            blurRadius: 2,
            offset: Offset.zero,
          ),
        ],
        elevation8: [
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.14),
            blurRadius: 16,
            offset: const Offset(0, 8),
          ),
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.08),
            blurRadius: 4,
            offset: Offset.zero,
          ),
        ],
        elevation16: [
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.18),
            blurRadius: 32,
            offset: const Offset(0, 16),
          ),
          BoxShadow(
            color: BrandPalette.deepNavy.withValues(alpha: 0.10),
            blurRadius: 8,
            offset: Offset.zero,
          ),
        ],
        accentGlow: [
          BoxShadow(
            color: BrandPalette.nordicSage.withValues(alpha: 0.30),
            blurRadius: 16,
            offset: const Offset(0, 4),
          ),
        ],
      );

  /// Kodama forest/parchment register — same elevation shadows as
  /// [AenimaEffects.dark] (both are dark surfaces), but the accent glow
  /// uses Kodama's ochre instead of Aenima's sage. See `KodamaTheme.dark`.
  factory AenimaEffects.kodama() {
    final base = AenimaEffects.dark();
    return AenimaEffects(
      elevation2: base.elevation2,
      elevation4: base.elevation4,
      elevation8: base.elevation8,
      elevation16: base.elevation16,
      accentGlow: [
        BoxShadow(
          color: KodamaColors.accent.withValues(alpha: 0.45),
          blurRadius: 16,
          offset: const Offset(0, 4),
        ),
      ],
    );
  }

  // ---- ThemeExtension API --------------------------------------------------

  @override
  AenimaEffects copyWith({
    List<BoxShadow>? elevation2,
    List<BoxShadow>? elevation4,
    List<BoxShadow>? elevation8,
    List<BoxShadow>? elevation16,
    List<BoxShadow>? accentGlow,
  }) {
    return AenimaEffects(
      elevation2: elevation2 ?? this.elevation2,
      elevation4: elevation4 ?? this.elevation4,
      elevation8: elevation8 ?? this.elevation8,
      elevation16: elevation16 ?? this.elevation16,
      accentGlow: accentGlow ?? this.accentGlow,
    );
  }

  @override
  AenimaEffects lerp(AenimaEffects? other, double t) {
    if (other is! AenimaEffects) return this;
    return AenimaEffects(
      elevation2: BoxShadow.lerpList(elevation2, other.elevation2, t)!,
      elevation4: BoxShadow.lerpList(elevation4, other.elevation4, t)!,
      elevation8: BoxShadow.lerpList(elevation8, other.elevation8, t)!,
      elevation16: BoxShadow.lerpList(elevation16, other.elevation16, t)!,
      accentGlow: BoxShadow.lerpList(accentGlow, other.accentGlow, t)!,
    );
  }
}
