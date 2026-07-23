/// Spacing scale for the Aenima Labs design system.
///
/// Use instead of ad-hoc numeric literals in `SizedBox`/`EdgeInsets` so
/// spacing stays consistent across screens.
///
/// ```dart
/// const SizedBox(height: ASpacing.md)
/// Padding(padding: const EdgeInsets.all(ASpacing.lg))
/// ```
abstract final class ASpacing {
  static const double xs = 4;
  static const double sm = 8;
  static const double md = 12;
  static const double lg = 16;
  static const double xl = 24;
  static const double xxl = 32;
  static const double xxxl = 48;
}
