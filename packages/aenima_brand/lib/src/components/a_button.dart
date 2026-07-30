import 'package:flutter/material.dart';

import '../context_ext.dart';

/// Visual style of an [AButton].
enum AButtonVariant {
  /// Filled background using the accent color. Primary action.
  primary,

  /// Filled background using the highlight (copper) color. High-emphasis CTA.
  highlight,

  /// Outline border only — no fill.
  outlined,

  /// Text only — no border or fill.
  ghost,
}

/// Size tier of an [AButton].
enum AButtonSize {
  small,
  medium,
  large,
}

/// Aenima Labs design-system button.
///
/// Styled purely from [AenimaColors] and [AenimaEffects] semantic tokens.
///
/// ```dart
/// AButton(
///   label: 'Begin',
///   onPressed: () => ...,
/// )
/// AButton.icon(
///   icon: Icons.mic,
///   label: 'Record',
///   variant: AButtonVariant.highlight,
///   onPressed: () => ...,
/// )
/// ```
class AButton extends StatefulWidget {
  const AButton({
    super.key,
    this.label,
    this.icon,
    this.variant = AButtonVariant.primary,
    this.size = AButtonSize.large,
    this.loading = false,
    this.onPressed,
    this.expanded = false,
  });

  const AButton.icon({
    super.key,
    required this.icon,
    this.label,
    this.variant = AButtonVariant.primary,
    this.size = AButtonSize.large,
    this.loading = false,
    this.onPressed,
    this.expanded = false,
  });

  final String? label;
  final IconData? icon;
  final AButtonVariant variant;
  final AButtonSize size;
  final bool loading;
  final VoidCallback? onPressed;
  final bool expanded;

  @override
  State<AButton> createState() => _AButtonState();
}

class _AButtonState extends State<AButton> {
  final WidgetStatesController _statesController = WidgetStatesController();

  @override
  void initState() {
    super.initState();
    _statesController.addListener(() {
      // The states controller can still fire after the surrounding route
      // (e.g. a dialog) has been popped but before this element is fully
      // unmounted — guard against calling setState on a defunct element,
      // which otherwise throws a "RenderObject was still attached when
      // attempting to deactivate" assertion.
      if (!mounted) return;
      final pressed = _statesController.value.contains(WidgetState.pressed);
      if (pressed != _pressed) setState(() => _pressed = pressed);
    });
  }

  bool _pressed = false;

  @override
  void dispose() {
    _statesController.dispose();
    super.dispose();
  }

  String? get label => widget.label;
  IconData? get icon => widget.icon;
  AButtonVariant get variant => widget.variant;
  AButtonSize get size => widget.size;
  bool get loading => widget.loading;
  VoidCallback? get onPressed => widget.onPressed;
  bool get expanded => widget.expanded;

  double get _height => switch (size) {
        AButtonSize.small => 32,
        AButtonSize.medium => 44,
        AButtonSize.large => 54,
      };

  double get _iconSize => switch (size) {
        AButtonSize.small => 16,
        AButtonSize.medium => 20,
        AButtonSize.large => 24,
      };

  EdgeInsets get _padding => switch (size) {
        AButtonSize.small => const EdgeInsets.symmetric(horizontal: 12),
        AButtonSize.medium => const EdgeInsets.symmetric(horizontal: 20),
        AButtonSize.large => const EdgeInsets.symmetric(horizontal: 28),
      };

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;
    final text = context.aText;

    final TextStyle? labelStyle = switch (size) {
      AButtonSize.small => text.labelMedium,
      AButtonSize.medium => text.labelLarge,
      AButtonSize.large => text.titleSmall,
    };

    final bool enabled = onPressed != null && !loading;

    Color bgColor;
    Color fgColor;
    BorderSide? border;

    switch (variant) {
      case AButtonVariant.primary:
        bgColor = colors.accent;
        fgColor = colors.textOnAccent;
        border = null;
      case AButtonVariant.highlight:
        bgColor = colors.highlight;
        fgColor = colors.textOnAccent;
        border = null;
      case AButtonVariant.outlined:
        bgColor = Colors.transparent;
        fgColor = colors.accent;
        border = BorderSide(color: colors.accent, width: 1.5);
      case AButtonVariant.ghost:
        bgColor = Colors.transparent;
        fgColor = colors.accent;
        border = null;
    }

    final shape = RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(12),
      side: border ?? BorderSide.none,
    );

    final style = ButtonStyle(
      minimumSize: WidgetStatePropertyAll(
        label == null ? Size(_height, _height) : Size(0, _height),
      ),
      padding: WidgetStatePropertyAll(label == null ? EdgeInsets.zero : _padding),
      backgroundColor: WidgetStateProperty.resolveWith((states) {
        if (!enabled) return bgColor.withValues(alpha: bgColor.a * 0.4);
        if (states.contains(WidgetState.pressed)) {
          return bgColor.withValues(alpha: bgColor.a * 0.8);
        }
        if (states.contains(WidgetState.hovered)) {
          return bgColor.withValues(alpha: bgColor.a * 0.9);
        }
        return bgColor;
      }),
      foregroundColor: WidgetStateProperty.resolveWith((states) {
        if (!enabled) return fgColor.withValues(alpha: fgColor.a * 0.4);
        return fgColor;
      }),
      overlayColor: WidgetStatePropertyAll(fgColor.withValues(alpha: 0.08)),
      elevation: const WidgetStatePropertyAll(0),
      shape: WidgetStatePropertyAll(shape),
      textStyle: WidgetStatePropertyAll(labelStyle),
    );

    final glowBoxDecoration = (variant == AButtonVariant.primary && enabled)
        ? BoxDecoration(boxShadow: effects.accentGlow, borderRadius: BorderRadius.circular(12))
        : null;

    Widget child;
    if (loading) {
      child = SizedBox(
        width: _iconSize,
        height: _iconSize,
        child: CircularProgressIndicator(
          strokeWidth: 2,
          valueColor: AlwaysStoppedAnimation<Color>(fgColor),
        ),
      );
    } else if (label != null && icon != null) {
      child = Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: _iconSize),
          const SizedBox(width: 8),
          Text(label!),
        ],
      );
    } else if (icon != null) {
      child = Icon(icon, size: _iconSize);
    } else {
      child = Text(label ?? '');
    }

    Widget button = TextButton(
      onPressed: enabled ? onPressed : null,
      statesController: _statesController,
      style: style,
      child: AnimatedScale(
        scale: (_pressed && enabled) ? 0.94 : 1.0,
        duration: const Duration(milliseconds: 100),
        curve: Curves.easeOut,
        child: child,
      ),
    );

    if (glowBoxDecoration != null) {
      button = DecoratedBox(decoration: glowBoxDecoration, child: button);
    }

    if (expanded) {
      button = SizedBox(width: double.infinity, child: button);
    }

    return button;
  }
}
