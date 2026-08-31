import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/listen_mode_service.dart';

/// Bottom-center mic control for hold-to-talk / tap-to-talk.
///
/// Hidden by the parent when [ListenMode] is auto. Sits above
/// [HoldToTrigger] in the session [Stack] so the listen gesture
/// does not also start hold-to-end.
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
    final fill = !enabled
        ? KodamaColors.mark.withValues(alpha: 0.18)
        : armed
            ? KodamaColors.accent
            : KodamaColors.mark.withValues(alpha: 0.28);
    final icon = armed ? Icons.mic : Icons.mic_none;

    final circle = AnimatedContainer(
      duration: const Duration(milliseconds: 150),
      width: armed ? 88 : 76,
      height: armed ? 88 : 76,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: fill,
      ),
      child: Icon(icon, size: 36, color: KodamaColors.background),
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
