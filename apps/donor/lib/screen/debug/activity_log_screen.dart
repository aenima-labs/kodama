import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'package:kodama_core/client.dart';

import '../../ui/kodama_onboarding_scaffold.dart';
import '../donor_screen.dart' show donorProvider;

/// Diagnostic activity log. Transcript lives on [TranscriptScreen].
///
/// Watches [donorProvider] so new lines keep appearing while this pane is
/// open, rather than freezing a snapshot at open time.
class ActivityLogScreen extends ConsumerStatefulWidget {
  const ActivityLogScreen({super.key, this.showCloseButton = true});

  final bool showCloseButton;

  @override
  ConsumerState<ActivityLogScreen> createState() => _ActivityLogScreenState();
}

class _ActivityLogScreenState extends ConsumerState<ActivityLogScreen> {
  bool _autoscroll = true;

  String _fmt(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}:${t.second.toString().padLeft(2, '0')}';

  void _copyAll(List<LogLine> activityLog) {
    final text = activityLog
        .map((l) => '${_fmt(l.time)}  ${l.message}')
        .join('\n');
    Clipboard.setData(ClipboardData(text: text));
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(const SnackBar(content: Text('Activity log copied.')));
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final lines = ref.watch(donorProvider.select((s) => s.activityLog));

    return KodamaOnboardingScaffold(
      title: 'Activity',
      showCloseButton: widget.showCloseButton,
      actions: [
        IconButton(
          icon: Icon(_autoscroll ? Icons.vertical_align_bottom : Icons.pause),
          tooltip: _autoscroll ? 'Autoscroll on' : 'Autoscroll off',
          onPressed: () => setState(() => _autoscroll = !_autoscroll),
        ),
        IconButton(
          icon: const Icon(Icons.copy_all),
          tooltip: 'Copy all',
          onPressed: () => _copyAll(lines),
        ),
      ],
      body: lines.isEmpty
          ? const AEmptyState(icon: Icons.terminal, message: 'No activity yet.')
          : ListView.builder(
              reverse: _autoscroll,
              padding: const EdgeInsets.all(12),
              itemCount: lines.length,
              itemBuilder: (_, i) {
                final line = _autoscroll
                    ? lines[lines.length - 1 - i]
                    : lines[i];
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
