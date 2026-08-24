import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/onboarding_service.dart';

/// One-item-at-a-time self-portrait form. Likert chips for scaled
/// instruments; a text field for CRT-2. Answers upsert immediately so
/// leaving the route is a pause, not a loss.
class QuestionnaireFormScreen extends StatefulWidget {
  final OnboardingService service;
  final String? ref;

  const QuestionnaireFormScreen({super.key, required this.service, this.ref});

  @override
  State<QuestionnaireFormScreen> createState() => _QuestionnaireFormScreenState();
}

class _QuestionnaireFormScreenState extends State<QuestionnaireFormScreen> {
  OnboardingForm? _form;
  int _index = 0;
  bool _loading = true;
  bool _submitting = false;
  String? _error;
  final _text = TextEditingController();

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _text.dispose();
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
    final step = form.sequence[_index];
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
        Navigator.of(context).pop();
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
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Could not save: $e')),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final form = _form;
    final seq = form?.sequence ?? const [];
    final total = form?.total ?? 0;
    final progress = form == null ? '' : '${form.answered} / $total';

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        title: Text(form?.name.isNotEmpty == true ? form!.name : 'Self-portrait'),
        actions: [
          if (progress.isNotEmpty)
            Center(
              child: Padding(
                padding: const EdgeInsets.only(right: ASpacing.lg),
                child: Text(progress, style: TextStyle(color: colors.textSecondary)),
              ),
            ),
        ],
      ),
      body: _loading
          ? const ALoadingView(label: 'Loading…')
          : _error != null
              ? AEmptyState(
                  icon: Icons.error_outline,
                  message: _error!,
                  isError: true,
                  actionLabel: 'Retry',
                  onAction: _load,
                )
              : seq.isEmpty
                  ? const AEmptyState(
                      icon: Icons.check_circle_outline,
                      message: 'This session is complete.',
                    )
                  : _itemBody(colors, form!, seq[_index.clamp(0, seq.length - 1)]),
    );
  }

  Widget _itemBody(
    AenimaColors colors,
    OnboardingForm form,
    ({FormItem item, FormScale? scale, String instruction}) step,
  ) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.all(ASpacing.xl),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (step.instruction.isNotEmpty) ...[
              Text(step.instruction, style: TextStyle(color: colors.textSecondary)),
              const SizedBox(height: ASpacing.md),
            ],
            Expanded(
              child: Center(
                child: Text(
                  step.item.text,
                  textAlign: TextAlign.center,
                  style: Theme.of(context).textTheme.titleLarge,
                ),
              ),
            ),
            if (form.isOpen || step.scale == null)
              _openField(colors)
            else
              _likert(step.scale!),
          ],
        ),
      ),
    );
  }

  Widget _openField(AenimaColors colors) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: _text,
          enabled: !_submitting,
          textInputAction: TextInputAction.done,
          decoration: const InputDecoration(hintText: 'Your answer'),
          onSubmitted: (v) {
            if (v.trim().isNotEmpty) _submit(v.trim());
          },
        ),
        const SizedBox(height: ASpacing.md),
        AButton(
          label: 'Save',
          loading: _submitting,
          onPressed: _submitting
              ? null
              : () {
                  final v = _text.text.trim();
                  if (v.isNotEmpty) _submit(v);
                },
        ),
      ],
    );
  }

  Widget _likert(FormScale scale) {
    final labels = scale.labels;
    return Column(
      children: [
        if (labels.length >= 2)
          Padding(
            padding: const EdgeInsets.only(bottom: ASpacing.sm),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Expanded(
                  child: Text(labels.first, style: Theme.of(context).textTheme.bodySmall),
                ),
                Expanded(
                  child: Text(labels.last,
                      textAlign: TextAlign.end, style: Theme.of(context).textTheme.bodySmall),
                ),
              ],
            ),
          ),
        Wrap(
          alignment: WrapAlignment.center,
          spacing: ASpacing.sm,
          runSpacing: ASpacing.sm,
          children: [
            for (var n = scale.min; n <= scale.max; n++)
              AButton(
                label: '$n',
                size: AButtonSize.medium,
                variant: AButtonVariant.outlined,
                onPressed: _submitting ? null : () => _submit('$n'),
              ),
          ],
        ),
      ],
    );
  }
}
