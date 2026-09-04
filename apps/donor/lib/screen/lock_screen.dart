import 'dart:math' as math;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import '../ui/enso_painter.dart';
import '../ui/hold_gesture.dart';
import '../ui/motion.dart';

/// The gate in front of every session. Stands in for tapping the physical
/// NFC-enabled bonsai device: press and hold the K, and the ensō ring
/// fills in around the mark as the hold progresses. Completing the
/// hold *is* the unlock — there is nothing to tap twice.
///
/// At rest, a faint ring starts as a short rotating tick around the K,
/// then draws itself closed like a single unhurried brush stroke, lingers,
/// fades back out, then redraws — an ambient invitation to press. Holding
/// freezes that cycle and crosses over into a progress ring that fills in
/// as the hold completes.
/// Finishing the hold transforms the K into the full "KODAMA" wordmark,
/// centered on screen, before the session actually unlocks.
///
/// Below the mark, the presence being woken is named as first-class
/// identity (not debug chrome). Tapping the name re-opens the chooser.
class LockScreen extends StatefulWidget {
  const LockScreen({
    super.key,
    required this.onUnlock,
    this.topRight,
    this.presenceName,
    this.houseLabel,
    this.onChangePresence,
  });

  final VoidCallback onUnlock;

  /// Optional icon-only affordances (e.g. Knowledge Base, the debug
  /// entry point) shown in the top-right corner.
  final Widget? topRight;

  /// Display name of the presence that a completed hold will wake.
  final String? presenceName;

  /// Quiet house label under the name (`Here` / `Dev` / `Prod`).
  final String? houseLabel;

  /// Opens the presence chooser. The name cluster is the affordance.
  final VoidCallback? onChangePresence;

  @override
  State<LockScreen> createState() => _LockScreenState();
}

class _LockScreenState extends State<LockScreen>
    with TickerProviderStateMixin {
  static const _markAsset = 'assets/brand/kodama_mark_transparent.png';
  static const _markBoxSize = 220.0;
  static const _markImageSize = 180.0;

  /// Fraction of the hold [progress] over which the idle ring crossfades
  /// into the hold-progress ring, and vice-versa on early release.
  static const _holdFadeThreshold = 0.15;

  /// Visible length of the idle tick while it is still spinning, before
  /// the stroke grows into a closed ring.
  static const _idleStartSweep = 0.14;

  /// Fraction of the idle draw spent as a rotating tick. The rest of the
  /// draw grows that tick into a fully closed circle.
  static const _idleSpinFraction = 0.45;

  late final AnimationController _breath = AnimationController(
    vsync: this,
    duration: KMotion.breath,
  )..repeat(reverse: true);

  /// Drives the idle ring's spin-then-draw-then-fade cycle around the K
  /// mark: a short tick rotates into place, the stroke closes into a
  /// ring, lingers, fades back out, then redraws from nothing.
  late final AnimationController _ensoCycle = AnimationController(
    vsync: this,
    duration: KMotion.idleDraw + KMotion.idleFade,
  )..repeat();

  /// Fraction of [_ensoCycle]'s lap spent drawing the ring on, before it
  /// starts fading back out.
  static final _idleDrawFraction = KMotion.idleDraw.inMilliseconds /
      (KMotion.idleDraw + KMotion.idleFade).inMilliseconds;

  /// One-shot: plays once the hold completes, morphing the K mark into the
  /// "KODAMA" wordmark before the screen actually unlocks.
  late final AnimationController _wordmark = AnimationController(
    vsync: this,
    duration: KMotion.wordmark,
  );

  bool _wasHolding = false;
  double _frozenCycleT = 0;
  double _holdProgress = 0;

  @override
  void dispose() {
    _breath.dispose();
    _ensoCycle.dispose();
    _wordmark.dispose();
    super.dispose();
  }

  void _onHoldComplete() {
    _wordmark.forward(from: 0).whenComplete(widget.onUnlock);
  }

  double get _identityOpacity {
    final wordmarkT = KMotion.wordmarkCurve.transform(_wordmark.value);
    return (1 - wordmarkT) * (1 - _holdProgress);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: KodamaColors.background,
      body: SafeArea(
        child: Stack(
          children: [
            Center(
              child: HoldToTrigger(
                onComplete: _onHoldComplete,
                onProgress: (p) {
                  if (p == _holdProgress) return;
                  setState(() => _holdProgress = p);
                },
                builder: (context, progress) {
                  final holding = progress > 0;
                  if (holding && !_wasHolding) {
                    _frozenCycleT = _ensoCycle.value;
                  }
                  _wasHolding = holding;

                  return AnimatedBuilder(
                    animation: Listenable.merge(
                      [_breath, _ensoCycle, _wordmark],
                    ),
                    builder: (context, _) {
                      // Recomputed every tick (not just when the hold
                      // progress changes) so the idle ring keeps drawing
                      // and fading via `_ensoCycle` while nothing is being
                      // held; holding pauses it mid-cycle instead of
                      // letting it jump on release.
                      final cycleT =
                          holding ? _frozenCycleT : _ensoCycle.value;
                      final drawLinear =
                          (cycleT / _idleDrawFraction).clamp(0.0, 1.0);
                      // A short tick spins for the first stretch of the
                      // draw, then eases into a fully closed ring. The
                      // existing fade phase still lingers on the closed
                      // circle before dissolving.
                      final spinT = (1 -
                              (drawLinear / _idleSpinFraction).clamp(0.0, 1.0));
                      final idleSpin = 2 *
                          math.pi *
                          1.5 *
                          Curves.easeOutCubic.transform(spinT);
                      final growT = ((drawLinear - _idleSpinFraction) /
                              (1 - _idleSpinFraction))
                          .clamp(0.0, 1.0);
                      final idleSweep = _idleStartSweep +
                          (1 - _idleStartSweep) *
                              KMotion.idleDrawCurve.transform(growT);
                      final idleFadeT = KMotion.idleFadeCurve.transform(
                        ((cycleT - _idleDrawFraction) /
                                (1 - _idleDrawFraction))
                            .clamp(0.0, 1.0),
                      );
                      final idleStrokeFade = 1 - idleFadeT;

                      final idleRingOpacity = holding
                          ? (1 - (progress / _holdFadeThreshold).clamp(0.0, 1.0))
                          : 1.0;
                      final holdRingOpacity =
                          (progress / _holdFadeThreshold).clamp(0.0, 1.0);

                      final breathValue = (_breath.value * 2 - 1).abs();
                      final markScale = 1 + 0.02 * (1 - breathValue);

                      final wordmarkT = KMotion.wordmarkCurve.transform(
                        _wordmark.value,
                      );

                      return SizedBox(
                        width: _markBoxSize,
                        height: _markBoxSize,
                        child: Stack(
                          alignment: Alignment.center,
                          fit: StackFit.expand,
                          children: [
                            // Idle ring — starts as a short rotating tick,
                            // then draws itself closed, lingers, and fades
                            // before redrawing from nothing.
                            Opacity(
                              opacity: idleRingOpacity *
                                  idleStrokeFade *
                                  (1 - wordmarkT),
                              child: CustomPaint(
                                painter: EnsoPainter(
                                  color: KodamaColors.accent
                                      .withValues(alpha: 0.35),
                                  sweep: idleSweep,
                                  gapWidth: 0,
                                  gapRotation: idleSpin,
                                  strokeWidth: 3,
                                ),
                              ),
                            ),
                            // Progress ring — fills in as the hold
                            // completes; crossfades in over the idle ring
                            // and closes fully at the end of the hold.
                            Opacity(
                              opacity: holdRingOpacity * (1 - wordmarkT),
                              child: CustomPaint(
                                painter: EnsoPainter(
                                  color: KodamaColors.accent.withValues(
                                    alpha: 0.4 + 0.6 * progress,
                                  ),
                                  sweep: progress,
                                  gapWidth: 0,
                                  gapRotation: 0,
                                  strokeWidth: 3,
                                ),
                              ),
                            ),
                            // The K mark, folding away into the wordmark
                            // once the hold completes.
                            Opacity(
                              opacity: 1 - wordmarkT,
                              child: Transform.scale(
                                scale: markScale * (1 - 0.15 * wordmarkT),
                                child: Image.asset(
                                  _markAsset,
                                  width: _markImageSize,
                                  height: _markImageSize,
                                  fit: BoxFit.contain,
                                ),
                              ),
                            ),
                            // The full "KODAMA" wordmark, fading and
                            // scaling in as the K transforms.
                            Opacity(
                              opacity: wordmarkT,
                              child: Transform.scale(
                                scale: 0.92 + 0.08 * wordmarkT,
                                child: Text(
                                  'KODAMA',
                                  style: GoogleFonts.cinzel(
                                    color: KodamaColors.mark,
                                    fontSize: 32,
                                    fontWeight: FontWeight.w600,
                                    letterSpacing: 8,
                                  ),
                                ),
                              ),
                            ),
                          ],
                        ),
                      );
                    },
                  );
                },
              ),
            ),
            if (widget.presenceName != null && widget.presenceName!.isNotEmpty)
              Positioned(
                left: 0,
                right: 0,
                // Fixed clearance from the safe-area edge rather than a
                // fraction of screen height, so the identity cluster reads
                // as its own zone — not an appendage of the hold circle —
                // with consistent breathing room across device sizes.
                bottom: 40,
                child: Center(
                  child: AnimatedBuilder(
                    animation: _wordmark,
                    builder: (context, _) => Opacity(
                      opacity: _identityOpacity,
                      child: _IdentityCluster(
                        name: widget.presenceName!,
                        house: widget.houseLabel,
                        onTap: widget.onChangePresence,
                      ),
                    ),
                  ),
                ),
              ),
            if (widget.topRight != null)
              Positioned(top: 8, right: 8, child: widget.topRight!),
          ],
        ),
      ),
    );
  }
}

class _IdentityCluster extends StatelessWidget {
  const _IdentityCluster({
    required this.name,
    this.house,
    this.onTap,
  });

  final String name;
  final String? house;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 32, vertical: 12),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              name,
              textAlign: TextAlign.center,
              style: GoogleFonts.cinzel(
                color: KodamaColors.mark,
                fontSize: 20,
                fontWeight: FontWeight.w500,
                letterSpacing: 1.4,
              ),
            ),
            if (house != null && house!.isNotEmpty) ...[
              const SizedBox(height: 6),
              Text(
                house!,
                style: GoogleFonts.sourceSans3(
                  color: KodamaColors.accent.withValues(alpha: 0.45),
                  fontSize: 12,
                  letterSpacing: 1.8,
                  fontWeight: FontWeight.w500,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}
