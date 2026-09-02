import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';

import '../service/listen_mode_service.dart';

/// Session-screen mic control for hold-to-talk / tap-to-talk.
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

  @override
  State<ListenButton> createState() => _ListenButtonState();
}

class _ListenButtonState extends State<ListenButton> {
  int? _pointer;

  @override
  void dispose() {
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
    final colors = context.aColors;
    final effects = context.aEffects;

    final fill = !widget.enabled
        ? colors.textTertiary
        : widget.armed
            ? colors.accentMuted
            : colors.accent;

    final circle = AnimatedContainer(
      duration: const Duration(milliseconds: 150),
      width: widget.armed ? 140 : 120,
      height: widget.armed ? 140 : 120,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: fill,
        boxShadow: (widget.enabled && !widget.armed) ? effects.accentGlow : null,
      ),
      child: Icon(
        widget.armed ? Icons.mic : Icons.mic_none,
        size: 48,
        color: colors.textOnAccent,
      ),
    );

    final label = widget.mode == ListenMode.hold ? 'Hold to talk' : 'Tap to talk';

    if (widget.mode == ListenMode.hold) {
      return Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: _onPointerDown,
        child: Semantics(
          button: true,
          enabled: widget.enabled,
          label: label,
          child: circle,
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
        child: circle,
      ),
    );
  }
}
