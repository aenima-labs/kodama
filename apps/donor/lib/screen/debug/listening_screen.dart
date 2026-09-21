import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'package:kodama_core/client.dart';

import '../../ui/kodama_onboarding_scaffold.dart';

/// How this device gates the microphone — a rail page rather than a
/// buried debug-drawer row.
class ListeningScreen extends ConsumerWidget {
  const ListeningScreen({super.key, this.showCloseButton = false});

  final bool showCloseButton;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final colors = context.aColors;
    final mode = ref.watch(listenModeProvider);

    return KodamaOnboardingScaffold(
      title: 'Listening',
      showCloseButton: showCloseButton,
      body: ListView(
        padding: const EdgeInsets.fromLTRB(
          ASpacing.lg,
          ASpacing.sm,
          ASpacing.lg,
          ASpacing.xl,
        ),
        children: [
          Text(
            'How Kodama hears you on this device.',
            style: context.aText.bodyMedium?.copyWith(
              color: colors.textSecondary,
            ),
          ),
          const SizedBox(height: ASpacing.lg),
          SegmentedButton<ListenMode>(
            showSelectedIcon: false,
            segments: const [
              ButtonSegment(value: ListenMode.auto, label: Text('Auto')),
              ButtonSegment(value: ListenMode.hold, label: Text('Hold')),
              ButtonSegment(value: ListenMode.toggle, label: Text('Tap')),
            ],
            selected: {mode},
            onSelectionChanged: (s) =>
                ref.read(listenModeProvider.notifier).select(s.first),
          ),
          const SizedBox(height: ASpacing.md),
          Text(
            switch (mode) {
              ListenMode.auto =>
                'Kodama starts and ends your turn from voice activity.',
              ListenMode.hold => 'Hold the mic button while you speak.',
              ListenMode.toggle => 'Tap the mic to start, tap again to send.',
            },
            style: context.aText.bodySmall?.copyWith(
              color: colors.textTertiary,
            ),
          ),
        ],
      ),
    );
  }
}
