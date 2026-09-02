import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/onboarding_service.dart';
import 'ask_form_screen.dart';
import 'questionnaire_form_screen.dart';

/// Reviewable task list for donor onboarding (Product Roadmap Phase 5).
///
/// Consumes GET /v1/presences/{slug}/onboarding. Live `onboarding.progress`
/// messages, when supplied, highlight the current node without a refetch.
class OnboardingStatusScreen extends StatefulWidget {
  final OnboardingService service;
  final OnboardingProgress? liveProgress;

  const OnboardingStatusScreen({
    super.key,
    required this.service,
    this.liveProgress,
  });

  @override
  State<OnboardingStatusScreen> createState() => _OnboardingStatusScreenState();
}

class _OnboardingStatusScreenState extends State<OnboardingStatusScreen> {
  OnboardingStatus? _status;
  bool _loading = true;
  String? _error;
  String? _skippingId;

  @override
  void initState() {
    super.initState();
    _refresh();
  }

  Future<void> _refresh() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final status = await widget.service.fetchStatus();
      if (!mounted) return;
      setState(() {
        _status = status;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  Future<void> _skip(OnboardingTask task) async {
    setState(() => _skippingId = task.id);
    try {
      final status = await widget.service.skip(task.id);
      if (!mounted) return;
      setState(() {
        _status = status;
        _skippingId = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() => _skippingId = null);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Could not skip: $e')),
      );
    }
  }

  Future<void> _openAsk() async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => AskFormScreen(service: widget.service),
    ));
    if (mounted) _refresh();
  }

  Future<void> _openForm(OnboardingTask task) async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => QuestionnaireFormScreen(
        service: widget.service,
        ref: task.ref.isNotEmpty ? task.ref : null,
      ),
    ));
    if (mounted) _refresh();
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        title: const Text('Self-portrait'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            tooltip: 'Refresh',
            onPressed: _loading ? null : _refresh,
          ),
        ],
      ),
      body: _buildBody(colors),
    );
  }

  Widget _buildBody(AenimaColors colors) {
    if (_loading && _status == null) {
      return const ALoadingView(label: 'Loading…');
    }
    if (_error != null && _status == null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: _refresh,
      );
    }
    final status = _status!;
    if (status.complete) {
      return AEmptyState(
        icon: Icons.check_circle_outline,
        message: 'Self-portrait sessions are complete. The next conversations will be about your life story.',
      );
    }

    final live = widget.liveProgress;
    final sections = <String, List<OnboardingTask>>{};
    for (final task in status.tasks) {
      if (task.onRequest) continue;
      sections.putIfAbsent(task.section, () => []).add(task);
    }

    return ListView(
      padding: const EdgeInsets.all(ASpacing.lg),
      children: [
        if (live != null && !live.complete)
          Padding(
            padding: const EdgeInsets.only(bottom: ASpacing.lg),
            child: ACard(
              child: Text(
                live.total != null
                    ? 'In conversation — ${live.section} · ${live.answered}/${live.total}'
                    : 'In conversation — ${live.section} / ${live.nodeId}',
                style: TextStyle(color: colors.textSecondary),
              ),
            ),
          ),
        for (final entry in sections.entries) ...[
          Padding(
            padding: const EdgeInsets.only(top: ASpacing.md, bottom: ASpacing.sm),
            child: Text(
              _sectionTitle(entry.key),
              style: Theme.of(context).textTheme.titleMedium,
            ),
          ),
          for (final task in entry.value)
            _TaskTile(
              task: task,
              current: task.id == status.nodeId,
              skipping: _skippingId == task.id,
              onOpen: task.state == 'locked'
                  ? null
                  : task.isForm
                      ? () => _openForm(task)
                      : task.isAsk && task.id == status.nodeId
                          ? _openAsk
                          : null,
              onSkip: task.state == 'skippable' ? () => _skip(task) : null,
            ),
        ],
      ],
    );
  }

  String _sectionTitle(String id) => switch (id) {
        'introduction' => 'Introduction',
        'questionnaire' => 'Self-portrait sessions',
        'interview' => 'Life conversations',
        _ => id,
      };
}

class _TaskTile extends StatelessWidget {
  final OnboardingTask task;
  final bool current;
  final bool skipping;
  final VoidCallback? onOpen;
  final VoidCallback? onSkip;

  const _TaskTile({
    required this.task,
    required this.current,
    required this.skipping,
    this.onOpen,
    this.onSkip,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final subtitle = task.isForm && task.total > 0
        ? '${task.answered} of ${task.total}'
        : (task.goal.trim().isEmpty ? task.id : task.goal.trim());

    return Padding(
      padding: const EdgeInsets.only(bottom: ASpacing.sm),
      child: APressable(
        onTap: onOpen,
        child: ACard(
          color: current ? colors.surfaceVariant : null,
          child: Row(
            children: [
              Icon(_iconFor(task.state), size: 22, color: _colorFor(task.state, colors)),
              const SizedBox(width: ASpacing.md),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(task.isForm ? _formTitle(task.ref) : task.id.replaceAll('_', ' '),
                        style: TextStyle(color: colors.textPrimary)),
                    const SizedBox(height: 2),
                    Text(
                      subtitle,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(color: colors.textTertiary, fontSize: 13),
                    ),
                  ],
                ),
              ),
              if (onSkip != null)
                skipping
                    ? const SizedBox(
                        width: 20,
                        height: 20,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : TextButton(onPressed: onSkip, child: const Text('Skip')),
            ],
          ),
        ),
      ),
    );
  }

  String _formTitle(String ref) => switch (ref) {
        'hexaco-pi-r' => 'Session 1 · traits',
        'pvq-rr' => 'Session 2 · values',
        'mfq-30' => 'Session 2 · more questions',
        'crt-2' => 'Session 3 · thinking puzzles',
        'nfc-18' => 'Session 3 · how you think',
        'ecr-r' => 'Session 3 · close others',
        _ => ref,
      };

  IconData _iconFor(String state) => switch (state) {
        'done' => Icons.check_circle,
        'active' || 'skippable' => Icons.radio_button_checked,
        'pending' => Icons.radio_button_unchecked,
        _ => Icons.lock_outline,
      };

  Color _colorFor(String state, AenimaColors colors) => switch (state) {
        'done' => colors.success,
        'active' || 'skippable' => colors.accent,
        'pending' => colors.textTertiary,
        _ => colors.textTertiary,
      };
}
