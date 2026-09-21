import 'dart:math' as math;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import 'enso_brush_painter.dart';
import 'hold_gesture.dart';
import 'mark/mark_geometry.dart';
import 'mark/stardust_sphere_painter.dart';
import 'motion.dart';
import 'presence/presence_clock.dart';
import 'presence/presence_mood.dart';
import 'washi_paper.dart';

/// The gate in front of every session. Stands in for tapping the physical
/// NFC-enabled bonsai: press and hold the tree, and the ensō ring fills
/// in around it as the hold progresses. Completing the hold *is* the
/// unlock — there is nothing to tap twice.
///
/// At rest a brush stroke plants and extends toward an open ensō, fades,
/// then redraws — an ambient invitation to press. Holding freezes that
/// cycle and crosses over into the same brush, filling in as the hold
/// completes.
/// Finishing the hold lets the ensō dry, keeps the tree, and briefly
/// writes "KODAMA" underneath before the stardust takes over and the
/// session actually unlocks.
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
    this.gold = false,
  });

  final VoidCallback onUnlock;

  /// Gold tree raster (listener) instead of parchment.
  final bool gold;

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
  /// Canvas for the ensō — larger than the tree so a thick fude stroke
  /// still has air around the mark.
  static const _markBoxSize = 256.0;

  /// The tree itself. Must not share [StackFit.expand] with the ring, or
  /// growing the canvas also scales the mark.
  static const _markImageSize = MarkGeometry.markSize;

  /// Halo radius as a fraction of the paint box. Larger than the tree so
  /// the hold ring reads as a circle around it, not a tight collar.
  static const _ringRadiusFactor = 0.50;

  /// Fraction of the hold [progress] over which the idle ring crossfades
  /// into the hold-progress ring, and vice-versa on early release.
  static const _holdFadeThreshold = 0.15;

  static final _cycleDuration =
      KMotion.idleSeek +
      KMotion.idleDraw +
      KMotion.idleLinger +
      KMotion.idleFade;

  static final _cycleMs = _cycleDuration.inMilliseconds;

  static final _seekFraction = KMotion.idleSeek.inMilliseconds / _cycleMs;

  static final _drawFraction = KMotion.idleDraw.inMilliseconds / _cycleMs;

  static final _fadeStart =
      _seekFraction +
      _drawFraction +
      KMotion.idleLinger.inMilliseconds / _cycleMs;

  static final _wordmarkDuration =
      KMotion.wordmarkFade + KMotion.wordmark + KMotion.wordmarkFade;

  static final _wordmarkMs = _wordmarkDuration.inMilliseconds.toDouble();
  static final _fadeMs = KMotion.wordmarkFade.inMilliseconds.toDouble();
  static final _holdMs = KMotion.wordmark.inMilliseconds.toDouble();

  /// Seek (choose a plant) → draw → linger → fade.
  /// Holding freezes the lap mid-cycle. Nothing is drawn during seek.
  late final AnimationController _ensoCycle = AnimationController(
    vsync: this,
    duration: _cycleDuration,
  )..repeat();

  /// One-shot after the hold: ensō dries, "KODAMA" fades in under the
  /// tree, holds, fades out, stardust ramps, then unlock.
  late final AnimationController _wordmark =
      AnimationController(vsync: this, duration: _wordmarkDuration)
        ..addStatusListener((status) {
          if (status == AnimationStatus.completed) widget.onUnlock();
        });

  bool _wasHolding = false;
  double _frozenCycleT = 0;
  int _frozenSeed = 0;
  double _holdProgress = 0;
  SessionMood _stardustMood = SessionMood.dormant;

  @override
  void dispose() {
    _ensoCycle.dispose();
    _wordmark.dispose();
    super.dispose();
  }

  void _onHoldComplete() {
    setState(() => _stardustMood = SessionMood.waking);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) setState(() => _stardustMood = SessionMood.idle);
    });
    _wordmark.forward(from: 0);
  }

  double get _liveElapsedMs {
    final elapsed = _ensoCycle.lastElapsedDuration;
    if (elapsed != null) return elapsed.inMilliseconds.toDouble();
    return _ensoCycle.value * _cycleMs;
  }

  int get _liveSeed => _liveElapsedMs ~/ _cycleMs;

  /// 0..1 how far the complete-beat has revealed stardust and retired the
  /// ensō. Stays at 1 while "KODAMA" fades out.
  double _reveal(double t) => (t * _wordmarkMs / _fadeMs).clamp(0.0, 1.0);

  /// Opacity of the title under the tree: fade in, hold, fade out.
  double _kodamaOpacity(double t) {
    final ms = t * _wordmarkMs;
    final double raw;
    if (ms <= _fadeMs) {
      raw = ms / _fadeMs;
    } else if (ms <= _fadeMs + _holdMs) {
      raw = 1;
    } else {
      raw = 1 - (ms - _fadeMs - _holdMs) / _fadeMs;
    }
    return KMotion.wordmarkCurve.transform(raw.clamp(0.0, 1.0));
  }

  double get _identityOpacity {
    final reveal = _reveal(_wordmark.value);
    return (1 - reveal) * (1 - _holdProgress);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: Colors.transparent,
      body: Stack(
        children: [
          const WashiPaper(),
          SafeArea(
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
                        _frozenSeed = _liveSeed;
                      }
                      _wasHolding = holding;

                      return AnimatedBuilder(
                        animation: Listenable.merge([_ensoCycle, _wordmark]),
                        builder: (context, _) {
                          // Recomputed every tick so the idle ring keeps
                          // seeking / drawing / fading while nothing is held;
                          // holding pauses mid-cycle instead of jumping.
                          final cycleT = holding
                              ? _frozenCycleT
                              : _ensoCycle.value;
                          final seeking = cycleT < _seekFraction;
                          final seed = holding ? _frozenSeed : _liveSeed;
                          // A fresh place on the ring each lap, held for the
                          // whole stroke so the plant doesn't crawl.
                          final spin =
                              math.sin(seed * 12.9898 + 4.141) * 43758.5453;
                          final startAngle =
                              2 * math.pi * (spin - spin.floorToDouble());
                          final drawCurve = SwordDrawCurve.forSeed(seed);

                          final double idleSweep;
                          if (seeking) {
                            idleSweep = 0;
                          } else if (cycleT < _fadeStart) {
                            final drawT =
                                ((cycleT - _seekFraction) / _drawFraction)
                                    .clamp(0.0, 1.0);
                            idleSweep = drawCurve.transform(drawT);
                          } else {
                            idleSweep = 1;
                          }
                          final idleFadeT = KMotion.idleFadeCurve.transform(
                            ((cycleT - _fadeStart) / (1 - _fadeStart)).clamp(
                              0.0,
                              1.0,
                            ),
                          );
                          final idleStrokeFade = 1 - idleFadeT;

                          final idleRingOpacity = holding
                              ? (1 -
                                    (progress / _holdFadeThreshold).clamp(
                                      0.0,
                                      1.0,
                                    ))
                              : 1.0;
                          final holdRingOpacity =
                              (progress / _holdFadeThreshold).clamp(0.0, 1.0);

                          final reveal = _reveal(_wordmark.value);
                          final kodamaOpacity = _kodamaOpacity(_wordmark.value);

                          final idleColor = Color.lerp(
                            KodamaColors.brand,
                            KodamaColors.accent,
                            0.62,
                          )!.withValues(alpha: 0.55);
                          const strokeWidth = 3.0;
                          final bump = drawCurve.bump;
                          EnsoBrushPainter brush({
                            required Color color,
                            required double sweep,
                            double dry = 0,
                            double? flickT,
                            double gapScale = 1,
                            double mottle = 0.3,
                          }) => EnsoBrushPainter(
                            color: color,
                            sweep: sweep,
                            startAngle: startAngle,
                            strokeWidth: strokeWidth,
                            seed: seed,
                            radiusFactor: _ringRadiusFactor,
                            dry: dry,
                            flickT: flickT,
                            gapScale: gapScale,
                            mottle: mottle,
                          );

                          return SizedBox(
                            width: _markBoxSize,
                            height: _markBoxSize,
                            child: Stack(
                              clipBehavior: Clip.none,
                              alignment: Alignment.center,
                              children: [
                                Positioned.fill(
                                  child: Opacity(
                                    opacity:
                                        idleRingOpacity *
                                        idleStrokeFade *
                                        (1 - reveal),
                                    child: RepaintBoundary(
                                      child: CustomPaint(
                                        painter: brush(
                                          color: idleColor,
                                          sweep: idleSweep,
                                          dry: idleFadeT,
                                        ),
                                      ),
                                    ),
                                  ),
                                ),
                                if (holdRingOpacity > 0)
                                  Positioned.fill(
                                    child: Opacity(
                                      opacity: holdRingOpacity * (1 - reveal),
                                      child: RepaintBoundary(
                                        child: CustomPaint(
                                          painter: brush(
                                            // Saturates by opacity plus a
                                            // small warm lift, never toward
                                            // parchment: a white ring reads
                                            // as light, not ink.
                                            color:
                                                Color.lerp(
                                                  KodamaColors.accent,
                                                  KodamaColors.mark,
                                                  0.22 * progress,
                                                )!.withValues(
                                                  alpha: 0.6 + 0.4 * progress,
                                                ),
                                            sweep: drawCurve.transform(
                                              progress,
                                            ),
                                            flickT: progress > bump
                                                ? bump
                                                : null,
                                            gapScale: progress < 0.88
                                                ? 1.0
                                                : 1 -
                                                      ((progress - 0.88) / 0.12)
                                                          .clamp(0.0, 1.0),
                                            // Gold leaf as the hold fills.
                                            mottle: 0.5 + 0.5 * progress,
                                          ),
                                        ),
                                      ),
                                    ),
                                  )
                                else
                                  const SizedBox.shrink(),
                                SizedBox(
                                  width: _markImageSize,
                                  height: _markImageSize,
                                  child: PresenceClock(
                                    mood: _stardustMood,
                                    builder: (context, frame) => BonsaiStardust(
                                      frame: frame,
                                      size: _markImageSize,
                                      gold: widget.gold,
                                      opacity: reveal,
                                    ),
                                  ),
                                ),
                                if (kodamaOpacity > 0.01)
                                  Positioned(
                                    top: _markBoxSize + 8,
                                    left: -120,
                                    right: -120,
                                    child: Opacity(
                                      opacity: kodamaOpacity,
                                      child: Text(
                                        'KODAMA',
                                        textAlign: TextAlign.center,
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
                if (widget.presenceName != null &&
                    widget.presenceName!.isNotEmpty)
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
        ],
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
