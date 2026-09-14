import 'package:flutter/material.dart';

import 'motion.dart';

/// A press-and-hold gesture whose progress (0..1) is exposed to [builder] so
/// a visual — the ensō drawing on, or the bonsai folding away — can be
/// driven directly by how long the donor has been holding, rather than a
/// fixed on/off toggle.
///
/// The same wordless gesture drives both "hold to unlock" (lock screen) and
/// "hold to end" (session screen): press, watch the shape complete, and
/// completion *is* the action — no confirmation dialog, no label.
class HoldToTrigger extends StatefulWidget {
  const HoldToTrigger({
    super.key,
    required this.builder,
    required this.onComplete,
    this.duration = KMotion.draw,
    this.onDoubleTap,
    this.onProgress,
  });

  final Widget Function(BuildContext context, double progress) builder;
  final VoidCallback onComplete;
  final Duration duration;

  /// Recognised alongside the hold rather than by a nested detector, which
  /// would lose the gesture arena to the hold's own tap recognizer.
  final VoidCallback? onDoubleTap;

  /// Fired whenever hold progress changes, so siblings (e.g. lock-screen
  /// identity) can fade with the gesture without living inside [builder].
  final ValueChanged<double>? onProgress;

  @override
  State<HoldToTrigger> createState() => _HoldToTriggerState();
}

class _HoldToTriggerState extends State<HoldToTrigger>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: widget.duration,
  );
  bool _fired = false;

  @override
  void initState() {
    super.initState();
    _controller.addStatusListener(_onStatus);
    _controller.addListener(_emitProgress);
  }

  void _emitProgress() {
    widget.onProgress?.call(_controller.value);
  }

  void _onStatus(AnimationStatus status) {
    if (status == AnimationStatus.completed && !_fired) {
      _fired = true;
      widget.onComplete();
    }
  }

  @override
  void dispose() {
    _controller.removeStatusListener(_onStatus);
    _controller.removeListener(_emitProgress);
    _controller.dispose();
    super.dispose();
  }

  void _start() {
    if (_fired) return;
    _controller.forward();
  }

  void _cancel() {
    if (_fired) return;
    _controller.reverse();
  }

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTapDown: (_) => _start(),
      onTapUp: (_) => _cancel(),
      onTapCancel: _cancel,
      onDoubleTap: widget.onDoubleTap,
      child: AnimatedBuilder(
        animation: _controller,
        builder: (context, _) => widget.builder(context, _controller.value),
      ),
    );
  }
}
