import 'package:flutter/material.dart';

/// A press-and-scale wrapper for custom, non-Material CTAs (e.g. the big
/// circular "Begin"/"Connect"/mic buttons) that need tactile pressed feedback
/// and loading/disabled states without becoming a Material [TextButton].
///
/// ```dart
/// APressable(
///   onTap: _connect,
///   loading: isConnecting,
///   child: _ConnectCircle(),
/// )
/// ```
class APressable extends StatefulWidget {
  const APressable({
    super.key,
    required this.child,
    this.onTap,
    this.onLongPressStart,
    this.onLongPressEnd,
    this.enabled = true,
    this.loading = false,
    this.pressedScale = 0.94,
    this.semanticLabel,
  });

  final Widget child;
  final VoidCallback? onTap;
  final ValueChanged<LongPressStartDetails>? onLongPressStart;
  final ValueChanged<LongPressEndDetails>? onLongPressEnd;
  final bool enabled;
  final bool loading;
  final double pressedScale;
  final String? semanticLabel;

  @override
  State<APressable> createState() => _APressableState();
}

class _APressableState extends State<APressable> {
  bool _pressed = false;

  bool get _interactive =>
      widget.enabled &&
      !widget.loading &&
      (widget.onTap != null ||
          widget.onLongPressStart != null ||
          widget.onLongPressEnd != null);

  void _setPressed(bool value) {
    if (_pressed == value) return;
    setState(() => _pressed = value);
  }

  @override
  Widget build(BuildContext context) {
    final scale = _pressed && _interactive ? widget.pressedScale : 1.0;
    final opacity = widget.enabled ? 1.0 : 0.5;

    Widget content = AnimatedScale(
      scale: scale,
      duration: const Duration(milliseconds: 120),
      curve: Curves.easeOut,
      child: AnimatedOpacity(
        opacity: opacity,
        duration: const Duration(milliseconds: 150),
        child: widget.child,
      ),
    );

    if (widget.loading) {
      content = Stack(
        alignment: Alignment.center,
        children: [
          Opacity(opacity: 0.4, child: content),
          const SizedBox(
            width: 28,
            height: 28,
            child: CircularProgressIndicator(strokeWidth: 2.5),
          ),
        ],
      );
    }

    return Semantics(
      label: widget.semanticLabel,
      button: true,
      enabled: _interactive,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: _interactive ? widget.onTap : null,
        onTapDown: _interactive ? (_) => _setPressed(true) : null,
        onTapUp: _interactive ? (_) => _setPressed(false) : null,
        onTapCancel: _interactive ? () => _setPressed(false) : null,
        onLongPressStart: _interactive
            ? (d) {
                _setPressed(true);
                widget.onLongPressStart?.call(d);
              }
            : null,
        onLongPressEnd: _interactive
            ? (d) {
                _setPressed(false);
                widget.onLongPressEnd?.call(d);
              }
            : null,
        child: content,
      ),
    );
  }
}
