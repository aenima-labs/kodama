import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/ui.dart';

import '../../service/onboarding_labels.dart';
import '../../service/onboarding_screen_tracker.dart';
import '../../service/onboarding_service.dart';
import '../../ui/kodama_onboarding_scaffold.dart';
import '../donor_screen.dart' show DonorNotifier, donorProvider;

/// A scrollable self-portrait transcript: every item already answered in
/// this session scrolls above as a compact Q&A row (tap one to edit it —
/// see [_editingIndex]), and the next unanswered item (Likert slider, or a
/// text field for open-response instruments like CRT-2) is pinned at the
/// end — so a donor can always see what they've already told Kodama in
/// this sitting, and reopening a completed session shows the whole thing
/// back to them, editable. Answers upsert immediately so leaving the route
/// is a pause, not a loss.
///
/// Also keeps the live voice agent (which stays connected underneath this
/// screen) informed of which item is on screen via
/// `DonorNotifier.publishQuestionnaireFocus`/`clearQuestionnaireFocus`, so
/// it doesn't proactively raise a new topic while the donor is filling
/// this out, and has the right context if they do speak — see
/// `docs/api/datachannel.md`'s `questionnaire.focus` entry.
class QuestionnaireFormScreen extends ConsumerStatefulWidget {
  final OnboardingService service;
  final String? ref;

  /// When set, called instead of `Navigator.pop()` once the form reports
  /// `complete` — used by [DonorPaneShell] to switch back to the
  /// self-portrait overview in place rather than popping the session.
  final VoidCallback? onComplete;

  /// False when hosted inside [DonorPaneShell].
  final bool showCloseButton;

  const QuestionnaireFormScreen({
    super.key,
    required this.service,
    this.ref,
    this.onComplete,
    this.showCloseButton = true,
  });

  @override
  ConsumerState<QuestionnaireFormScreen> createState() =>
      _QuestionnaireFormScreenState();
}

class _QuestionnaireFormScreenState
    extends ConsumerState<QuestionnaireFormScreen> {
  OnboardingForm? _form;
  int _index = 0;
  int? _editingIndex;
  bool _loading = true;
  bool _submitting = false;
  String? _error;
  final _text = TextEditingController();
  final _editText = TextEditingController();
  final _scrollController = ScrollController();

  // Captured in initState, not via `late final x = ref.read(...)`.
  // Dart lazy-inits those on first access, so a swipe-away before the
  // form loads would run `ref.read` inside dispose() and throw.
  late final OnboardingScreenOpenCountNotifier _openCount;
  late final DonorNotifier _voiceNotifier;

  @override
  void initState() {
    super.initState();
    _openCount = ref.read(onboardingScreenOpenCountProvider.notifier);
    _voiceNotifier = ref.read(donorProvider.notifier);
    // Deferred: providers can't be modified mid-build, and initState runs
    // during this screen's very first build.
    Future.microtask(_openCount.increment);
    _load();
  }

  @override
  void dispose() {
    // Deferred for the same reason the increment is: Riverpod disallows
    // modifying providers synchronously during a widget-tree teardown pass,
    // which dispose() always runs inside of.
    Future.microtask(_openCount.decrement);
    // Not a provider write (just a data-channel publish), so unlike the
    // above this is safe to fire directly rather than deferring it.
    _voiceNotifier.clearQuestionnaireFocus();
    _text.dispose();
    _editText.dispose();
    _scrollController.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      var form = await widget.service.fetchForm(ref: widget.ref);
      if (form.needsSkip.isNotEmpty) {
        await widget.service.skip(form.needsSkip);
        form = await widget.service.fetchForm(ref: widget.ref ?? form.ref);
      }
      if (!mounted) return;
      setState(() {
        _form = form;
        _index = form.firstUnansweredIndex;
        _loading = false;
        _text.clear();
      });
      _scrollToEndSoon();
      _publishFocus();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  Future<void> _submit(String response) async {
    final form = _form;
    if (form == null || _submitting) return;
    final seq = form.sequence;
    if (_index >= seq.length) return;
    final step = seq[_index];
    setState(() => _submitting = true);
    try {
      final result = await widget.service.submitAnswer(
        bank: form.bank,
        ref: form.ref,
        itemId: step.item.id,
        response: response,
      );
      if (!mounted) return;
      if (result.complete) {
        if (widget.onComplete != null) {
          widget.onComplete!();
        } else {
          Navigator.of(context).pop();
        }
        return;
      }
      final refreshed = await widget.service.fetchForm(ref: form.ref);
      if (!mounted) return;
      setState(() {
        _form = refreshed;
        _index = refreshed.firstUnansweredIndex;
        _submitting = false;
        _text.clear();
      });
      _scrollToEndSoon();
      _publishFocus();
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not save: $e')));
    }
  }

  void _startEdit(int index) {
    if (_submitting) return;
    final seq = _form?.sequence ?? const [];
    if (index < 0 || index >= seq.length) return;
    setState(() {
      _editingIndex = index;
      _editText.text = seq[index].item.response;
    });
    _publishFocus();
  }

  void _cancelEdit() {
    setState(() {
      _editingIndex = null;
      _editText.clear();
    });
    _publishFocus();
  }

  /// Re-submits an already-answered item's response — unlike [_submit],
  /// never pops the route on `result.complete` (correcting a past answer
  /// in an already-complete session shouldn't feel like finishing it again
  /// and being kicked out).
  Future<void> _submitEdit(int index, String response) async {
    final form = _form;
    if (form == null || _submitting) return;
    final seq = form.sequence;
    if (index < 0 || index >= seq.length) return;
    final step = seq[index];
    setState(() => _submitting = true);
    try {
      await widget.service.submitAnswer(
        bank: form.bank,
        ref: form.ref,
        itemId: step.item.id,
        response: response,
      );
      final refreshed = await widget.service.fetchForm(ref: form.ref);
      if (!mounted) return;
      setState(() {
        _form = refreshed;
        _index = refreshed.firstUnansweredIndex;
        _editingIndex = null;
        _submitting = false;
        _editText.clear();
      });
      _publishFocus();
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not save: $e')));
    }
  }

  /// Tells the live voice agent what's currently on screen: the item being
  /// edited, else the next unanswered item, else — once every item is
  /// answered — a generic "reviewing" note, so idle nudges stay suppressed
  /// while the donor is still on this screen even with nothing left to
  /// answer. Cleared entirely in [dispose] instead.
  void _publishFocus() {
    final form = _form;
    if (form == null) return;
    final seq = form.sequence;
    final editing = _editingIndex;
    if (editing != null && editing < seq.length) {
      final item = seq[editing].item;
      _voiceNotifier.publishQuestionnaireFocus(
        ref: form.ref,
        itemId: item.id,
        text: item.text,
      );
      return;
    }
    if (_index < seq.length) {
      final item = seq[_index].item;
      _voiceNotifier.publishQuestionnaireFocus(
        ref: form.ref,
        itemId: item.id,
        text: item.text,
      );
      return;
    }
    _voiceNotifier.publishQuestionnaireFocus(
      ref: form.ref,
      itemId: '',
      text: 'Reviewing their completed self-portrait answers for this session.',
    );
  }

  void _scrollToEndSoon() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!_scrollController.hasClients) return;
      _scrollController.jumpTo(_scrollController.position.maxScrollExtent);
    });
  }

  @override
  Widget build(BuildContext context) {
    final form = _form;
    return KodamaOnboardingScaffold(
      title: form != null && form.ref.isNotEmpty
          ? friendlyFormTitle(form.ref)
          : 'Self-portrait',
      showCloseButton: widget.showCloseButton,
      body: Builder(builder: _body),
    );
  }

  Widget _body(BuildContext context) {
    if (_loading) return const ALoadingView(label: 'Loading…');
    if (_error != null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: _load,
      );
    }
    final form = _form;
    final seq = form?.sequence ?? const [];
    if (seq.isEmpty) {
      return const AEmptyState(
        icon: Icons.eco,
        message: 'This session is complete.',
      );
    }

    final hasCurrent = _index < seq.length;
    final pastCount = hasCurrent ? _index : seq.length;
    // The trailing slot is always rendered: either the current question, or
    // (once every item is answered) a "session complete" note — so a
    // reopened, fully-answered session still reads as a finished transcript
    // rather than trailing off abruptly.
    final itemCount = pastCount + 1;
    // A leading slot carries the answered/total counter — it used to live in
    // the scaffold's header actions, but that collides with the hub's corner
    // tab buttons now occupying the top-right of the screen.
    final showCounter = form != null && form.total > 0;
    final counterOffset = showCounter ? 1 : 0;

    return ListView.builder(
      controller: _scrollController,
      padding: const EdgeInsets.fromLTRB(
        ASpacing.lg,
        ASpacing.sm,
        ASpacing.lg,
        ListenButton.overlayClearance,
      ),
      itemCount: itemCount + counterOffset,
      itemBuilder: (context, i) {
        if (showCounter && i == 0) {
          return Padding(
            padding: const EdgeInsets.only(bottom: ASpacing.md),
            child: Text(
              '${form.answered} / ${form.total}',
              style: TextStyle(color: context.aColors.textSecondary),
            ),
          );
        }
        i -= counterOffset;
        if (i < pastCount) {
          if (i == _editingIndex) {
            return Padding(
              padding: const EdgeInsets.symmetric(vertical: ASpacing.sm),
              child: _CurrentQuestion(
                key: ValueKey('edit-${seq[i].item.id}'),
                step: seq[i],
                isOpen: form!.isOpen,
                submitting: _submitting,
                textController: _editText,
                onSubmitOpen: (v) => _submitEdit(i, v),
                onSubmitScale: (v) => _submitEdit(i, '$v'),
                onCancel: _cancelEdit,
              ),
            );
          }
          return _AnsweredEntry(
            step: seq[i],
            onEdit: _submitting ? null : () => _startEdit(i),
          );
        }
        if (hasCurrent) {
          return Padding(
            padding: const EdgeInsets.only(top: ASpacing.md),
            child: _CurrentQuestion(
              key: ValueKey(seq[_index].item.id),
              step: seq[_index],
              isOpen: form!.isOpen,
              submitting: _submitting,
              textController: _text,
              onSubmitOpen: _submit,
              onSubmitScale: (v) => _submit('$v'),
            ),
          );
        }
        return const Padding(
          padding: EdgeInsets.only(top: ASpacing.lg),
          child: _SessionCompleteNote(),
        );
      },
    );
  }
}

class _AnsweredEntry extends StatelessWidget {
  const _AnsweredEntry({required this.step, this.onEdit});

  final ({FormItem item, FormScale? scale, String instruction}) step;
  final VoidCallback? onEdit;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final scale = step.scale;
    final response = step.item.response;
    final answerLabel = scale != null ? '$response / ${scale.max}' : response;

    return Padding(
      padding: const EdgeInsets.symmetric(vertical: ASpacing.xs),
      child: APressable(
        onTap: onEdit,
        semanticLabel: 'Edit answer',
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: ASpacing.xs),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Text(
                  step.item.text,
                  style: TextStyle(color: colors.textSecondary),
                ),
              ),
              const SizedBox(width: ASpacing.md),
              Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: ASpacing.md,
                  vertical: ASpacing.xs,
                ),
                decoration: BoxDecoration(
                  border: Border.all(color: colors.separator),
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Text(
                  answerLabel,
                  style: TextStyle(
                    color: colors.success,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              if (onEdit != null) ...[
                const SizedBox(width: ASpacing.xs),
                Icon(Icons.edit_outlined, size: 16, color: colors.textTertiary),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _CurrentQuestion extends StatelessWidget {
  const _CurrentQuestion({
    super.key,
    required this.step,
    required this.isOpen,
    required this.submitting,
    required this.textController,
    required this.onSubmitOpen,
    required this.onSubmitScale,
    this.onCancel,
  });

  final ({FormItem item, FormScale? scale, String instruction}) step;
  final bool isOpen;
  final bool submitting;
  final TextEditingController textController;
  final ValueChanged<String> onSubmitOpen;
  final ValueChanged<int> onSubmitScale;

  /// Non-null only when this is editing a past answer (see
  /// `_QuestionnaireFormScreenState._startEdit`) — shows a "Cancel" action
  /// so backing out doesn't require submitting a value.
  final VoidCallback? onCancel;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final scale = step.scale;

    return ACard.elevated(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (onCancel != null)
            Align(
              alignment: Alignment.centerRight,
              child: TextButton(
                onPressed: submitting ? null : onCancel,
                child: const Text('Cancel'),
              ),
            ),
          if (step.instruction.isNotEmpty) ...[
            Text(
              step.instruction,
              style: TextStyle(color: colors.textSecondary),
            ),
            const SizedBox(height: ASpacing.sm),
          ],
          Text(
            step.item.text,
            textAlign: TextAlign.center,
            style: Theme.of(context).textTheme.titleLarge,
          ),
          const SizedBox(height: ASpacing.lg),
          if (isOpen || scale == null)
            _OpenField(
              controller: textController,
              submitting: submitting,
              onSubmit: onSubmitOpen,
            )
          else
            ALikertSlider(
              min: scale.min,
              max: scale.max,
              value: step.item.response.isNotEmpty
                  ? int.tryParse(step.item.response)
                  : null,
              minLabel: scale.labels.isNotEmpty ? scale.labels.first : null,
              maxLabel: scale.labels.length > 1 ? scale.labels.last : null,
              enabled: !submitting,
              onChangeEnd: onSubmitScale,
            ),
        ],
      ),
    );
  }
}

class _OpenField extends StatelessWidget {
  const _OpenField({
    required this.controller,
    required this.submitting,
    required this.onSubmit,
  });

  final TextEditingController controller;
  final bool submitting;
  final ValueChanged<String> onSubmit;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: controller,
          enabled: !submitting,
          textInputAction: TextInputAction.done,
          decoration: const InputDecoration(hintText: 'Your answer'),
          onSubmitted: (v) {
            if (v.trim().isNotEmpty) onSubmit(v.trim());
          },
        ),
        const SizedBox(height: ASpacing.md),
        AButton(
          label: 'Save',
          loading: submitting,
          onPressed: submitting
              ? null
              : () {
                  final v = controller.text.trim();
                  if (v.isNotEmpty) onSubmit(v);
                },
        ),
      ],
    );
  }
}

class _SessionCompleteNote extends StatelessWidget {
  const _SessionCompleteNote();

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        Icon(Icons.eco, size: 18, color: colors.success),
        const SizedBox(width: ASpacing.sm),
        Text(
          'This session is complete.',
          style: TextStyle(color: colors.textTertiary),
        ),
      ],
    );
  }
}
