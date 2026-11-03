import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../service/held_speech.dart';

/// A brief cue when Kodama heard speech but stayed quiet, with an
/// "Answer anyway" action that sends the held words as a turn. Empty when
/// nothing is held.
class HeardQuietCue extends ConsumerWidget {
  const HeardQuietCue({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final held = ref.watch(heldSpeechProvider);
    final colors = context.aColors;
    return AnimatedSwitcher(
      duration: const Duration(milliseconds: 200),
      child: held == null
          ? const SizedBox.shrink()
          : Padding(
              key: ValueKey(held.turnId),
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Row(
                mainAxisAlignment: MainAxisAlignment.center,
                children: [
                  Flexible(
                    child: Text(
                      'Heard you, staying quiet',
                      overflow: TextOverflow.ellipsis,
                      style: context.aText.bodySmall?.copyWith(
                        color: colors.textTertiary,
                      ),
                    ),
                  ),
                  const SizedBox(width: 12),
                  AButton(
                    label: 'Answer anyway',
                    variant: AButtonVariant.outlined,
                    size: AButtonSize.small,
                    onPressed: () =>
                        ref.read(heldSpeechProvider.notifier).answerAnyway(),
                  ),
                ],
              ),
            ),
    );
  }
}
