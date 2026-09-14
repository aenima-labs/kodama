import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../main.dart';
import '../platform_api.dart';
import '../widgets.dart';
import 'eval_run_page.dart';

class ComparePage extends StatelessWidget {
  const ComparePage({super.key, required this.runA, required this.runB});
  final String runA;
  final String runB;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    return Scaffold(
      appBar: AppBar(title: const Text('Compare runs')),
      body: FutureBuilder<RunComparison>(
        future: api.compare(runA, runB),
        builder: (context, snap) {
          if (snap.hasError) {
            return AEmptyState(icon: Icons.error_outline, message: '${snap.error}', isError: true);
          }
          if (!snap.hasData) return const Center(child: CircularProgressIndicator());
          final cmp = snap.data!;
          Color changeColor(String change) => switch (change) {
                'fixed' => Colors.green.shade400,
                'regressed' => scheme.error,
                'only_a' || 'only_b' => Colors.amber.shade400,
                _ => scheme.outline,
              };
          return ListView(
            padding: const EdgeInsets.all(24),
            children: [
              Row(children: [
                Expanded(child: _RunCard(label: 'A (baseline)', run: cmp.a)),
                const SizedBox(width: 16),
                Expanded(child: _RunCard(label: 'B (candidate)', run: cmp.b)),
              ]),
              const SizedBox(height: 16),
              Wrap(spacing: 8, runSpacing: 8, children: [
                for (final e in cmp.summary.entries)
                  Chip(
                    label: Text('${e.key.replaceAll('_', ' ')}: ${e.value}'),
                    side: BorderSide(color: changeColor(e.key)),
                  ),
              ]),
              const SizedBox(height: 24),
              Text('Cases', style: text.titleMedium),
              const SizedBox(height: 8),
              ACard(
                padding: EdgeInsets.zero,
                child: Column(children: [
                  for (final c in cmp.cases)
                    ListTile(
                      leading: SizedBox(
                        width: 90,
                        child: Text(c.change.replaceAll('_', ' '),
                            style: text.labelMedium?.copyWith(color: changeColor(c.change))),
                      ),
                      title: Text(c.caseId),
                      subtitle: Text([
                        'A: ${_pf(c.passedA)}',
                        'B: ${_pf(c.passedB)}',
                        if (c.newFailures.isNotEmpty) 'new: ${c.newFailures.join(', ')}',
                        if (c.resolvedFailures.isNotEmpty) 'resolved: ${c.resolvedFailures.join(', ')}',
                      ].join(' · ')),
                    ),
                ]),
              ),
            ],
          );
        },
      ),
    );
  }

  static String _pf(bool? v) => v == null ? '—' : (v ? 'pass' : 'fail');
}

class _RunCard extends StatelessWidget {
  const _RunCard({required this.label, required this.run});
  final String label;
  final EvalRun run;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return ACard(
      child: InkWell(
        onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => EvalRunPage(runId: run.id))),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(label, style: text.labelSmall),
            const SizedBox(height: 4),
            Row(children: [
              Text('${run.packId} ${run.packVersion.isEmpty ? '' : 'v${run.packVersion}'}', style: text.titleMedium),
              const SizedBox(width: 8),
              StatusBadge(status: run.status),
            ]),
            Text('${fmtTime(run.createdAt)} · ${run.nPass}/${run.nCases} passed', style: text.bodySmall),
            if (run.notes.isNotEmpty) Text(run.notes, style: text.bodySmall),
          ],
        ),
      ),
    );
  }
}
