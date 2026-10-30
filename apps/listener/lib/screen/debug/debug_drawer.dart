import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:go_router/go_router.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

/// Opens the listener's consolidated debug surface: listen mode and the
/// activity log. House and presence are chosen on the idle identity, not here.
Future<void> openDebugDrawer(BuildContext context) {
  return showModalBottomSheet(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    builder: (ctx) => const _DebugDrawerContent(),
  );
}

class _DebugDrawerContent extends ConsumerWidget {
  const _DebugDrawerContent();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final colors = context.aColors;
    final logLines = ref.watch(sessionProvider.select((s) => s.activityLog));
    final backendUrl = ref.watch(sessionProvider.select((s) => s.apiUrl));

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
                    style: context.aText.titleSmall?.copyWith(
                      color: colors.textTertiary,
                    ),
                  ),
                ],
              ),
            ),
            const Divider(height: 1),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
              child: Align(
                alignment: Alignment.centerLeft,
                child: Text(
                  'Speaking',
                  style: context.aText.titleSmall?.copyWith(
                    color: colors.textSecondary,
                  ),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 8),
              child: SpeakModePicker(
                selectedName: ref.watch(listenModeProvider).name,
                onSelected: (name) => ref
                    .read(listenModeProvider.notifier)
                    .select(ListenMode.fromName(name)),
              ),
            ),
            ListTile(
              leading: Icon(Icons.qr_code_scanner, color: colors.accent),
              title: const Text('Sign in a browser'),
              subtitle: const Text('Scan the code on the sign-in page'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                context.go('/scan');
              },
            ),
            ListTile(
              leading: Icon(Icons.terminal, color: colors.accent),
              title: const Text('Activity log'),
              subtitle: Text('${logLines.length} log lines'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () {
                Navigator.of(context).pop();
                Navigator.of(context).push(
                  MaterialPageRoute(builder: (_) => const ActivityLogScreen()),
                );
              },
            ),
            if (backendUrl != null && backendUrl.isNotEmpty)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
                child: Align(
                  alignment: Alignment.centerLeft,
                  child: Text(
                    backendUrl,
                    style: context.aText.bodySmall?.copyWith(
                      color: colors.textTertiary,
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
