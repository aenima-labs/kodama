import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';

import '../service/listen_mode_service.dart';

/// Bottom-center mic control for hold-to-talk / tap-to-talk.
///
/// Hidden by the parent when [ListenMode] is auto. Sits above
/// [HoldToTrigger] in the session [Stack] so the listen gesture
/// does not also start hold-to-end.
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
    final fill = !widget.enabled
        ? KodamaColors.mark.withValues(alpha: 0.18)
        : widget.armed
            ? KodamaColors.accent
            : KodamaColors.mark.withValues(alpha: 0.28);
    final icon = widget.armed ? Icons.mic : Icons.mic_none;

    final circle = AnimatedContainer(
      duration: const Duration(milliseconds: 150),
      width: widget.armed ? 88 : 76,
      height: widget.armed ? 88 : 76,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: fill,
      ),
      child: Icon(icon, size: 36, color: KodamaColors.background),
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
