import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'package:kodama_core/client.dart';

import '../ui/kodama_onboarding_scaffold.dart';
import 'donor_screen.dart' show donorProvider;

/// First-class conversation transcript, always on the main rail.
///
/// Watches [donorProvider] so new turns keep appearing while this pane is
/// open — a constructor snapshot would freeze the conversation at the
/// moment the pane was selected.
class TranscriptScreen extends ConsumerStatefulWidget {
  const TranscriptScreen({super.key, this.showCloseButton = false});

  final bool showCloseButton;

  @override
  ConsumerState<TranscriptScreen> createState() => _TranscriptScreenState();
}

class _TranscriptScreenState extends ConsumerState<TranscriptScreen> {
  bool _autoscroll = true;

  String _fmt(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}:${t.second.toString().padLeft(2, '0')}';

  void _copyAll(List<TranscriptLine> transcript) {
    final text = transcript
        .map(
          (l) =>
              '${_fmt(l.time)}  ${l.role == 'user' ? 'You' : 'Kodama'}: ${l.text}',
        )
        .join('\n');
    Clipboard.setData(ClipboardData(text: text));
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(const SnackBar(content: Text('Transcript copied.')));
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final transcript = ref.watch(donorProvider.select((s) => s.transcript));

    return KodamaOnboardingScaffold(
      title: 'Transcript',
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
          onPressed: () => _copyAll(transcript),
        ),
      ],
      body: transcript.isEmpty
          ? const AEmptyState(
              icon: Icons.forum_outlined,
              message: 'No transcript yet.',
            )
          : ListView.builder(
              reverse: _autoscroll,
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              itemCount: transcript.length,
              itemBuilder: (_, i) {
                final line = _autoscroll
                    ? transcript[transcript.length - 1 - i]
                    : transcript[i];
                final isUser = line.role == 'user';
                return Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Align(
                    alignment: isUser
                        ? Alignment.centerRight
                        : Alignment.centerLeft,
                    child: Container(
                      constraints: BoxConstraints(
                        maxWidth: MediaQuery.of(context).size.width * 0.75,
                      ),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 8,
                      ),
                      decoration: BoxDecoration(
                        color: isUser
                            ? colors.accent.withValues(alpha: 0.15)
                            : colors.overlay,
                        borderRadius: BorderRadius.circular(12),
                      ),
                      child: Column(
                        crossAxisAlignment: isUser
                            ? CrossAxisAlignment.end
                            : CrossAxisAlignment.start,
                        children: [
                          Text(
                            isUser ? 'You' : 'Kodama',
                            style: TextStyle(
                              color: colors.textTertiary,
                              fontSize: 11,
                            ),
                          ),
                          const SizedBox(height: 2),
                          Text(
                            line.text,
                            style: TextStyle(color: colors.textPrimary),
                          ),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
    );
  }
}
