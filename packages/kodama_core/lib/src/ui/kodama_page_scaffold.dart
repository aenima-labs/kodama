import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';
import 'paper_theme.dart';

/// Cinzel, all-caps page title used by self-portrait, transcript, and
/// knowledge-base panes — larger and more spaced than body `titleLarge`.
TextStyle kodamaPageTitleStyle(Color color) => GoogleFonts.cinzel(
  color: color,
  fontSize: 28,
  fontWeight: FontWeight.w600,
  letterSpacing: 2.4,
  height: 36 / 28,
);

String kodamaPageTitleText(String title) => title.toUpperCase();

/// Extra space below the status bar / Dynamic Island before a page title.
/// The right-rail starts at the safe-area top (still above titles); titles
/// sit lower so the island does not crowd them.
const double kodamaPageTitleTopGap = ASpacing.lg;

/// Shared shell for Kodama pages (self-portrait, transcript, settings,
/// activity, speaking) —
/// installs the Kodama theme for the current paper, with a transparent
/// header whose title uses [kodamaPageTitleStyle]. The page does not paint
/// its own sheet; it sits on the app's [PaperSurface].
class KodamaPageScaffold extends StatelessWidget {
  const KodamaPageScaffold({
    super.key,
    required this.title,
    required this.body,
    this.actions = const [],
    this.showCloseButton = true,
  });

  final String title;
  final Widget body;
  final List<Widget> actions;

  /// Shows a close (×) icon that pops the nearest navigator. Pane-hosted
  /// screens pass false — leaving a page is switching the rail, not a pop.
  final bool showCloseButton;

  @override
  Widget build(BuildContext context) {
    final palette = PaperPalette.of(context);
    return Theme(
      data: KodamaTheme.forBrightness(palette.brightness),
      child: Builder(
        builder: (context) {
          final colors = context.aColors;
          return Scaffold(
            backgroundColor: Colors.transparent,
            body: SafeArea(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(
                      ASpacing.sm,
                      kodamaPageTitleTopGap,
                      ASpacing.lg,
                      ASpacing.sm,
                    ),
                    child: Row(
                      children: [
                        if (showCloseButton)
                          IconButton(
                            icon: Icon(
                              Icons.close,
                              color: colors.textSecondary,
                            ),
                            tooltip: 'Close',
                            onPressed: () => Navigator.of(context).maybePop(),
                          )
                        else
                          const SizedBox(width: ASpacing.sm),
                        Expanded(
                          child: Text(
                            kodamaPageTitleText(title),
                            style: kodamaPageTitleStyle(colors.textPrimary),
                            maxLines: 2,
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
