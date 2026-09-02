import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/onboarding_service.dart';

/// Native form for onboarding `ask` nodes (preferred name, pronouns,
/// safety contact). Submits the whole field set in one POST so optional
/// values land before the engine auto-advances.
class AskFormScreen extends StatefulWidget {
  final OnboardingService service;

  const AskFormScreen({super.key, required this.service});

  @override
  State<AskFormScreen> createState() => _AskFormScreenState();
}

class _AskFormScreenState extends State<AskFormScreen> {
  OnboardingAsk? _ask;
  bool _loading = true;
  bool _submitting = false;
  String? _error;
  final Map<String, TextEditingController> _controllers = {};

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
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
      final ask = await widget.service.fetchAsk();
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
    final facts = <String, String>{};
    for (final field in ask.fields) {
      final v = _controllers[field.key]?.text.trim() ?? '';
      if (field.required && v.isEmpty) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('${field.label.isEmpty ? field.key : field.label} is needed')),
        );
        return;
      }
      if (v.isNotEmpty) facts[field.key] = v;
    }
    setState(() => _submitting = true);
    try {
      await widget.service.submitFacts(facts);
      if (!mounted) return;
      Navigator.of(context).pop(true);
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
    final ask = _ask;
    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        title: Text(ask == null
            ? 'A few details'
            : ask.nodeId.replaceAll('_', ' ')),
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
              : ask == null
                  ? const AEmptyState(
                      icon: Icons.check_circle_outline,
                      message: 'Nothing to fill in right now.',
                    )
                  : _formBody(colors, ask),
    );
  }

  Widget _formBody(AenimaColors colors, OnboardingAsk ask) {
    return SafeArea(
      child: ListView(
        padding: const EdgeInsets.all(ASpacing.xl),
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
      ),
    );
  }
}
