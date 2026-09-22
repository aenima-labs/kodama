import 'package:flutter/material.dart';

import '../motion.dart';
import 'bonsai_mark.dart';
import 'mark_geometry.dart';

/// Full-panel waiting state: the bonsai, small, growing up from the pot.
///
/// Donor and listener screens use this instead of a spinner and a caption.
/// [gold] selects the listener raster; the donor mark is parchment.
class KodamaLoadingView extends StatefulWidget {
  const KodamaLoadingView({super.key, this.gold = false});

  /// Listener gold raster instead of parchment ink.
  final bool gold;

  /// Drawn size of the asset. The ink sits inside the square, so the
  /// silhouette reads smaller than this.
  static const size = 96.0;

  @override
  State<KodamaLoadingView> createState() => _KodamaLoadingViewState();
}

class _KodamaLoadingViewState extends State<KodamaLoadingView>
    with SingleTickerProviderStateMixin {
  late final AnimationController _grow;

  @override
  void initState() {
    super.initState();
    _grow = AnimationController(vsync: this, duration: KMotion.breath)
      ..repeat();
  }

  @override
  void dispose() {
    _grow.dispose();
    super.dispose();
  }

  /// 0 at the pot, 1 once the canopy is inked. Holds, then the stroke fades.
  double _reveal(double t) {
    const growEnd = 0.62;
    if (t < growEnd) {
      return KMotion.drawCurve.transform(t / growEnd);
    }
    return 1;
  }

  double _opacity(double t) {
    const fadeStart = 0.78;
    if (t < fadeStart) return 1;
    final u = (t - fadeStart) / (1 - fadeStart);
    return 1 - KMotion.idleFadeCurve.transform(u);
  }

  @override
  Widget build(BuildContext context) {
    final mark = BonsaiMark(size: KodamaLoadingView.size, gold: widget.gold);
    final reduceMotion = MediaQuery.disableAnimationsOf(context);

    return Semantics(
      label: 'Loading',
      child: Center(
        child: SizedBox(
          width: KodamaLoadingView.size,
          height: KodamaLoadingView.size,
          child: reduceMotion
              ? mark
              : AnimatedBuilder(
                  animation: _grow,
                  builder: (context, _) {
                    return Stack(
                      fit: StackFit.expand,
                      children: [
                        Opacity(
                          opacity: 0.22,
                          child: BonsaiMark(
                            size: KodamaLoadingView.size,
                            gold: widget.gold,
                          ),
                        ),
                        Opacity(
                          opacity: _opacity(_grow.value),
                          child: ClipRect(
                            clipper: _RiseClipper(_reveal(_grow.value)),
                            child: mark,
                          ),
                        ),
                      ],
                    );
                  },
                ),
        ),
      ),
    );
  }
}

/// Reveals the asset from the pot upward. [t] is 0 at the pot floor and
/// 1 when the whole square is shown.
class _RiseClipper extends CustomClipper<Rect> {
  _RiseClipper(this.t);

  final double t;

  @override
  Rect getClip(Size size) {
    final floor = size.height * MarkGeometry.inkBottom;
    final top = floor * (1 - t.clamp(0.0, 1.0));
    return Rect.fromLTRB(0, top, size.width, size.height);
  }

  @override
  bool shouldReclip(covariant _RiseClipper oldClipper) => oldClipper.t != t;
}
