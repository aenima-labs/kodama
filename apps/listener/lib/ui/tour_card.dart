import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../service/listener_live.dart';

/// One beat of the "how it works" tour on screen: the layer (L3 down to L0),
/// its name, where the tour is, and the lines that ground it.
class TourCard extends StatelessWidget {
  const TourCard({super.key, required this.tour});

  final RevealTour tour;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final text = context.aText;
    return Semantics(
      container: true,
      label: 'Layer ${tour.layer}, ${tour.name}',
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 520),
        child: ACard(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  DecoratedBox(
                    decoration: BoxDecoration(
                      color: colors.accentMuted,
                      borderRadius: BorderRadius.circular(4),
                    ),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 2,
                      ),
                      child: Text(
                        tour.layer,
                        style: text.labelLarge?.copyWith(
                          color: colors.textPrimary,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      tour.name,
                      style: text.titleMedium?.copyWith(
                        color: colors.textPrimary,
                      ),
                    ),
                  ),
                  if (tour.of > 0)
                    Text(
                      '${tour.beat} of ${tour.of}',
                      style: text.bodySmall?.copyWith(
                        color: colors.textTertiary,
                      ),
                    ),
                ],
              ),
              for (final line in tour.lines)
                Padding(
                  padding: const EdgeInsets.only(top: 6),
                  child: Text(
                    line,
                    style: text.bodyMedium?.copyWith(
                      color: colors.textSecondary,
                    ),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}
