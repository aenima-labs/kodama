import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../session_screen.dart' show sessionProvider;

/// Fullscreen view of the diagnostic activity log, reachable from the debug
/// drawer. On a release build this is the only way to read why a connection
/// failed, since there is no attached console.
///
/// Watches [sessionProvider] directly rather than taking the log as a
/// constructor param, so lines that arrive while this screen stays open still
/// show up.
class ActivityLogScreen extends ConsumerStatefulWidget {
  const ActivityLogScreen({super.key});

  @override
  ConsumerState<ActivityLogScreen> createState() => _ActivityLogScreenState();
}

class _ActivityLogScreenState extends ConsumerState<ActivityLogScreen> {
  bool _autoscroll = true;

  String _fmt(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}:${t.second.toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final lines = ref.watch(sessionProvider).activityLog;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Activity log'),
        actions: [
          IconButton(
            icon: Icon(_autoscroll ? Icons.vertical_align_bottom : Icons.pause),
            tooltip: _autoscroll ? 'Autoscroll on' : 'Autoscroll off',
            onPressed: () => setState(() => _autoscroll = !_autoscroll),
          ),
          IconButton(
            icon: const Icon(Icons.copy_all),
            tooltip: 'Copy all',
            onPressed: () {
              Clipboard.setData(ClipboardData(
                text: lines.map((l) => '${_fmt(l.time)}  ${l.message}').join('\n'),
              ));
              ScaffoldMessenger.of(context).showSnackBar(
                const SnackBar(content: Text('Activity log copied.')),
              );
            },
          ),
        ],
      ),
      body: lines.isEmpty
          ? AEmptyState(icon: Icons.terminal, message: 'No activity yet.')
          : ListView.builder(
              reverse: _autoscroll,
              padding: const EdgeInsets.all(12),
              itemCount: lines.length,
              itemBuilder: (_, i) {
                final line =
                    _autoscroll ? lines[lines.length - 1 - i] : lines[i];
                return Padding(
                  padding: const EdgeInsets.symmetric(vertical: 2),
                  child: Text(
                    '${_fmt(line.time)}  ${line.message}',
                    style: TextStyle(
                      fontFamily: 'monospace',
                      fontSize: 12,
                      height: 1.3,
                      color: colors.textSecondary,
                    ),
                  ),
                );
              },
            ),
    );
  }
}
