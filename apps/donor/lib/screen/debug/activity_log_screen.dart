import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../service/activity_log.dart';
import '../donor_screen.dart' show donorProvider;

/// Debug-only fullscreen view of the diagnostic activity log and the live
/// conversation transcript — moved off the main screen entirely so the
/// session view can stay wordless. Reachable only from the debug drawer
/// (`debug_drawer.dart`), itself compiled out of release builds.
///
/// Watches [donorProvider] directly rather than taking the log/transcript
/// as constructor params, which used to be a one-time snapshot captured at
/// the moment the debug drawer was opened — new turns arriving while this
/// screen stayed open (i.e. during the rest of a live conversation) never
/// showed up. Watching the provider keeps both tabs live.
class ActivityLogScreen extends ConsumerStatefulWidget {
  const ActivityLogScreen({super.key});

  @override
  ConsumerState<ActivityLogScreen> createState() => _ActivityLogScreenState();
}

class _ActivityLogScreenState extends ConsumerState<ActivityLogScreen>
    with SingleTickerProviderStateMixin {
  late final TabController _tabs = TabController(length: 2, vsync: this);
  bool _autoscroll = true;

  @override
  void dispose() {
    _tabs.dispose();
    super.dispose();
  }

  String _fmt(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}:${t.second.toString().padLeft(2, '0')}';

  void _copyAll(List<LogLine> activityLog, List<TranscriptLine> transcript) {
    final isActivity = _tabs.index == 0;
    final text = isActivity
        ? activityLog.map((l) => '${_fmt(l.time)}  ${l.message}').join('\n')
        : transcript
            .map((l) =>
                '${_fmt(l.time)}  ${l.role == 'user' ? 'You' : 'Kodama'}: ${l.text}')
            .join('\n');
    Clipboard.setData(ClipboardData(text: text));
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(content: Text(isActivity ? 'Activity log copied.' : 'Transcript copied.')),
    );
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final sess = ref.watch(donorProvider);

    return Scaffold(
      appBar: AppBar(
        title: const Text('Activity & transcript'),
        bottom: TabBar(
          controller: _tabs,
          tabs: const [Tab(text: 'Activity'), Tab(text: 'Transcript')],
        ),
        actions: [
          IconButton(
            icon: Icon(_autoscroll ? Icons.vertical_align_bottom : Icons.pause),
            tooltip: _autoscroll ? 'Autoscroll on' : 'Autoscroll off',
            onPressed: () => setState(() => _autoscroll = !_autoscroll),
          ),
          IconButton(
            icon: const Icon(Icons.copy_all),
            tooltip: 'Copy all',
            onPressed: () => _copyAll(sess.activityLog, sess.transcript),
          ),
        ],
      ),
      body: TabBarView(
        controller: _tabs,
        children: [
          _ActivityTab(lines: sess.activityLog, autoscroll: _autoscroll, colors: colors),
          _TranscriptTab(lines: sess.transcript, autoscroll: _autoscroll, colors: colors),
        ],
      ),
    );
  }
}

class _ActivityTab extends StatelessWidget {
  const _ActivityTab({required this.lines, required this.autoscroll, required this.colors});

  final List<LogLine> lines;
  final bool autoscroll;
  final AenimaColors colors;

  String _fmt(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}:${t.second.toString().padLeft(2, '0')}';

  @override
  Widget build(BuildContext context) {
    if (lines.isEmpty) {
      return AEmptyState(icon: Icons.terminal, message: 'No activity yet.');
    }
    return ListView.builder(
      reverse: autoscroll,
      padding: const EdgeInsets.all(12),
      itemCount: lines.length,
      itemBuilder: (_, i) {
        final line = autoscroll ? lines[lines.length - 1 - i] : lines[i];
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
    );
  }
}

class _TranscriptTab extends StatelessWidget {
  const _TranscriptTab({required this.lines, required this.autoscroll, required this.colors});

  final List<TranscriptLine> lines;
  final bool autoscroll;
  final AenimaColors colors;

  @override
  Widget build(BuildContext context) {
    if (lines.isEmpty) {
      return AEmptyState(icon: Icons.forum_outlined, message: 'No transcript yet.');
    }
    return ListView.builder(
      reverse: autoscroll,
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
      itemCount: lines.length,
      itemBuilder: (_, i) {
        final line = autoscroll ? lines[lines.length - 1 - i] : lines[i];
        final isUser = line.role == 'user';
        return Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Align(
            alignment: isUser ? Alignment.centerRight : Alignment.centerLeft,
            child: Container(
              constraints: BoxConstraints(
                maxWidth: MediaQuery.of(context).size.width * 0.75,
              ),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: isUser
                    ? colors.accent.withValues(alpha: 0.15)
                    : colors.overlay,
                borderRadius: BorderRadius.circular(12),
              ),
              child: Column(
                crossAxisAlignment:
                    isUser ? CrossAxisAlignment.end : CrossAxisAlignment.start,
                children: [
                  Text(
                    isUser ? 'You' : 'Kodama',
                    style: TextStyle(color: colors.textTertiary, fontSize: 11),
                  ),
                  const SizedBox(height: 2),
                  Text(line.text, style: TextStyle(color: colors.textPrimary)),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}
