import 'package:flutter/widgets.dart';

/// Lays the app out on a smaller logical screen and paints it larger, so
/// the rail, its icons, the listen button and the pages grow on a big
/// display instead of staying phone-sized.
///
/// A phone (short side up to [baseShortSide]) is unchanged. Wider screens
/// grow with their short side, up to [maxScale].
class ScreenScale extends StatelessWidget {
  const ScreenScale({super.key, required this.child});

  final Widget child;

  /// The short side the family apps were drawn for: a large phone, or a
  /// small tablet held upright.
  static const double baseShortSide = 600;
  static const double maxScale = 1.6;

  static double factorFor(Size size) {
    if (size.isEmpty) return 1;
    return (size.shortestSide / baseShortSide).clamp(1.0, maxScale);
  }

  @override
  Widget build(BuildContext context) {
    final media = MediaQuery.of(context);
    final scale = factorFor(media.size);
    if (scale == 1) return child;
    return FittedBox(
      fit: BoxFit.fill,
      alignment: Alignment.topLeft,
      child: SizedBox.fromSize(
        size: media.size / scale,
        child: MediaQuery(
          data: media.copyWith(
            size: media.size / scale,
            padding: media.padding / scale,
            viewPadding: media.viewPadding / scale,
            viewInsets: media.viewInsets / scale,
            systemGestureInsets: media.systemGestureInsets / scale,
            devicePixelRatio: media.devicePixelRatio * scale,
          ),
          child: child,
        ),
      ),
    );
  }
}

/// Grows a mark drawn at a fixed size (the tree, the lock ensō) with the
/// space it is given: [child] is laid out at 1/scale of that space and
/// painted scale times larger. The mark keeps its proportions and its
/// animation; only its size on screen changes.
///
/// [scaleFor] gets the space in logical pixels and returns the factor; at
/// 1 or below the child is left alone.
class GrowWithSpace extends StatelessWidget {
  const GrowWithSpace({super.key, required this.scaleFor, required this.child});

  final double Function(Size space) scaleFor;
  final Widget child;

  /// Grows a mark of [markSize] until it fills [fraction] of the short side,
  /// up to [maxScale]. Where it already fills that much, it is unchanged.
  static double Function(Size) toFraction({
    required double markSize,
    required double fraction,
    double maxScale = 3,
  }) => (space) {
    if (space.isEmpty || !space.isFinite) return 1;
    return (space.shortestSide * fraction / markSize).clamp(1.0, maxScale);
  };

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final space = constraints.biggest;
        final scale = scaleFor(space);
        if (scale <= 1) return child;
        // Sized explicitly: in a Stack the constraints are loose, and a
        // FittedBox would shrink to its child instead of filling the space.
        return SizedBox.fromSize(
          size: space,
          child: FittedBox(
            fit: BoxFit.fill,
            child: SizedBox.fromSize(size: space / scale, child: child),
          ),
        );
      },
    );
  }
}
