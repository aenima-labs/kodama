import 'dart:ui' show SemanticsHitTestBehavior;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../client/listen_mode_service.dart';
import 'listen_button_position.dart';
import 'web_primary_button.dart';

/// Test hook for the web "button still physically down" check.
///
/// Null follows the platform. Tests set this so a synthesized pointer-up
/// can be ignored the way a trackpad's `buttons: 0` move is ignored on web.
@visibleForTesting
bool? debugListenButtonPlatformDown;

/// Bottom-left mic control for hold-to-talk / tap-to-talk.
///
/// Hidden by the parent when [ListenMode] is auto. Sits above
/// [HoldToTrigger] in the session [Stack] so the listen gesture
/// does not also start hold-to-end.
///
/// A solid parchment disc on the forest ground — the idle fill used to be
/// ~28% parchment with a forest-colored icon, which vanished into the
/// presence visual.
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

  static const idleSize = 76.0;
  static const armedSize = 88.0;

  /// Space screens should leave at the bottom so this control (circle +
  /// overlay padding) does not cover the last widget when it sits in the
  /// default lower-left slot.
  static const overlayClearance = 120.0;

  static double sizeFor({required bool armed}) => armed ? armedSize : idleSize;

  @override
  State<ListenButton> createState() => _ListenButtonState();
}

class _ListenButtonState extends State<ListenButton>
    with SingleTickerProviderStateMixin {
  int? _pointer;
  bool _menuSuppressed = false;
  WebPrimaryRelease? _platformRelease;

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
    _untrackPlatformRelease();
    _restoreContextMenu();
    super.dispose();
  }

  bool get _platformStillDown {
    final override = debugListenButtonPlatformDown;
    if (override != null) return override;
    return kIsWeb && webPrimaryButtonDown;
  }

  void _stopTracking() {
    final pointer = _pointer;
    if (pointer == null) return;
    GestureBinding.instance.pointerRouter.removeRoute(pointer, _onRoute);
    _pointer = null;
  }

  void _trackPlatformRelease() {
    ensureWebPrimaryButtonTracker();
    markWebPrimaryButtonDown();
    _platformRelease ??= _onPlatformRelease;
    addWebPrimaryReleaseListener(_platformRelease!);
  }

  void _untrackPlatformRelease() {
    final listener = _platformRelease;
    if (listener == null) return;
    removeWebPrimaryReleaseListener(listener);
  }

  void _suppressContextMenu() {
    if (!kIsWeb || _menuSuppressed) return;
    _menuSuppressed = true;
    BrowserContextMenu.disableContextMenu();
  }

  void _restoreContextMenu() {
    if (!_menuSuppressed) return;
    _menuSuppressed = false;
    if (kIsWeb) BrowserContextMenu.enableContextMenu();
  }

  void _finish() {
    if (_pointer == null) return;
    _stopTracking();
    _untrackPlatformRelease();
    _restoreContextMenu();
    widget.onEnd();
  }

  void _onPlatformRelease(int pointerId, String pointerType) {
    if (_pointer == null) return;
    final mouse = pointerType == 'mouse' || pointerType.isEmpty;
    if (!mouse && pointerId != _pointer) return;
    _finish();
  }

  void _onPointerDown(PointerDownEvent event) {
    if (!widget.enabled) return;
    // A secondary click is the context menu, not a hold.
    if (event.buttons != 0 && (event.buttons & kPrimaryButton) == 0) return;
    _stopTracking();
    _pointer = event.pointer;
    GestureBinding.instance.pointerRouter.addRoute(event.pointer, _onRoute);
    _trackPlatformRelease();
    _suppressContextMenu();
    widget.onStart();
  }

  void _onRoute(PointerEvent event) {
    if (event.pointer != _pointer) return;
    if (event is! PointerUpEvent && event is! PointerCancelEvent) return;
    // Web synthesizes an up from a pointermove whose coalesced sample says
    // buttons == 0 while the trackpad is still down. Keep the hold until the
    // browser's own pointerup. A cancel still ends it: the browser will not
    // deliver an up after it takes the gesture.
    if (event is PointerUpEvent && _platformStillDown) return;
    _finish();
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final fill = !widget.enabled
        ? colors.textSecondary
        : widget.armed
        ? colors.accent
        : colors.textPrimary;
    final iconColor = widget.armed
        ? colors.textOnAccent
        : colors.background.withValues(alpha: widget.enabled ? 1 : 0.7);
    final icon = widget.armed ? Icons.mic : Icons.mic_none;
    final label = widget.mode == ListenMode.hold
        ? 'Hold to talk'
        : 'Tap to talk';

    final circle = AnimatedContainer(
      duration: const Duration(milliseconds: 150),
      width: ListenButton.sizeFor(armed: widget.armed),
      height: ListenButton.sizeFor(armed: widget.armed),
      decoration: BoxDecoration(shape: BoxShape.circle, color: fill),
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
                color: colors.accent.withValues(alpha: alpha),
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

    // Fixed box, circle centered, so arming (76 → 88) does not shift the hit
    // target under the pointer. Transparent hit testing keeps the web
    // semantics node out of the pointer path: a role=button overlay there
    // is replaced when the button arms and the browser cancels the hold.
    final face = Semantics(
      button: true,
      enabled: widget.enabled,
      label: label,
      hitTestBehavior: SemanticsHitTestBehavior.transparent,
      child: SizedBox(
        width: ListenButton.armedSize,
        height: ListenButton.armedSize,
        child: Center(child: glowing),
      ),
    );

    if (widget.mode == ListenMode.hold) {
      return Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: _onPointerDown,
        child: face,
      );
    }

    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: widget.enabled
          ? () => widget.armed ? widget.onEnd() : widget.onStart()
          : null,
      child: face,
    );
  }
}

/// Positions [ListenButton] in a [Stack], defaulting to the lower-left, and
/// lets the donor drag it anywhere on screen.
///
/// Must be a direct child of a [Stack]. A pan past touch slop repositions;
/// a press without that movement still hold/taps to talk.
class DraggableListenButton extends StatefulWidget {
  const DraggableListenButton({
    super.key,
    required this.mode,
    required this.armed,
    required this.enabled,
    required this.position,
    required this.onPositionChanged,
    required this.onStart,
    required this.onEnd,
  });

  final ListenMode mode;
  final bool armed;
  final bool enabled;
  final ListenButtonPosition position;
  final ValueChanged<ListenButtonPosition> onPositionChanged;
  final VoidCallback onStart;
  final VoidCallback onEnd;

  @override
  State<DraggableListenButton> createState() => _DraggableListenButtonState();
}

class _DraggableListenButtonState extends State<DraggableListenButton> {
  static const _inset = 20.0;
  static const _bottomInset = 28.0;
  static final _dragSlop = kTouchSlop * 2;

  /// One sample farther than this is a bad web pointer position (a coalesced
  /// event at 0,0), not the donor dragging the mic.
  static const _teleport = 160.0;

  late double _nx = widget.position.nx;
  late double _ny = widget.position.ny;

  bool _dragging = false;
  Offset? _pointerStart;
  Offset? _originTopLeft;

  @override
  void didUpdateWidget(DraggableListenButton oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!_dragging && widget.position != oldWidget.position) {
      _nx = widget.position.nx;
      _ny = widget.position.ny;
    }
  }

  _ListenSlot _slot(BuildContext context) {
    final media = MediaQuery.of(context);
    final size = ListenButton.armedSize;
    final minLeft = media.padding.left + _inset;
    final maxLeft = media.size.width - media.padding.right - _inset - size;
    final minTop = media.padding.top + _inset;
    final maxTop =
        media.size.height - media.padding.bottom - _bottomInset - size;
    return _ListenSlot(
      minLeft: minLeft,
      maxLeft: maxLeft < minLeft ? minLeft : maxLeft,
      minTop: minTop,
      maxTop: maxTop < minTop ? minTop : maxTop,
    );
  }

  void _onPointerDown(PointerDownEvent event) {
    final slot = _slot(context);
    _pointerStart = event.position;
    _originTopLeft = Offset(slot.left(_nx), slot.top(_ny));
    _dragging = false;
  }

  void _onPointerMove(PointerMoveEvent event) {
    final start = _pointerStart;
    final origin = _originTopLeft;
    if (start == null || origin == null) return;
    final delta = event.position - start;
    final slot = _slot(context);
    if (!_dragging && delta.distance > _teleport) {
      _pointerStart = event.position;
      _originTopLeft = Offset(slot.left(_nx), slot.top(_ny));
      return;
    }
    if (!_dragging && delta.distance > _dragSlop) {
      _dragging = true;
    }
    if (!_dragging) return;
    final next = origin + delta;
    setState(() {
      _nx = slot.normalizeX(next.dx);
      _ny = slot.normalizeY(next.dy);
    });
  }

  void _onPointerUp(PointerEvent event) {
    final moved = _dragging;
    _pointerStart = null;
    _originTopLeft = null;
    _dragging = false;
    if (moved) {
      widget.onPositionChanged(ListenButtonPosition(nx: _nx, ny: _ny));
    }
  }

  @override
  Widget build(BuildContext context) {
    final slot = _slot(context);
    return Positioned(
      left: slot.left(_nx),
      top: slot.top(_ny),
      child: Listener(
        behavior: HitTestBehavior.translucent,
        onPointerDown: _onPointerDown,
        onPointerMove: _onPointerMove,
        onPointerUp: _onPointerUp,
        onPointerCancel: _onPointerUp,
        child: Material(
          type: MaterialType.transparency,
          child: ListenButton(
            mode: widget.mode,
            armed: widget.armed,
            enabled: widget.enabled,
            onStart: widget.onStart,
            onEnd: widget.onEnd,
          ),
        ),
      ),
    );
  }
}

class _ListenSlot {
  const _ListenSlot({
    required this.minLeft,
    required this.maxLeft,
    required this.minTop,
    required this.maxTop,
  });

  final double minLeft;
  final double maxLeft;
  final double minTop;
  final double maxTop;

  double left(double nx) => minLeft + nx * (maxLeft - minLeft);

  double top(double ny) => minTop + ny * (maxTop - minTop);

  double normalizeX(double left) => maxLeft == minLeft
      ? 0.0
      : ((left - minLeft) / (maxLeft - minLeft)).clamp(0.0, 1.0);

  double normalizeY(double top) => maxTop == minTop
      ? 1.0
      : ((top - minTop) / (maxTop - minTop)).clamp(0.0, 1.0);
}
