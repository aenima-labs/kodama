import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/ui.dart';

import '../../service/onboarding_labels.dart';
import '../../service/onboarding_screen_tracker.dart';
import '../../service/onboarding_service.dart';

/// Native form for onboarding `ask` nodes (preferred name, pronouns,
/// safety contact). Submits the whole field set in one POST so optional
/// values land before the engine auto-advances.
///
/// With [nodeId] it opens a step the donor already answered, filled with
/// what they said, so they can change it like an earlier page of a
/// questionnaire. Saving that does not move onboarding along.
class AskFormScreen extends ConsumerStatefulWidget {
  final OnboardingService service;

  /// An answered ask step to change, or null for the current step.
  final String? nodeId;

  /// When set, called instead of `Navigator.pop(true)` after a successful
  /// save — used by [DonorPaneShell] to switch back to the self-portrait
  /// overview in place rather than popping the session.
  final VoidCallback? onComplete;

  /// False when hosted inside [DonorPaneShell].
  final bool showCloseButton;

  const AskFormScreen({
    super.key,
    required this.service,
    this.nodeId,
    this.onComplete,
    this.showCloseButton = true,
  });

  @override
  ConsumerState<AskFormScreen> createState() => _AskFormScreenState();
}

class _AskFormScreenState extends ConsumerState<AskFormScreen> {
  OnboardingAsk? _ask;
  bool _loading = true;
  bool _submitting = false;
  String? _error;
  final Map<String, TextEditingController> _controllers = {};

  // Captured in initState so dispose() never calls `ref.read`.
  late final OnboardingScreenOpenCountNotifier _openCount;

  @override
  void initState() {
    super.initState();
    _openCount = ref.read(onboardingScreenOpenCountProvider.notifier);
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
    for (final c in _controllers.values) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final ask = await widget.service.fetchAsk(nodeId: widget.nodeId);
      if (!mounted) return;
      for (final c in _controllers.values) {
        c.dispose();
      }
      _controllers.clear();
      for (final field in ask.fields) {
        _controllers[field.key] = TextEditingController(text: field.value);
      }
      setState(() {
        _ask = ask;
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

  Future<void> _submit() async {
    final ask = _ask;
    if (ask == null || _submitting) return;
    final revising = widget.nodeId != null;
    final facts = <String, String>{};
    for (final field in ask.fields) {
      final v = _controllers[field.key]?.text.trim() ?? '';
      if (field.required && v.isEmpty) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(
              '${field.label.isEmpty ? field.key : field.label} is needed',
            ),
          ),
        );
        return;
      }
      // Changing an earlier step sends cleared optional fields too, so
      // the donor can take back an answer (pronouns, say).
      if (v.isNotEmpty || (revising && field.value.isNotEmpty)) {
        facts[field.key] = v;
      }
    }
    if (facts.isEmpty) {
      _done();
      return;
    }
    setState(() => _submitting = true);
    try {
      await widget.service.submitFacts(facts, nodeId: widget.nodeId);
      if (!mounted) return;
      setState(() => _submitting = false);
      if (revising) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('Saved')));
      }
      _done();
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not save: $e')));
    }
  }

  void _done() {
    if (widget.onComplete != null) {
      widget.onComplete!();
    } else {
      Navigator.of(context).pop(true);
    }
  }

  @override
  Widget build(BuildContext context) {
    final ask = _ask;
    return KodamaPageScaffold(
      title: ask != null ? friendlyAskTitle(ask.nodeId) : 'A few details',
      showCloseButton: widget.showCloseButton,
      body: Builder(builder: _body),
    );
  }

  Widget _body(BuildContext context) {
    final colors = context.aColors;
    final ask = _ask;
    if (_loading) return const KodamaLoadingView();
    if (_error != null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: _load,
      );
    }
    if (ask == null) {
      return const AEmptyState(
        icon: Icons.eco,
        message: 'Nothing to fill in right now.',
      );
    }
    return _formBody(colors, ask);
  }

  Widget _formBody(AenimaColors colors, OnboardingAsk ask) {
    return ListView(
      padding: const EdgeInsets.fromLTRB(
        ASpacing.xl,
        ASpacing.md,
        ASpacing.xl,
        ListenButton.overlayClearance,
      ),
      children: [
        if (ask.goal.trim().isNotEmpty) ...[
          Text(ask.goal.trim(), style: TextStyle(color: colors.textSecondary)),
          const SizedBox(height: ASpacing.lg),
        ],
        for (final field in ask.fields) ...[
          Text(
            field.required
                ? '${field.label.isEmpty ? field.key : field.label} *'
                : (field.label.isEmpty ? field.key : field.label),
            style: TextStyle(color: colors.textPrimary),
          ),
          const SizedBox(height: ASpacing.sm),
          TextField(
            controller: _controllers[field.key],
            enabled: !_submitting,
            textInputAction: TextInputAction.next,
            decoration: InputDecoration(
              hintText: field.required ? 'Required' : 'Optional',
            ),
          ),
          const SizedBox(height: ASpacing.lg),
        ],
        AButton(
          label: 'Save',
          loading: _submitting,
          onPressed: _submitting ? null : _submit,
        ),
      ],
    );
  }
}
