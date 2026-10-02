import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'paper_mode_service.dart';
import 'paper_theme.dart';
import 'presence/presence_mood.dart';
import 'presence/presence_visual.dart';
import 'presence_style_service.dart';

/// Every presence style running at once, so they can be compared directly
/// instead of one restart at a time.
///
/// The mood picker and the voice slider stand in for a live session: they
/// drive all the tiles together, which is the only practical way to check
/// that speaking actually looks different from listening. Tapping a tile
/// selects it for the session screen; the sheet stays open so the
/// comparison can continue.
class PresenceGalleryScreen extends ConsumerStatefulWidget {
  const PresenceGalleryScreen({super.key, this.embedded = false});

  /// When true, skip the Material [Scaffold]/[AppBar] so a host can wrap
  /// the grid in its own page chrome.
  final bool embedded;

  @override
  ConsumerState<PresenceGalleryScreen> createState() =>
      _PresenceGalleryScreenState();
}

class _PresenceGalleryScreenState extends ConsumerState<PresenceGalleryScreen> {
  SessionMood _mood = SessionMood.speaking;
  double _amplitude = 0.55;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final selected = ref.watch(presenceStyleProvider);
    final body = Column(
      children: [
        _controls(colors),
        const Divider(height: 1),
        Expanded(
          child: GridView.count(
            crossAxisCount: 2,
            childAspectRatio: 0.78,
            padding: const EdgeInsets.all(12),
            mainAxisSpacing: 12,
            crossAxisSpacing: 12,
            children: [
              for (final style in PresenceStyle.values)
                _StyleTile(
                  style: style,
                  mood: _mood,
                  amplitude: _amplitude,
                  selected: style == selected,
                  onTap: () =>
                      ref.read(presenceStyleProvider.notifier).select(style),
                ),
            ],
          ),
        ),
      ],
    );

    if (widget.embedded) return body;

    final palette = PaperPalette.of(context);
    return Theme(
      data: KodamaTheme.forBrightness(palette.brightness),
      child: Scaffold(
        backgroundColor: Colors.transparent,
        appBar: AppBar(title: const Text('Presence visual')),
        body: PaperSurface(child: body),
      ),
    );
  }

  Widget _controls(AenimaColors colors) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text('Mood', style: TextStyle(color: colors.textSecondary)),
              const SizedBox(width: 16),
              Expanded(
                child: DropdownButton<SessionMood>(
                  value: _mood,
                  isExpanded: true,
                  underline: const SizedBox.shrink(),
                  items: [
                    for (final mood in SessionMood.values)
                      DropdownMenuItem(value: mood, child: Text(mood.name)),
                  ],
                  onChanged: (mood) {
                    if (mood != null) setState(() => _mood = mood);
                  },
                ),
              ),
            ],
          ),
          Row(
            children: [
              Text('Voice', style: TextStyle(color: colors.textSecondary)),
              Expanded(
                child: Slider(
                  value: _amplitude,
                  onChanged: (value) => setState(() => _amplitude = value),
                ),
              ),
              SizedBox(
                width: 36,
                child: Text(
                  _amplitude.toStringAsFixed(2),
                  style: TextStyle(color: colors.textTertiary),
                ),
              ),
            ],
          ),
          Row(
            children: [
              Text('Paper', style: TextStyle(color: colors.textSecondary)),
              const SizedBox(width: 16),
              SegmentedButton<PaperMode>(
                showSelectedIcon: false,
                segments: [
                  for (final mode in PaperMode.values)
                    ButtonSegment(value: mode, label: Text(mode.label)),
                ],
                selected: {ref.watch(paperModeProvider)},
                onSelectionChanged: (selection) => ref
                    .read(paperModeProvider.notifier)
                    .select(selection.single),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _StyleTile extends StatelessWidget {
  const _StyleTile({
    required this.style,
    required this.mood,
    required this.amplitude,
    required this.selected,
    required this.onTap,
  });

  final PresenceStyle style;
  final SessionMood mood;
  final double amplitude;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final ink = PaperPalette.of(context).text;
    final ground = PaperPalette.of(context).ground;

    return GestureDetector(
      onTap: onTap,
      child: Container(
        color: Colors.transparent,
        foregroundDecoration: BoxDecoration(
          border: Border.all(
            color: selected ? KodamaColors.accent : colors.separator,
            width: selected ? 2 : 1,
          ),
        ),
        child: Stack(
          fit: StackFit.expand,
          children: [
            PresenceVisual(
              style: style,
              mood: mood,
              amplitude: amplitude,
              errorTint: mood == SessionMood.error,
            ),
            Positioned(
              left: 0,
              right: 0,
              bottom: 0,
              child: Container(
                padding: const EdgeInsets.fromLTRB(8, 6, 8, 8),
                color: ground.withValues(alpha: 0.82),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            style.label,
                            style: TextStyle(
                              color: ink,
                              fontSize: 13,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        if (selected)
                          const Icon(
                            Icons.check,
                            size: 14,
                            color: KodamaColors.accent,
                          ),
                      ],
                    ),
                    Text(
                      style.blurb,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: ink.withValues(alpha: 0.55),
                        fontSize: 11,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
