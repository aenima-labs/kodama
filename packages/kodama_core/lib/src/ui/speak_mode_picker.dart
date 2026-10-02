import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import 'motion.dart';

/// How this device gates a turn, as the donor or listener chooses it.
///
/// Three stacked rows — title plus explanation — so Auto, hold-to-talk,
/// and tap-to-talk are readable before a tap. Styled from [AenimaColors]
/// (ochre accent, mark border) rather than a Material [SegmentedButton],
/// which keeps the Aenima color scheme even on a Kodama page.
///
/// [selectedName] and [onSelected] use the listen-mode names
/// `auto`, `hold`, and `toggle`, so donor and listener can share this
/// widget without sharing a provider.
class SpeakModePicker extends StatelessWidget {
  const SpeakModePicker({
    super.key,
    required this.selectedName,
    required this.onSelected,
  });

  /// `auto`, `hold`, or `toggle`.
  final String selectedName;
  final ValueChanged<String> onSelected;

  static const _options = <_SpeakModeOption>[
    _SpeakModeOption(
      name: 'auto',
      title: 'Auto',
      blurb: 'Kodama starts and ends your turn from voice activity.',
    ),
    _SpeakModeOption(
      name: 'hold',
      title: 'Hold to talk',
      blurb: 'Hold the mic button while you speak.',
    ),
    _SpeakModeOption(
      name: 'toggle',
      title: 'Tap to talk',
      blurb: 'Tap the mic to start, tap again to send.',
    ),
  ];

  @override
  Widget build(BuildContext context) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (var i = 0; i < _options.length; i++) ...[
          if (i > 0) const SizedBox(height: ASpacing.sm),
          _SpeakModeRow(
            option: _options[i],
            selected: _options[i].name == selectedName,
            onTap: () => onSelected(_options[i].name),
          ),
        ],
      ],
    );
  }
}

class _SpeakModeOption {
  const _SpeakModeOption({
    required this.name,
    required this.title,
    required this.blurb,
  });

  final String name;
  final String title;
  final String blurb;
}

class _SpeakModeRow extends StatelessWidget {
  const _SpeakModeRow({
    required this.option,
    required this.selected,
    required this.onTap,
  });

  final _SpeakModeOption option;
  final bool selected;
  final VoidCallback onTap;

  static const _radius = 6.0;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final borderColor = selected
        ? colors.accent.withValues(alpha: 0.85)
        : colors.separator;
    final fill = selected
        ? colors.accent.withValues(alpha: 0.12)
        : Colors.transparent;

    return Semantics(
      button: true,
      selected: selected,
      label: option.title,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: onTap,
        child: AnimatedContainer(
          duration: KMotion.settle,
          curve: KMotion.settleCurve,
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
          decoration: BoxDecoration(
            color: fill,
            borderRadius: BorderRadius.circular(_radius),
            border: Border.all(color: borderColor, width: selected ? 1.5 : 1),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      option.title,
                      style: GoogleFonts.sourceSans3(
                        color: colors.textPrimary,
                        fontSize: 16,
                        height: 1.2,
                        fontWeight: selected
                            ? FontWeight.w600
                            : FontWeight.w400,
                      ),
                    ),
                    const SizedBox(height: 4),
                    Text(
                      option.blurb,
                      style: GoogleFonts.sourceSans3(
                        color: colors.textSecondary,
                        fontSize: 13,
                        height: 1.35,
                      ),
                    ),
                  ],
                ),
              ),
              if (selected) ...[
                const SizedBox(width: 12),
                Icon(Icons.check, size: 18, color: colors.accent),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
