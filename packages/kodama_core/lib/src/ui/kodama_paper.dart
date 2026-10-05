import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'paper_mode_service.dart';
import 'paper_theme.dart';

/// A family app's single sheet. Every route — presence, settings,
/// knowledge base, login — sits on the paper chosen in Presence visual,
/// with type in that paper's ink.
class KodamaPaper extends ConsumerWidget {
  const KodamaPaper({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final mode = ref.watch(paperModeProvider);
    final palette = PaperPalette.resolve(
      mode,
      MediaQuery.platformBrightnessOf(context),
    );
    final overlay = palette.brightness == Brightness.dark
        ? SystemUiOverlayStyle.light
        : SystemUiOverlayStyle.dark;
    return PaperModeScope(
      mode: mode,
      child: Theme(
        data: KodamaTheme.forBrightness(palette.brightness),
        child: AnnotatedRegion<SystemUiOverlayStyle>(
          value: overlay.copyWith(
            statusBarColor: Colors.transparent,
            systemNavigationBarColor: Colors.transparent,
          ),
          child: PaperSurface(child: child),
        ),
      ),
    );
  }
}
