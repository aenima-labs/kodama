import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/listen_mode_service.dart';

/// Session-screen mic control for hold-to-talk / tap-to-talk.
class ListenButton extends StatelessWidget {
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
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;

    final fill = !enabled
        ? colors.textTertiary
        : armed
            ? colors.accentMuted
            : colors.accent;

    final circle = AnimatedContainer(
      duration: const Duration(milliseconds: 150),
      width: armed ? 140 : 120,
      height: armed ? 140 : 120,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: fill,
        boxShadow: (enabled && !armed) ? effects.accentGlow : null,
      ),
      child: Icon(
        armed ? Icons.mic : Icons.mic_none,
        size: 48,
        color: colors.textOnAccent,
      ),
    );

    final label = mode == ListenMode.hold ? 'Hold to talk' : 'Tap to talk';

    if (mode == ListenMode.hold) {
      return Listener(
        behavior: HitTestBehavior.opaque,
        onPointerDown: enabled ? (_) => onStart() : null,
        onPointerUp: enabled ? (_) => onEnd() : null,
        onPointerCancel: enabled ? (_) => onEnd() : null,
        child: Semantics(button: true, enabled: enabled, label: label, child: circle),
      );
    }

    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: enabled ? () => armed ? onEnd() : onStart() : null,
      child: Semantics(button: true, enabled: enabled, label: label, child: circle),
    );
  }
}
