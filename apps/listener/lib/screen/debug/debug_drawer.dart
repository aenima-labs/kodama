import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../service/activity_log.dart';
import '../../service/listen_mode_service.dart';
import '../../service/backend_profile_service.dart';
import 'activity_log_screen.dart';

/// Opens the listener's consolidated debug surface: backend + profile
/// selection and the activity log.
///
/// Reachable in every build mode, including release/TestFlight — a shipped
/// build bakes in one default backend and needs this to reach any other one.
///
/// There is no model-settings entry here on purpose: those are stored per
/// presence profile on the backend and edited from the donor app, so the
/// listener inherits them without a settings UI of its own.
Future<void> openDebugDrawer(
  BuildContext context, {
  required BackendProfile? backend,
  required String presenceSlug,
  required Future<void> Function() onOpenBackendSelector,
  required List<LogLine> activityLog,
}) {
  return showModalBottomSheet(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    builder: (ctx) => _DebugDrawerContent(
      backend: backend,
      presenceSlug: presenceSlug,
      onOpenBackendSelector: onOpenBackendSelector,
      activityLog: activityLog,
    ),
  );
}

class _DebugDrawerContent extends ConsumerWidget {
  const _DebugDrawerContent({
    required this.backend,
    required this.presenceSlug,
    required this.onOpenBackendSelector,
    required this.activityLog,
  });

  final BackendProfile? backend;
  final String presenceSlug;
  final Future<void> Function() onOpenBackendSelector;
  final List<LogLine> activityLog;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final colors = context.aColors;
    final backendName = backend?.name ?? 'Build default';
    final backendUrl = backend?.baseUrl ?? '';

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
              leading: Icon(Icons.cloud, color: colors.accent),
              title: const Text('Backend & profile'),
              subtitle: Text('$backendName · $presenceSlug'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                onOpenBackendSelector();
              },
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
            if (backendUrl.isNotEmpty)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
                child: Align(
                  alignment: Alignment.centerLeft,
                  child: Text(
                    backendUrl,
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
