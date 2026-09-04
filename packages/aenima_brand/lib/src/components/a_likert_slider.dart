import 'package:flutter/material.dart';

import '../context_ext.dart';
import '../tokens/aenima_spacing.dart';

/// A discrete slider for answering a Likert-style scale item, with the
/// currently-tracked value shown as a large live label — replaces a row of
/// `min..max` tap targets with a single drag gesture.
///
/// ```dart
/// ALikertSlider(
///   min: 1,
///   max: 5,
///   value: 3,
///   minLabel: 'strongly disagree',
///   maxLabel: 'strongly agree',
///   onChangeEnd: (v) => submit('$v'),
/// )
/// ```
class ALikertSlider extends StatefulWidget {
  const ALikertSlider({
    super.key,
    required this.min,
    required this.max,
    this.value,
    this.minLabel,
    this.maxLabel,
    this.enabled = true,
    this.onChangeEnd,
  });

  /// Lower bound of the scale (inclusive).
  final int min;

  /// Upper bound of the scale (inclusive).
  final int max;

  /// The item's current/previous response, if any. When null, the slider
  /// starts at the midpoint of [min]..[max] and is clearly marked as not
  /// yet answered until the donor drags it.
  final int? value;

  final String? minLabel;
  final String? maxLabel;
  final bool enabled;

  /// Fired once, when the donor releases the thumb — mirrors the
  /// "answers upsert immediately" behavior of the button row it replaces.
  final ValueChanged<int>? onChangeEnd;

  @override
  State<ALikertSlider> createState() => _ALikertSliderState();
}

class _ALikertSliderState extends State<ALikertSlider> {
  late double _value;
  bool _touched = false;

  @override
  void initState() {
    super.initState();
    _value = (widget.value ?? _midpoint).toDouble();
    _touched = widget.value != null;
  }

  int get _midpoint => ((widget.min + widget.max) / 2).round();

  @override
  void didUpdateWidget(ALikertSlider oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.min != widget.min ||
        oldWidget.max != widget.max ||
        oldWidget.value != widget.value) {
      _value = (widget.value ?? _midpoint).toDouble();
      _touched = widget.value != null;
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final divisions = widget.max - widget.min;

    return Column(
      children: [
        Text(
          _touched ? '${_value.round()}' : '–',
          style: context.aText.displaySmall?.copyWith(
            color: widget.enabled ? colors.accent : colors.textTertiary,
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: ASpacing.xs),
        Slider(
          min: widget.min.toDouble(),
          max: widget.max.toDouble(),
          divisions: divisions > 0 ? divisions : null,
          value: _value,
          onChanged: widget.enabled
              ? (v) => setState(() {
                    _value = v;
                    _touched = true;
                  })
              : null,
          onChangeEnd: widget.enabled
              ? (v) => widget.onChangeEnd?.call(v.round())
              : null,
        ),
        if (widget.minLabel != null || widget.maxLabel != null)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: ASpacing.sm),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Expanded(
                  child: Text(
                    widget.minLabel ?? '',
                    style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
                  ),
                ),
                Expanded(
                  child: Text(
                    widget.maxLabel ?? '',
                    textAlign: TextAlign.end,
                    style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }
}
