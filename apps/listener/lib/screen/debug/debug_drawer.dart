import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../service/activity_log.dart';
import '../../service/listen_mode_service.dart';
import 'activity_log_screen.dart';

/// Opens the listener's consolidated debug surface: listen mode and the
/// activity log. House and presence are chosen on the idle identity, not here.
Future<void> openDebugDrawer(
  BuildContext context, {
  required List<LogLine> activityLog,
  String? backendUrl,
}) {
  return showModalBottomSheet(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    builder: (ctx) => _DebugDrawerContent(
      activityLog: activityLog,
      backendUrl: backendUrl,
    ),
  );
}

class _DebugDrawerContent extends ConsumerWidget {
  const _DebugDrawerContent({
    required this.activityLog,
    this.backendUrl,
  });

  final List<LogLine> activityLog;
  final String? backendUrl;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final colors = context.aColors;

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
              leading: Icon(Icons.terminal, color: colors.accent),
              title: const Text('Activity log'),
              subtitle: Text('${activityLog.length} log lines'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                Navigator.of(context).push(
                  MaterialPageRoute(builder: (_) => const ActivityLogScreen()),
                );
              },
            ),
            if (backendUrl != null && backendUrl!.isNotEmpty)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
                child: Align(
                  alignment: Alignment.centerLeft,
                  child: Text(
                    backendUrl!,
                    style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
