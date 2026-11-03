import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/ui.dart';

import '../../service/onboarding_labels.dart';
import '../../service/onboarding_screen_tracker.dart';
import '../../service/onboarding_service.dart';
import 'ask_form_screen.dart';
import 'questionnaire_form_screen.dart';

/// Reviewable task list for donor onboarding (Product Roadmap Phase 5).
///
/// Consumes GET /v1/presences/{slug}/onboarding. Live `onboarding.progress`
/// messages, when supplied, highlight the current node without a refetch.
class OnboardingStatusScreen extends ConsumerStatefulWidget {
  final OnboardingService service;
  final OnboardingProgress? liveProgress;

  /// Called every time a fresh [OnboardingStatus] is loaded (initial fetch,
  /// manual refresh, or after a skip), so [DonorPaneShell] can track
  /// `nodeId`/tasks without a second fetch of its own.
  final ValueChanged<OnboardingStatus>? onStatusLoaded;

  /// When set, tapping a form task calls this instead of pushing
  /// [QuestionnaireFormScreen] as a new route — used by [DonorPaneShell]
  /// to switch the questionnaire pane in place.
  final void Function(OnboardingTask task)? onOpenForm;

  /// When set, tapping an ask task calls this instead of pushing
  /// [AskFormScreen] as a new route — used by [DonorPaneShell] to switch
  /// the ask pane in place. The argument is the step to change, or null for
  /// the current step.
  final ValueChanged<String?>? onOpenAsk;

  /// False when hosted inside [DonorPaneShell] — leaving is a rail switch.
  final bool showCloseButton;

  const OnboardingStatusScreen({
    super.key,
    required this.service,
    this.liveProgress,
    this.onStatusLoaded,
    this.onOpenForm,
    this.onOpenAsk,
    this.showCloseButton = true,
  });

  @override
  ConsumerState<OnboardingStatusScreen> createState() =>
      _OnboardingStatusScreenState();
}

class _OnboardingStatusScreenState
    extends ConsumerState<OnboardingStatusScreen> {
  OnboardingStatus? _status;
  bool _loading = true;
  String? _error;
  String? _skippingId;

  // Captured in initState so dispose() never calls `ref.read`.
  late final OnboardingScreenOpenCountNotifier _openCount;

  @override
  void initState() {
    super.initState();
    _openCount = ref.read(onboardingScreenOpenCountProvider.notifier);
    // Suppresses GlobalSessionOverlay's progress pill while this screen (or
    // one pushed on top of it) is open — the tile list already says it.
    // Deferred: providers can't be modified mid-build, and initState runs
    // during this screen's very first build.
    Future.microtask(_openCount.increment);
    _refresh();
  }

  @override
  void dispose() {
    // Deferred for the same reason the increment is: Riverpod disallows
    // modifying providers synchronously during a widget-tree teardown pass,
    // which dispose() always runs inside of.
    Future.microtask(_openCount.decrement);
    super.dispose();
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
      widget.onStatusLoaded?.call(status);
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
      widget.onStatusLoaded?.call(status);
    } catch (e) {
      if (!mounted) return;
      setState(() => _skippingId = null);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not skip: $e')));
    }
  }

  /// Opens an ask step: the current one, or one already answered (any of
  /// them can be changed, the name included).
  Future<void> _openAsk(OnboardingTask task, {required bool current}) async {
    final nodeId = current ? null : task.id;
    if (widget.onOpenAsk != null) {
      widget.onOpenAsk!(nodeId);
      return;
    }
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => AskFormScreen(service: widget.service, nodeId: nodeId),
      ),
    );
    if (mounted) _refresh();
  }

  Future<void> _openForm(OnboardingTask task) async {
    if (widget.onOpenForm != null) {
      widget.onOpenForm!(task);
      return;
    }
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => QuestionnaireFormScreen(
          service: widget.service,
          ref: task.ref.isNotEmpty ? task.ref : null,
        ),
      ),
    );
    if (mounted) _refresh();
  }

  /// What tapping [task] opens. Questionnaires and ask steps the donor has
  /// reached can always be reopened to change answers; steps still ahead,
  /// and the spoken steps (nothing to answer), open nothing.
  VoidCallback? _openerFor(OnboardingTask task, OnboardingStatus status) {
    if (task.state == 'locked' || task.state == 'pending') return null;
    if (task.isForm) return () => _openForm(task);
    if (task.isAsk) {
      final current = !status.complete && task.id == status.nodeId;
      return () => _openAsk(task, current: current);
    }
    return null;
  }

  @override
  Widget build(BuildContext context) {
    return KodamaPageScaffold(
      title: 'Self-portrait',
      showCloseButton: widget.showCloseButton,
      // A nested Builder so `context.aColors`/`Theme.of(context)` inside
      // `_buildBody` resolve against the page theme (installed by
      // KodamaPageScaffold around its `body` slot), not whatever
      // theme is ambient above this widget.
      body: Builder(builder: (context) => _buildBody(context, context.aColors)),
    );
  }

  Widget _buildBody(BuildContext context, AenimaColors colors) {
    if (_loading && _status == null) {
      return const KodamaLoadingView();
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
    final live = widget.liveProgress;
    final sections = <String, List<OnboardingTask>>{};
    for (final task in status.tasks) {
      if (task.onRequest) continue;
      sections.putIfAbsent(task.section, () => []).add(task);
    }

    return ListView(
      padding: const EdgeInsets.fromLTRB(
        ASpacing.lg,
        ASpacing.lg,
        ASpacing.lg,
        ListenButton.overlayClearance,
      ),
      children: [
        if (status.complete)
          Padding(
            padding: const EdgeInsets.only(bottom: ASpacing.lg),
            child: ACard(
              child: Text(
                'Self-portrait sessions are complete. The next conversations '
                'will be about your life story. You can still open any step '
                'below to change your answers.',
                style: TextStyle(color: colors.textSecondary),
              ),
            ),
          ),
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
            padding: const EdgeInsets.only(
              top: ASpacing.md,
              bottom: ASpacing.sm,
            ),
            child: Text(
              friendlySectionTitle(entry.key),
              style: Theme.of(context).textTheme.titleMedium,
            ),
          ),
          for (final task in entry.value)
            _TaskTile(
              task: task,
              current: task.id == status.nodeId,
              skipping: _skippingId == task.id,
              onOpen: _openerFor(task, status),
              onSkip: task.state == 'skippable' ? () => _skip(task) : null,
            ),
        ],
      ],
    );
  }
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
              Icon(
                _iconFor(task),
                size: 22,
                color: _colorFor(task.state, colors),
              ),
              const SizedBox(width: ASpacing.md),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      task.isForm
                          ? friendlyFormTitle(task.ref)
                          : task.id.replaceAll('_', ' '),
                      style: TextStyle(color: colors.textPrimary),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      subtitle,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: colors.textTertiary,
                        fontSize: 13,
                      ),
                    ),
                  ],
                ),
              ),
              if (onOpen != null && task.state == 'done')
                Icon(
                  Icons.edit_outlined,
                  key: ValueKey('change-${task.id}'),
                  size: 18,
                  color: colors.textTertiary,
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

  /// Covered steps keep a type-specific mark (person, shield, sitting,
  /// story) instead of collapsing to a generic check — Kodama's "taken
  /// root" language, not a todo list. Colour is Kodama leaf, not neon.
  IconData _iconFor(OnboardingTask task) => switch (task.state) {
    'done' => _coveredIconFor(task),
    'active' || 'skippable' => Icons.radio_button_checked,
    'pending' => Icons.radio_button_unchecked,
    _ => Icons.lock_outline,
  };

  IconData _coveredIconFor(OnboardingTask task) => switch (task.id) {
    'ask_preferred_name' => Icons.person,
    'setup_safety_contact' => Icons.shield,
    _ => switch (task.type) {
      'ask' => Icons.person,
      'form' => Icons.menu_book,
      'say' => Icons.auto_stories,
      _ => Icons.eco,
    },
  };

  Color _colorFor(String state, AenimaColors colors) => switch (state) {
    'done' => colors.success,
    'active' || 'skippable' => colors.accent,
    'pending' => colors.textTertiary,
    _ => colors.textTertiary,
  };
}
