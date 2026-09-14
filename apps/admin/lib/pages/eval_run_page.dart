import 'dart:convert';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../main.dart';
import '../platform_api.dart';
import '../widgets.dart';

class EvalRunPage extends StatefulWidget {
  const EvalRunPage({super.key, required this.runId});
  final String runId;

  @override
  State<EvalRunPage> createState() => _EvalRunPageState();
}

class _EvalRunPageState extends State<EvalRunPage> {
  late Future<(EvalRun, List<EvalRunCase>)> _future = api.run(widget.runId);

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return FutureBuilder<(EvalRun, List<EvalRunCase>)>(
      future: _future,
      builder: (context, snap) {
        if (snap.hasError) {
          return Scaffold(
            appBar: AppBar(),
            body: AEmptyState(icon: Icons.error_outline, message: '${snap.error}', isError: true),
          );
        }
        if (!snap.hasData) {
          return Scaffold(appBar: AppBar(), body: const Center(child: CircularProgressIndicator()));
        }
        final (run, cases) = snap.data!;
        return Scaffold(
          appBar: AppBar(
            title: Row(children: [
              Text('${run.packId} run'),
              const SizedBox(width: 12),
              StatusBadge(status: run.status),
            ]),
            actions: [
              IconButton(
                tooltip: 'Refresh',
                onPressed: () => setState(() => _future = api.run(widget.runId)),
                icon: const Icon(Icons.refresh),
              ),
            ],
          ),
          body: ListView(
            padding: const EdgeInsets.all(24),
            children: [
              ACard(
                child: Wrap(spacing: 24, runSpacing: 8, children: [
                  _kv('Run id', run.id),
                  _kv('Pack version', run.packVersion.isEmpty ? '—' : run.packVersion),
                  _kv('Started', fmtTime(run.createdAt)),
                  _kv('Finished', fmtTime(run.finishedAt)),
                  _kv('Passed', '${run.nPass}/${run.nCases}'),
                  _kv('Requested by', run.requestedBy.isEmpty ? '—' : run.requestedBy),
                  if (run.notes.isNotEmpty) _kv('Notes', run.notes),
                  if (run.error.isNotEmpty) _kv('Error', run.error),
                ]),
              ),
              const SizedBox(height: 24),
              Text('Cases', style: text.titleMedium),
              const SizedBox(height: 8),
              if (cases.isEmpty)
                Text(run.isDone ? 'No graded cases were reported.' : 'Waiting for the job to report results…',
                    style: text.bodySmall)
              else
                ACard(
                  padding: EdgeInsets.zero,
                  child: Column(children: [
                    for (final c in cases)
                      ListTile(
                        leading: Icon(
                          c.passed ? Icons.check_circle : Icons.cancel,
                          color: c.passed ? Colors.green.shade400 : Theme.of(context).colorScheme.error,
                        ),
                        title: Text(c.caseId),
                        subtitle: Text([
                          if (c.failedChecks.isNotEmpty) 'failed: ${c.failedChecks.join(', ')}',
                          if (c.error.isNotEmpty) c.error,
                          '${c.elapsedSec.toStringAsFixed(1)}s',
                        ].join(' · ')),
                        trailing: const Icon(Icons.chevron_right),
                        onTap: () => Navigator.of(context).push(MaterialPageRoute(
                          builder: (_) => _CasePage(runId: run.id, caseId: c.caseId),
                        )),
                      ),
                  ]),
                ),
            ],
          ),
        );
      },
    );
  }

  Widget _kv(String k, String v) => Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(k, style: Theme.of(context).textTheme.labelSmall),
          SelectableText(v),
        ],
      );
}

class _CasePage extends StatelessWidget {
  const _CasePage({required this.runId, required this.caseId});
  final String runId;
  final String caseId;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return Scaffold(
      appBar: AppBar(title: Text(caseId)),
      body: FutureBuilder<EvalRunCase>(
        future: api.runCase(runId, caseId),
        builder: (context, snap) {
          if (snap.hasError) {
            return AEmptyState(icon: Icons.error_outline, message: '${snap.error}', isError: true);
          }
          if (!snap.hasData) return const Center(child: CircularProgressIndicator());
          final c = snap.data!;
          final turns = (c.transcript?['turns'] as List<dynamic>?) ?? const [];
          final grades = (c.transcript?['grades'] as List<dynamic>?) ?? const [];
          return ListView(
            padding: const EdgeInsets.all(24),
            children: [
              Row(children: [
                StatusBadge(status: c.passed ? 'passed' : 'failed'),
                const SizedBox(width: 12),
                if (c.failedChecks.isNotEmpty) Text('failed: ${c.failedChecks.join(', ')}'),
              ]),
              if (c.error.isNotEmpty) ...[
                const SizedBox(height: 8),
                Text(c.error, style: TextStyle(color: Theme.of(context).colorScheme.error)),
              ],
              const SizedBox(height: 24),
              Text('Transcript', style: text.titleMedium),
              const SizedBox(height: 8),
              if (turns.isEmpty) Text('No turns recorded.', style: text.bodySmall),
              for (final t in turns.cast<Map<String, dynamic>>()) _Turn(turn: t),
              const SizedBox(height: 24),
              Text('Grades', style: text.titleMedium),
              const SizedBox(height: 8),
              if (grades.isEmpty) Text('No grades recorded.', style: text.bodySmall),
              for (final g in grades.cast<Map<String, dynamic>>())
                ListTile(
                  dense: true,
                  leading: Icon(
                    (g['passed'] as bool? ?? false) ? Icons.check : Icons.close,
                    color: (g['passed'] as bool? ?? false) ? Colors.green.shade400 : Theme.of(context).colorScheme.error,
                  ),
                  title: Text('${g['check'] ?? ''}'),
                  subtitle: Text('${g['detail'] ?? ''}'),
                ),
              const SizedBox(height: 24),
              ExpansionTile(
                title: const Text('Raw JSON'),
                children: [
                  SelectableText(
                    const JsonEncoder.withIndent('  ').convert({'transcript': c.transcript, 'grades': c.grades}),
                    style: text.bodySmall?.copyWith(fontFamily: 'monospace'),
                  ),
                ],
              ),
            ],
          );
        },
      ),
    );
  }
}

class _Turn extends StatelessWidget {
  const _Turn({required this.turn});
  final Map<String, dynamic> turn;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final outcome = turn['outcome'] as Map<String, dynamic>? ?? const {};
    final segments = (outcome['segments'] as List<dynamic>?)?.cast<Map<String, dynamic>>() ?? const [];
    final spoken = segments.isNotEmpty
        ? segments.map((s) => s['text'] ?? '').join(' ').trim()
        : (outcome['reply'] as String? ?? '');
    final turnGrades = (turn['grades'] as List<dynamic>?)?.cast<Map<String, dynamic>>() ?? const [];
    final failed = turnGrades.where((g) => g['passed'] == false).toList();
    return ACard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('Turn ${turn['t'] ?? ''} · listener', style: text.labelSmall),
          SelectableText('${turn['user'] ?? ''}'),
          const SizedBox(height: 12),
          Text('Kodama', style: text.labelSmall),
          SelectableText(spoken.isEmpty ? '(no spoken reply)' : spoken),
          if (failed.isNotEmpty) ...[
            const SizedBox(height: 8),
            for (final g in failed)
              Text('✕ ${g['check']}: ${g['detail'] ?? ''}',
                  style: text.bodySmall?.copyWith(color: Theme.of(context).colorScheme.error)),
          ],
        ],
      ),
    );
  }
}
