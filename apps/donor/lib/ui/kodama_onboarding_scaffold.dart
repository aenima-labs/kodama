import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

/// Shared shell for the self-portrait screens (status list, questionnaire,
/// ask form) — installs [KodamaTheme.dark] so every themed component below
/// it (AButton, ACard, AEmptyState, text fields, the Likert slider, …)
/// automatically renders in the same forest/parchment register as the main
/// conversation screen, and replaces the stock [AppBar] with a minimal
/// transparent header matching `DonorScreen`'s corner-icon treatment.
class KodamaOnboardingScaffold extends StatelessWidget {
  const KodamaOnboardingScaffold({
    super.key,
    required this.title,
    required this.body,
    this.actions = const [],
    this.showCloseButton = true,
  });

  final String title;
  final Widget body;
  final List<Widget> actions;

  /// Shows a close (×) icon that leaves the self-portrait flow entirely.
  /// Renamed from the old "back" button: with the hub screen swapping
  /// panes in place (see `OnboardingHubScreen`) rather than pushing a new
  /// route per step, `Navigator.maybePop()` from any pane now always means
  /// "leave the flow," never "go to the previous step" — that's handled by
  /// the hub's own corner tab buttons instead.
  final bool showCloseButton;

  @override
  Widget build(BuildContext context) {
    return Theme(
      data: KodamaTheme.dark,
      child: Builder(
        builder: (context) {
          final colors = context.aColors;
          return Scaffold(
            backgroundColor: colors.background,
            body: SafeArea(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(
                      ASpacing.sm,
                      ASpacing.sm,
                      ASpacing.lg,
                      ASpacing.sm,
                    ),
                    child: Row(
                      children: [
                        if (showCloseButton)
                          IconButton(
                            icon: Icon(Icons.close, color: colors.textSecondary),
                            tooltip: 'Close',
                            onPressed: () => Navigator.of(context).maybePop(),
                          )
                        else
                          const SizedBox(width: ASpacing.sm),
                        Expanded(
                          child: Text(
                            title,
                            style: context.aText.titleLarge?.copyWith(
                              color: colors.textPrimary,
                              fontWeight: FontWeight.w600,
                            ),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                        ...actions,
                      ],
                    ),
                  ),
                  Expanded(child: body),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}
