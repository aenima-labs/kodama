import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../service/activity_log.dart';
import '../../service/listen_mode_service.dart';
import 'activity_log_screen.dart';
import 'presence_gallery_screen.dart';

/// Opens the single consolidated debug surface: per-session model settings,
/// presence gallery, and the activity/transcript log.
///
/// House and presence are chosen on the lock screen, not here.
Future<void> openDebugDrawer(
  BuildContext context, {
  required String? modelOptionsBaseUrl,
  required List<LogLine> activityLog,
  required List<TranscriptLine> transcript,
}) {
  return showModalBottomSheet(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    builder: (ctx) => _DebugDrawerContent(
      modelOptionsBaseUrl: modelOptionsBaseUrl,
      activityLog: activityLog,
      transcript: transcript,
    ),
  );
}

class _DebugDrawerContent extends ConsumerWidget {
  const _DebugDrawerContent({
    required this.modelOptionsBaseUrl,
    required this.activityLog,
    required this.transcript,
  });

  final String? modelOptionsBaseUrl;
  final List<LogLine> activityLog;
  final List<TranscriptLine> transcript;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final colors = context.aColors;
    final modelSettingsAvailable = modelOptionsBaseUrl != null;

    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.only(bottom: 12),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
              child: Row(
                children: [
                  Icon(Icons.bug_report, size: 18, color: colors.textTertiary),
                  const SizedBox(width: 8),
                  Text(
                    'Debug',
                    style: context.aText.titleSmall?.copyWith(color: colors.textTertiary),
                  ),
                ],
              ),
            ),
            const Divider(height: 1),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
              child: Text(
                'Listening',
                style: context.aText.titleSmall?.copyWith(color: colors.textSecondary),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
              child: SizedBox(
                width: double.infinity,
                child: SegmentedButton<ListenMode>(
                  showSelectedIcon: false,
                  segments: const [
                    ButtonSegment(value: ListenMode.auto, label: Text('Auto')),
                    ButtonSegment(value: ListenMode.hold, label: Text('Hold')),
                    ButtonSegment(value: ListenMode.toggle, label: Text('Tap')),
                  ],
                  selected: {ref.watch(listenModeProvider)},
                  onSelectionChanged: (s) =>
                      ref.read(listenModeProvider.notifier).select(s.first),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
              child: Text(
                switch (ref.watch(listenModeProvider)) {
                  ListenMode.auto => 'Kodama starts and ends your turn from voice activity.',
                  ListenMode.hold => 'Hold the mic button while you speak.',
                  ListenMode.toggle => 'Tap the mic to start, tap again to send.',
                },
                style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
              ),
            ),
            ListTile(
              enabled: modelSettingsAvailable,
              leading: Icon(
                Icons.tune,
                color: modelSettingsAvailable ? colors.accent : colors.textTertiary,
              ),
              title: const Text('Model settings'),
              subtitle: Text(
                modelSettingsAvailable
                    ? 'Presence-wide STT / reasoning / TTS / memorizer settings'
                    : 'Connect once to see what the backend supports',
              ),
              trailing: modelSettingsAvailable ? const Icon(Icons.chevron_right) : null,
              onTap: !modelSettingsAvailable
                  ? null
                  : () {
                      Navigator.of(context).pop();
                      context.push('/settings');
                    },
            ),
            if (!kIsWeb)
              ListTile(
                leading: Icon(Icons.qr_code_scanner, color: colors.accent),
                title: const Text('Pair a browser'),
                subtitle: const Text('Scan the code shown at donor.kodama.house'),
                trailing: const Icon(Icons.chevron_right),
                onTap: () {
                  Navigator.of(context).pop();
                  context.push('/scan');
                },
              ),
            ListTile(
              leading: Icon(Icons.auto_awesome, color: colors.accent),
              title: const Text('Presence visual'),
              subtitle: const Text('Compare the session animations side by side'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                Navigator.of(context).push(
                  MaterialPageRoute(
                    builder: (_) => const PresenceGalleryScreen(),
                  ),
                );
              },
            ),
            ListTile(
              leading: Icon(Icons.terminal, color: colors.accent),
              title: const Text('Activity & transcript'),
              subtitle: Text('${activityLog.length} log lines · ${transcript.length} turns'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                Navigator.of(context).push(
                  MaterialPageRoute(
                    builder: (_) => const ActivityLogScreen(),
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}
