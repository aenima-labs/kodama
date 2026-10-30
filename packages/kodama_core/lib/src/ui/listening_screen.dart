import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../client/listen_mode_service.dart';
import 'kodama_page_scaffold.dart';
import 'speak_mode_picker.dart';

/// How this device gates the microphone — a rail page rather than a
/// buried debug-drawer row.
class ListeningScreen extends ConsumerWidget {
  const ListeningScreen({super.key, this.showCloseButton = false});

  final bool showCloseButton;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final colors = context.aColors;
    final mode = ref.watch(listenModeProvider);

    return KodamaPageScaffold(
      title: 'Speaking',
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
            'How you talk to Kodama on this device.',
            style: context.aText.bodyMedium?.copyWith(
              color: colors.textSecondary,
            ),
          ),
          const SizedBox(height: ASpacing.lg),
          SpeakModePicker(
            selectedName: mode.name,
            onSelected: (name) => ref
                .read(listenModeProvider.notifier)
                .select(ListenMode.fromName(name)),
          ),
        ],
      ),
    );
  }
}
