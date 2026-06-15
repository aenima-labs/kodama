import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

/// Builds the Aenima Labs [TextTheme].
///
/// - Display / Headline / Title styles use **Gelasio** — a metric-compatible
///   open substitute for Georgia, matching the brand's "statements & headers"
///   typeface.
/// - Body / Label / Caption styles use **Source Sans 3** — a clean humanist
///   sans that fills the Calibri role on all platforms.
///
/// Colors are intentionally absent: the active [ColorScheme.onSurface] and
/// [AenimaColors] tokens supply color at the call site, allowing the same
/// [TextTheme] to serve both light and dark themes.
abstract final class AenimaTypography {
  /// Returns a complete Material 3 [TextTheme] with brand fonts applied.
  ///
  /// Pass [apply] = false to get raw styles without color application
  /// (useful when you only need font metadata).
  static TextTheme buildTextTheme() {
    final display = GoogleFonts.gelasio(fontWeight: FontWeight.w700);
    final heading = GoogleFonts.gelasio(fontWeight: FontWeight.w600);
    final body = GoogleFonts.sourceSans3(fontWeight: FontWeight.w400);
    final bodyMedium = GoogleFonts.sourceSans3(fontWeight: FontWeight.w500);
    final label = GoogleFonts.sourceSans3(fontWeight: FontWeight.w600);

    return TextTheme(
      // --- Display (large hero text) ---
      displayLarge: display.copyWith(
        fontSize: 57,
        height: 64 / 57,
        letterSpacing: -0.25,
      ),
      displayMedium: display.copyWith(
        fontSize: 45,
        height: 52 / 45,
        letterSpacing: 0,
      ),
      displaySmall: display.copyWith(
        fontSize: 36,
        height: 44 / 36,
        letterSpacing: 0,
      ),

      // --- Headlines ---
      headlineLarge: heading.copyWith(
        fontSize: 32,
        height: 40 / 32,
        letterSpacing: 0,
      ),
      headlineMedium: heading.copyWith(
        fontSize: 28,
        height: 36 / 28,
        letterSpacing: 0,
      ),
      headlineSmall: heading.copyWith(
        fontSize: 24,
        height: 32 / 24,
        letterSpacing: 0,
      ),

      // --- Titles ---
      titleLarge: heading.copyWith(
        fontSize: 22,
        height: 28 / 22,
        letterSpacing: 0,
      ),
      titleMedium: bodyMedium.copyWith(
        fontSize: 16,
        height: 24 / 16,
        letterSpacing: 0.15,
      ),
      titleSmall: label.copyWith(
        fontSize: 14,
        height: 20 / 14,
        letterSpacing: 0.1,
      ),

      // --- Body ---
      bodyLarge: body.copyWith(
        fontSize: 16,
        height: 24 / 16,
        letterSpacing: 0.5,
      ),
      bodyMedium: body.copyWith(
        fontSize: 14,
        height: 20 / 14,
        letterSpacing: 0.25,
      ),
      bodySmall: body.copyWith(
        fontSize: 12,
        height: 16 / 12,
        letterSpacing: 0.4,
      ),

      // --- Labels ---
      labelLarge: label.copyWith(
        fontSize: 14,
        height: 20 / 14,
        letterSpacing: 0.1,
      ),
      labelMedium: label.copyWith(
        fontSize: 12,
        height: 16 / 12,
        letterSpacing: 0.5,
      ),
      labelSmall: label.copyWith(
        fontSize: 11,
        height: 16 / 11,
        letterSpacing: 0.5,
      ),
    );
  }
}
