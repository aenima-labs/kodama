import 'package:flutter/material.dart';

import '../context_ext.dart';

/// Aenima Labs design-system card.
///
/// Uses semantic [AenimaColors.surface] background and [AenimaEffects]
/// elevation shadows. Prefer this over a raw [Card] widget to stay on-brand.
///
/// ```dart
/// ACard(
///   child: Text('Hello'),
/// )
/// ACard.elevated(
///   child: Text('Floating'),
/// )
/// ```
class ACard extends StatelessWidget {
  const ACard({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
    this.elevated = false,
    this.color,
    this.borderRadius = 12,
  });

  const ACard.elevated({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
    this.color,
    this.borderRadius = 12,
  }) : elevated = true;

  final Widget child;
  final EdgeInsetsGeometry padding;
  final bool elevated;
  final Color? color;
  final double borderRadius;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;
    final bg = color ?? colors.surface;

    return DecoratedBox(
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(borderRadius),
        boxShadow: elevated ? effects.elevation4 : null,
      ),
      child: Padding(padding: padding, child: child),
    );
  }
}
