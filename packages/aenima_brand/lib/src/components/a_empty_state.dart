import 'package:flutter/material.dart';

import '../context_ext.dart';
import '../tokens/aenima_spacing.dart';
import 'a_button.dart';

/// A standard empty/error state: icon + message + optional retry action.
///
/// Replaces the repeated ad-hoc `Column(children: [Icon(...), Text(...)])`
/// blocks scattered across screens.
///
/// ```dart
/// AEmptyState(
///   icon: Icons.folder_open,
///   message: 'No compiled pages yet.',
/// )
/// AEmptyState(
///   icon: Icons.error_outline,
///   message: error.toString(),
///   isError: true,
///   actionLabel: 'Retry',
///   onAction: _refresh,
/// )
/// ```
class AEmptyState extends StatelessWidget {
  const AEmptyState({
    super.key,
    required this.icon,
    required this.message,
    this.isError = false,
    this.actionLabel,
    this.onAction,
    this.actionLoading = false,
  });

  final IconData icon;
  final String message;
  final bool isError;
  final String? actionLabel;
  final VoidCallback? onAction;
  final bool actionLoading;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final iconColor = isError ? colors.error : colors.textTertiary;

    return Center(
      child: Padding(
        padding: const EdgeInsets.all(ASpacing.xl),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 56, color: iconColor),
            const SizedBox(height: ASpacing.md),
            Text(
              message,
              textAlign: TextAlign.center,
              style: TextStyle(
                color: isError ? colors.error : colors.textTertiary,
              ),
            ),
            if (actionLabel != null && onAction != null) ...[
              const SizedBox(height: ASpacing.lg),
              AButton.icon(
                icon: Icons.refresh,
                label: actionLabel,
                size: AButtonSize.medium,
                variant: AButtonVariant.outlined,
                loading: actionLoading,
                onPressed: onAction,
              ),
            ],
          ],
        ),
      ),
    );
  }
}
