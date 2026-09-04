import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';

import '../service/listen_mode_service.dart';

/// Bottom-center mic control for hold-to-talk / tap-to-talk.
///
/// Hidden by the parent when [ListenMode] is auto. Sits above
/// [HoldToTrigger] in the session [Stack] so the listen gesture
/// does not also start hold-to-end.
///
/// A solid parchment disc on the forest ground — the idle fill used to be
/// ~28% parchment with a forest-colored icon, which vanished into the
/// presence visual. Caption is visible, not semantics-only.
///
/// Glows to invite/confirm interaction, state-appropriately:
/// - Disabled: static, dimmed — no animation.
/// - Enabled, not armed: a slow breathing glow inviting a press.
/// - Armed (actively listening): a brighter, faster pulse confirming Kodama
///   is hearing the donor.
class ListenButton extends StatefulWidget {
  const ListenButton({
    super.key,
    required this.mode,
    required this.armed,
    required this.enabled,
    required this.onStart,
    required this.onEnd,
  });

  final ListenMode mode;
  final bool armed;
  final bool enabled;
  final VoidCallback onStart;
  final VoidCallback onEnd;

  /// Space screens should leave at the bottom so this control (circle +
  /// caption + overlay padding) does not cover the last widget.
  static const overlayClearance = 148.0;

  @override
  State<ListenButton> createState() => _ListenButtonState();
}

class _ListenButtonState extends State<ListenButton>
    with SingleTickerProviderStateMixin {
  int? _pointer;

  static const _armedPulse = Duration(milliseconds: 900);
  static const _idlePulse = Duration(milliseconds: 2400);

  late final AnimationController _pulse = AnimationController(
    vsync: this,
    duration: _durationFor(widget),
  );

  Duration _durationFor(ListenButton w) => w.armed ? _armedPulse : _idlePulse;

  @override
  void initState() {
    super.initState();
    if (widget.enabled) _pulse.repeat(reverse: true);
  }

  @override
  void didUpdateWidget(ListenButton oldWidget) {
    super.didUpdateWidget(oldWidget);
    final duration = _durationFor(widget);
    if (_pulse.duration != duration) {
      _pulse.duration = duration;
    }
    if (widget.enabled && !_pulse.isAnimating) {
      _pulse.repeat(reverse: true);
    } else if (!widget.enabled && _pulse.isAnimating) {
      _pulse.stop();
      _pulse.value = 0;
    }
  }

  @override
  void dispose() {
    _pulse.dispose();
    _stopTracking();
    super.dispose();
  }

  void _stopTracking() {
    final pointer = _pointer;
    if (pointer == null) return;
    GestureBinding.instance.pointerRouter.removeRoute(pointer, _onRoute);
    _pointer = null;
  }

  void _onPointerDown(PointerDownEvent event) {
    if (!widget.enabled) return;
    _stopTracking();
    _pointer = event.pointer;
    GestureBinding.instance.pointerRouter.addRoute(event.pointer, _onRoute);
    widget.onStart();
  }

  void _onRoute(PointerEvent event) {
    if (event.pointer != _pointer) return;
    if (event is PointerUpEvent || event is PointerCancelEvent) {
      _stopTracking();
      widget.onEnd();
    }
  }

  @override
  Widget build(BuildContext context) {
    final fill = !widget.enabled
        ? KodamaColors.mark.withValues(alpha: 0.55)
        : widget.armed
            ? KodamaColors.accent
            : KodamaColors.mark;
    final iconColor = widget.armed
        ? KodamaColors.mark
        : KodamaColors.background.withValues(alpha: widget.enabled ? 1 : 0.7);
    final icon = widget.armed ? Icons.mic : Icons.mic_none;
    final label = widget.mode == ListenMode.hold ? 'Hold to talk' : 'Tap to talk';

    final circle = AnimatedContainer(
      duration: const Duration(milliseconds: 150),
      width: widget.armed ? 88 : 76,
      height: widget.armed ? 88 : 76,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: fill,
      ),
      child: Icon(icon, size: 36, color: iconColor),
    );

    final glowing = AnimatedBuilder(
      animation: _pulse,
      builder: (context, child) {
        final t = _pulse.value;
        if (!widget.enabled) return child!;
        final alpha = widget.armed ? 0.40 + 0.28 * t : 0.22 + 0.18 * t;
        final blur = widget.armed ? 22.0 + 14.0 * t : 16.0 + 10.0 * t;
        return DecoratedBox(
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            boxShadow: [
              BoxShadow(
                color: KodamaColors.accent.withValues(alpha: alpha),
                blurRadius: blur,
                spreadRadius: 2,
              ),
            ],
          ),
          child: child,
        );
      },
      child: circle,
    );

    final body = Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        glowing,
        const SizedBox(height: 8),
        Text(
          label,
          style: TextStyle(
            color: KodamaColors.mark.withValues(alpha: widget.enabled ? 0.9 : 0.45),
            fontSize: 13,
            fontWeight: FontWeight.w500,
          ),
        ),
      ],
    );

    if (widget.mode == ListenMode.hold) {
      return Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: _onPointerDown,
        child: Semantics(
          button: true,
          enabled: widget.enabled,
          label: label,
          child: body,
        ),
      );
    }

    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: widget.enabled
          ? () => widget.armed ? widget.onEnd() : widget.onStart()
          : null,
      child: Semantics(
        button: true,
        enabled: widget.enabled,
        label: label,
        child: body,
      ),
    );
  }
}
