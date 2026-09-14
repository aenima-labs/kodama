import 'dart:math' as math;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import 'enso_brush_painter.dart';
import 'hold_gesture.dart';
import 'motion.dart';

/// The gate in front of every session. Stands in for tapping the physical
/// NFC-enabled bonsai device: press and hold the K, and the ensō ring
/// fills in around the mark as the hold progresses. Completing the
/// hold *is* the unlock — there is nothing to tap twice.
///
/// At rest, a point orbits the K, plants, and a brush stroke extends from
/// that origin toward an open ensō, fades, then redraws — an ambient
/// invitation to press. Holding freezes that cycle and crosses over into
/// the same brush, filling in as the hold completes.
/// Finishing the hold transforms the K into the full "KODAMA" wordmark,
/// centered on screen, before the session actually unlocks.
///
/// Below the mark, the presence being woken is named as first-class
/// identity (not debug chrome). Tapping the name re-opens the chooser.
class LockScreen extends StatefulWidget {
  const LockScreen({
    super.key,
    required this.onUnlock,
    this.presenceName,
    this.houseLabel,
    this.onChangePresence,
    this.markAsset = 'assets/brand/kodama_mark_transparent.png',
  });

  final VoidCallback onUnlock;

  /// App-bundle path to the K mark. Resolved against the host app's assets
  /// so donor can keep the D-lockup and listener the plain K/Æ.
  final String markAsset;

  /// Display name of the presence that a completed hold will wake.
  final String? presenceName;

  /// Quiet house label under the name (`Here` / `Dev` / `Prod`).
  final String? houseLabel;

  /// Opens the presence chooser. The name cluster is the affordance.
  final VoidCallback? onChangePresence;

  @override
  State<LockScreen> createState() => _LockScreenState();
}

class _LockScreenState extends State<LockScreen> with TickerProviderStateMixin {
  /// Canvas for the ensō — larger than the K so a thick fude stroke
  /// still has air around the mark.
  static const _markBoxSize = 256.0;
  /// The K itself. Must not share [StackFit.expand] with the ring, or
  /// growing the canvas also scales the mark.
  static const _markImageSize = 180.0;

  /// Halo radius as a fraction of the paint box.
  static const _ringRadiusFactor = 0.40;

  /// Fraction of the hold [progress] over which the idle ring crossfades
  /// into the hold-progress ring, and vice-versa on early release.
  static const _holdFadeThreshold = 0.15;

  static final _cycleDuration = KMotion.idleSeek +
      KMotion.idleDraw +
      KMotion.idleLinger +
      KMotion.idleFade;

  static final _cycleMs = _cycleDuration.inMilliseconds;

  static final _seekFraction = KMotion.idleSeek.inMilliseconds / _cycleMs;

  static final _drawFraction = KMotion.idleDraw.inMilliseconds / _cycleMs;

  static final _fadeStart = _seekFraction +
      _drawFraction +
      KMotion.idleLinger.inMilliseconds / _cycleMs;

  late final AnimationController _breath = AnimationController(vsync: this, duration: KMotion.breath)
    ..repeat(reverse: true);

  /// Seek (rotating point) → plant → draw → linger → fade.
  /// Holding freezes the lap mid-cycle.
  late final AnimationController _ensoCycle = AnimationController(
    vsync: this,
    duration: _cycleDuration,
  )..repeat();

  /// One-shot: plays once the hold completes, morphing the K mark into the
  /// "KODAMA" wordmark before the screen actually unlocks.
  late final AnimationController _wordmark = AnimationController(vsync: this, duration: KMotion.wordmark);

  bool _wasHolding = false;
  double _frozenCycleT = 0;
  double _frozenElapsedMs = 0;
  int _frozenSeed = 0;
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

  double get _liveElapsedMs {
    final elapsed = _ensoCycle.lastElapsedDuration;
    if (elapsed != null) return elapsed.inMilliseconds.toDouble();
    return _ensoCycle.value * _cycleMs;
  }

  int get _liveSeed => _liveElapsedMs ~/ _cycleMs;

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
                    _frozenElapsedMs = _liveElapsedMs;
                    _frozenSeed = _liveSeed;
                  }
                  _wasHolding = holding;

                  return AnimatedBuilder(
                    animation: Listenable.merge([_breath, _ensoCycle, _wordmark]),
                    builder: (context, _) {
                      // Recomputed every tick so the idle ring keeps
                      // seeking / drawing / fading while nothing is held;
                      // holding pauses mid-cycle instead of jumping.
                      final cycleT = holding ? _frozenCycleT : _ensoCycle.value;
                      final elapsedMs =
                          holding ? _frozenElapsedMs : _liveElapsedMs;
                      final seekMs = KMotion.idleSeek.inMilliseconds.toDouble();
                      final seeking = cycleT < _seekFraction;
                      // Continuous orbit at one turn per seek — does not
                      // reset to 12 o'clock each lap. While seeking, the
                      // tip follows it; once planted, the origin is frozen
                      // at where the orbit was at the end of this lap's seek.
                      final double startAngle;
                      if (seeking) {
                        startAngle =
                            -math.pi / 2 + 2 * math.pi * (elapsedMs / seekMs);
                      } else {
                        final cycleStartMs =
                            (elapsedMs ~/ _cycleMs) * _cycleMs;
                        final plantMs = cycleStartMs + seekMs;
                        startAngle =
                            -math.pi / 2 + 2 * math.pi * (plantMs / seekMs);
                      }
                      final seed = holding ? _frozenSeed : _liveSeed;
                      final drawCurve = SwordDrawCurve.forSeed(seed);

                      final double idleSweep;
                      if (seeking) {
                        idleSweep = 0;
                      } else if (cycleT < _fadeStart) {
                        final drawT =
                            ((cycleT - _seekFraction) / _drawFraction).clamp(0.0, 1.0);
                        idleSweep = drawCurve.transform(drawT);
                      } else {
                        idleSweep = 1;
                      }
                      final idleFadeT = KMotion.idleFadeCurve.transform(
                        ((cycleT - _fadeStart) / (1 - _fadeStart)).clamp(0.0, 1.0),
                      );
                      final idleStrokeFade = 1 - idleFadeT;

                      final idleRingOpacity =
                          holding ? (1 - (progress / _holdFadeThreshold).clamp(0.0, 1.0)) : 1.0;
                      final holdRingOpacity = (progress / _holdFadeThreshold).clamp(0.0, 1.0);

                      final breathValue = (_breath.value * 2 - 1).abs();
                      final markScale = 1 + 0.02 * (1 - breathValue);

                      final wordmarkT = KMotion.wordmarkCurve.transform(_wordmark.value);

                      final idleColor = KodamaColors.accent.withValues(alpha: 0.35);
                      const strokeWidth = 3.0;
                      EnsoBrushPainter brush({
                        required Color color,
                        required double sweep,
                        required bool paintTip,
                      }) =>
                          EnsoBrushPainter(
                            color: color,
                            sweep: sweep,
                            startAngle: startAngle,
                            strokeWidth: strokeWidth,
                            seed: seed,
                            paintTip: paintTip,
                            radiusFactor: _ringRadiusFactor,
                          );

                      return SizedBox(
                        width: _markBoxSize,
                        height: _markBoxSize,
                        child: Stack(
                          alignment: Alignment.center,
                          children: [
                            Positioned.fill(
                              child: Opacity(
                                opacity: idleRingOpacity * idleStrokeFade * (1 - wordmarkT),
                                child: CustomPaint(
                                  painter: brush(
                                    color: idleColor,
                                    sweep: idleSweep,
                                    paintTip: seeking,
                                  ),
                                ),
                              ),
                            ),
                            Positioned.fill(
                              child: Opacity(
                                opacity: holdRingOpacity * (1 - wordmarkT),
                                child: CustomPaint(
                                  painter: brush(
                                    color: KodamaColors.accent.withValues(
                                      alpha: 0.4 + 0.6 * progress,
                                    ),
                                    sweep: drawCurve.transform(progress),
                                    paintTip: false,
                                  ),
                                ),
                              ),
                            ),
                            Opacity(
                              opacity: 1 - wordmarkT,
                              child: SizedBox(
                                width: _markImageSize,
                                height: _markImageSize,
                                child: Transform.scale(
                                  scale: markScale * (1 - 0.15 * wordmarkT),
                                  child: Image.asset(
                                    widget.markAsset,
                                    width: _markImageSize,
                                    height: _markImageSize,
                                    fit: BoxFit.contain,
                                    alignment: Alignment.center,
                                    errorBuilder: (context, error, stack) =>
                                        const SizedBox.shrink(),
                                  ),
                                ),
                              ),
                            ),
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
            ],
          ),
        ),
    );
  }
}

class _IdentityCluster extends StatelessWidget {
  const _IdentityCluster({required this.name, this.house, this.onTap});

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
