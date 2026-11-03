import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import 'enso_brush_painter.dart';
import 'hold_gesture.dart';
import 'mark/mark_geometry.dart';
import 'mark/stardust_sphere_painter.dart';
import 'motion.dart';
import 'paper_theme.dart';
import 'presence/presence_clock.dart';
import 'presence/presence_mood.dart';
import 'screen_scale.dart';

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
///
/// Everything is drawn on cold-press paper in the [PaperPalette] for the
/// nearest [PaperModeScope]: gold leaf on parchment or on forest-deep. The
/// ring and the tree are cut out of the same sheet as the ground.
///
/// When [authorize] is set, a completed hold first asks it (the listener's
/// passkey); the ring stays drawn while it runs, and a refusal lets the ring
/// fall back so the hold can start again.
///
/// On a large screen the ring and the tree grow with it.
class LockScreen extends StatefulWidget {
  const LockScreen({
    super.key,
    required this.onUnlock,
    this.presenceName,
    this.houseLabel,
    this.onChangePresence,
    this.authorize,
    this.onHoldStart,
    this.message,
  });

  final VoidCallback onUnlock;

  /// Asked when the hold completes, before the wordmark beat. Returns
  /// whether to unlock. A throw counts as a refusal.
  final Future<bool> Function()? authorize;

  /// The hold has just started: a chance to get [authorize] ready.
  final VoidCallback? onHoldStart;

  /// A quiet line under the tree, e.g. why the last unlock was refused.
  final String? message;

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

  /// On a large screen the ring grows until it spans this much of the
  /// short side. A phone is unchanged.
  static final _growMark = GrowWithSpace.toFraction(
    markSize: _markBoxSize,
    fraction: 0.6,
  );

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

  final _markKey = GlobalKey();

  bool _wasHolding = false;
  double _frozenCycleT = 0;
  int _frozenSeed = 0;
  double _holdProgress = 0;
  SessionMood _stardustMood = SessionMood.dormant;

  /// Bumped when [LockScreen.authorize] refuses, so a fresh hold starts.
  int _holdGeneration = 0;

  @override
  void dispose() {
    _ensoCycle.dispose();
    _wordmark.dispose();
    super.dispose();
  }

  Future<void> _onHoldComplete() async {
    final authorize = widget.authorize;
    if (authorize != null) {
      bool ok;
      try {
        ok = await authorize();
      } catch (_) {
        ok = false;
      }
      if (!mounted) return;
      if (!ok) {
        setState(() {
          _holdGeneration++;
          _holdProgress = 0;
          _wasHolding = false;
        });
        return;
      }
    }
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

  /// 0..1 how far the completed ensō has dried into the paper. Slower than
  /// [_reveal]: it sinks in while "KODAMA" is shown.
  double _dryAfterHold(double t) =>
      (t * _wordmarkMs / (_fadeMs + _holdMs)).clamp(0.0, 1.0);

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
      body: PaperSurface(
        child: Builder(
          builder: (context) => _body(PaperSheet.maybeOf(context)!),
        ),
      ),
    );
  }

  Widget _body(PaperSheet sheet) {
    final palette = sheet.palette;
    final paper = sheet.inkFor(_markKey);
    return SafeArea(
      child: Stack(
        children: [
          GrowWithSpace(
            scaleFor: _growMark,
            child: Center(
              child: HoldToTrigger(
                key: ValueKey(_holdGeneration),
                onComplete: _onHoldComplete,
                onProgress: (p) {
                  if (p == _holdProgress) return;
                  if (_holdProgress == 0 && p > 0) widget.onHoldStart?.call();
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
                      final cycleT = holding ? _frozenCycleT : _ensoCycle.value;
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
                        final drawT = ((cycleT - _seekFraction) / _drawFraction)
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
                                (progress / _holdFadeThreshold).clamp(0.0, 1.0))
                          : 1.0;
                      final holdRingOpacity = (progress / _holdFadeThreshold)
                          .clamp(0.0, 1.0);

                      final reveal = _reveal(_wordmark.value);
                      final dried = _dryAfterHold(_wordmark.value);
                      final kodamaOpacity = _kodamaOpacity(_wordmark.value);

                      // Leaf in both papers; the invitation is a touch
                      // quieter than the hold that answers it.
                      final idleColor = palette.ring.withValues(alpha: 0.82);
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
                        paper: paper,
                      );

                      return SizedBox(
                        key: _markKey,
                        width: _markBoxSize,
                        height: _markBoxSize,
                        child: Stack(
                          clipBehavior: Clip.none,
                          alignment: Alignment.center,
                          children: [
                            // On paper the ink dries into the sheet
                            // (see InkBrush.stroke); flat ink can only
                            // fade.
                            Positioned.fill(
                              child: Opacity(
                                opacity: paper != null
                                    ? idleRingOpacity
                                    : idleRingOpacity *
                                          idleStrokeFade *
                                          (1 - reveal),
                                child: RepaintBoundary(
                                  child: CustomPaint(
                                    painter: brush(
                                      color: idleColor,
                                      sweep: idleSweep,
                                      dry: math.max(idleFadeT, dried),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                            if (holdRingOpacity > 0)
                              Positioned.fill(
                                child: Opacity(
                                  opacity: paper != null
                                      ? holdRingOpacity
                                      : holdRingOpacity * (1 - reveal),
                                  child: RepaintBoundary(
                                    child: CustomPaint(
                                      painter: brush(
                                        color: palette.ring.withValues(
                                          alpha: 0.88 + 0.12 * progress,
                                        ),
                                        sweep: drawCurve.transform(progress),
                                        dry: dried,
                                        flickT: progress > bump ? bump : null,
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
                                  gold: true,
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
                                      color: palette.text,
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
          ),
          if (widget.message != null && widget.message!.isNotEmpty)
            Positioned(
              left: 32,
              right: 32,
              bottom: 112,
              child: Text(
                widget.message!,
                textAlign: TextAlign.center,
                style: GoogleFonts.sourceSans3(
                  color: palette.text.withValues(alpha: 0.7),
                  fontSize: 13,
                  letterSpacing: 0.4,
                ),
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
                      palette: palette,
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _IdentityCluster extends StatelessWidget {
  const _IdentityCluster({
    required this.name,
    required this.palette,
    this.house,
    this.onTap,
  });

  final String name;
  final String? house;
  final VoidCallback? onTap;
  final PaperPalette palette;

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
                color: palette.text,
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
                  color: palette.text.withValues(alpha: 0.45),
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
