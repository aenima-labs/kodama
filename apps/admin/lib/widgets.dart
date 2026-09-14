import 'package:flutter/material.dart';

import 'platform_api.dart';

/// Coloured pill for presence and run statuses.
class StatusBadge extends StatelessWidget {
  const StatusBadge({super.key, required this.status});
  final String status;

  static Color colorFor(String status, ColorScheme scheme) => switch (status) {
        'active' || 'passed' => Colors.green.shade400,
        'provisioning' || 'queued' || 'running' => Colors.amber.shade400,
        'paused' => Colors.blueGrey.shade300,
        'retired' => scheme.outline,
        'failed' || 'error' => scheme.error,
        _ => scheme.outline,
      };

  @override
  Widget build(BuildContext context) {
    final color = colorFor(status, Theme.of(context).colorScheme);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.15),
        border: Border.all(color: color.withValues(alpha: 0.6)),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        status.isEmpty ? '—' : status,
        style: Theme.of(context).textTheme.labelSmall?.copyWith(color: color, letterSpacing: 0.4),
      ),
    );
  }
}

class OperatorChip extends StatelessWidget {
  const OperatorChip({super.key, required this.operator, required this.onSignOut});
  final Operator operator;
  final Future<void> Function() onSignOut;

  @override
  Widget build(BuildContext context) {
    return PopupMenuButton<String>(
      tooltip: operator.email,
      onSelected: (v) {
        if (v == 'signout') onSignOut();
      },
      itemBuilder: (_) => [
        PopupMenuItem(enabled: false, child: Text(operator.email)),
        const PopupMenuItem(value: 'signout', child: Text('Sign out')),
      ],
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8),
        child: CircleAvatar(
          radius: 16,
          backgroundImage: operator.picture.isNotEmpty ? NetworkImage(operator.picture) : null,
          child: operator.picture.isEmpty
              ? Text(operator.email.isEmpty ? '?' : operator.email[0].toUpperCase())
              : null,
        ),
      ),
    );
  }
}

String fmtTime(DateTime? t) {
  if (t == null) return '—';
  String two(int n) => n.toString().padLeft(2, '0');
  return '${t.year}-${two(t.month)}-${two(t.day)} ${two(t.hour)}:${two(t.minute)}';
}

void showError(BuildContext context, Object e) {
  ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('$e')));
}
