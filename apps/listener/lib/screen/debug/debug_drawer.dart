import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/activity_log.dart';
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

class _DebugDrawerContent extends StatelessWidget {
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
  Widget build(BuildContext context) {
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
