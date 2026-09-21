import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';

import 'motion.dart';

const gcpDevBackendId = 'gcp-dev';
const gcpProdBackendId = 'gcp-prod';

class HouseSwitchOption {
  const HouseSwitchOption({
    required this.id,
    required this.label,
    required this.enabled,
    this.labs = false,
  });

  final String id;
  final String label;
  final bool enabled;
  final bool labs;
}

/// Squared swipe switch: Here / Dev / Prod.
///
/// Unreachable options cannot be selected — a swipe toward them rubber-bands
/// back. "Aenima Labs" fades in centered over Dev and Prod when either is
/// the current house.
class HouseSwitch extends StatefulWidget {
  const HouseSwitch({
    super.key,
    required this.options,
    required this.selectedId,
    required this.onSelect,
  });

  final List<HouseSwitchOption> options;
  final String? selectedId;
  final ValueChanged<String> onSelect;

  @override
  State<HouseSwitch> createState() => _HouseSwitchState();
}

class _HouseSwitchState extends State<HouseSwitch> {
  /// Null when the finger is up; otherwise a 0..(n-1) thumb position.
  double? _dragPos;

  static const _radius = 6.0;
  static const _height = 40.0;
  static const _captionHeight = 14.0;
  static const _captionGap = 6.0;
  static const _inset = 3.0;

  List<HouseSwitchOption> get _options => widget.options;

  int get _selectedIndex {
    final i = _options.indexWhere((o) => o.id == widget.selectedId);
    return i < 0 ? 0 : i;
  }

  double get _rest => _selectedIndex.toDouble();
  double get _pos => _dragPos ?? _rest;

  bool get _labsSelected =>
      _options.any((o) => o.labs && o.id == widget.selectedId);

  int get _hereCount => _options.where((o) => !o.labs).length;
  int get _labsCount => _options.where((o) => o.labs).length;

  void _onDragUpdate(DragUpdateDetails d, double width) {
    final n = _options.length;
    if (n <= 1) return;
    final segment = width / n;
    if (segment <= 0) return;
    setState(() {
      _dragPos = (_pos + d.delta.dx / segment).clamp(0.0, n - 1.0);
    });
  }

  void _onDragEnd(DragEndDetails _) {
    if (_dragPos == null) return;
    final target = _pos.round().clamp(0, _options.length - 1);
    final option = _options[target];
    if (option.enabled && option.id != widget.selectedId) {
      widget.onSelect(option.id);
    }
    setState(() => _dragPos = null);
  }

  void _tap(HouseSwitchOption option) {
    if (!option.enabled || option.id == widget.selectedId) return;
    widget.onSelect(option.id);
  }

  @override
  Widget build(BuildContext context) {
    final mark = KodamaColors.mark;
    final accent = KodamaColors.accent;
    final n = _options.length;
    if (n == 0) return const SizedBox.shrink();

    final dragging = _dragPos != null;
    final trackWidth = (72.0 * n).clamp(144.0, 240.0).toDouble();

    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        SizedBox(
          width: trackWidth,
          height: _captionHeight,
          child: Row(
            children: [
              if (_hereCount > 0)
                Expanded(flex: _hereCount, child: const SizedBox()),
              if (_labsCount > 0)
                Expanded(
                  flex: _labsCount,
                  child: Center(
                    child: AnimatedOpacity(
                      duration: KMotion.settle,
                      curve: KMotion.settleCurve,
                      opacity: _labsSelected ? 1 : 0,
                      child: AnimatedSlide(
                        duration: KMotion.settle,
                        curve: KMotion.settleCurve,
                        offset: _labsSelected
                            ? Offset.zero
                            : const Offset(0, 0.35),
                        child: Text(
                          'Aenima Labs',
                          style: GoogleFonts.sourceSans3(
                            color: mark.withValues(alpha: 0.45),
                            fontSize: 10,
                            height: 1.3,
                            fontWeight: FontWeight.w500,
                            letterSpacing: 1.4,
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: _captionGap),
        SizedBox(
          width: trackWidth,
          height: _height,
          child: LayoutBuilder(
            builder: (context, constraints) {
              final w = constraints.maxWidth;
              final segment = w / n;
              final thumbWidth = segment - 2 * _inset;
              final left = _inset + _pos * segment;
              return GestureDetector(
                behavior: HitTestBehavior.opaque,
                onHorizontalDragUpdate: (d) => _onDragUpdate(d, w),
                onHorizontalDragEnd: _onDragEnd,
                onHorizontalDragCancel: () => setState(() => _dragPos = null),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(_radius),
                    border: Border.all(color: mark.withValues(alpha: 0.28)),
                  ),
                  child: Stack(
                    children: [
                      AnimatedPositioned(
                        duration: dragging ? Duration.zero : KMotion.settle,
                        curve: KMotion.settleCurve,
                        left: left,
                        top: _inset,
                        bottom: _inset,
                        width: thumbWidth,
                        child: IgnorePointer(
                          child: DecoratedBox(
                            decoration: BoxDecoration(
                              color: accent.withValues(alpha: 0.18),
                              borderRadius: BorderRadius.circular(_radius - 2),
                              border: Border.all(
                                color: accent.withValues(alpha: 0.85),
                              ),
                            ),
                          ),
                        ),
                      ),
                      Row(
                        children: [
                          for (final option in _options)
                            Expanded(
                              child: GestureDetector(
                                behavior: HitTestBehavior.opaque,
                                onTap: option.enabled
                                    ? () => _tap(option)
                                    : null,
                                child: Center(
                                  child: Text(
                                    option.label,
                                    style: GoogleFonts.sourceSans3(
                                      color: option.enabled
                                          ? mark.withValues(
                                              alpha:
                                                  option.id == widget.selectedId
                                                  ? 0.95
                                                  : 0.7,
                                            )
                                          : mark.withValues(alpha: 0.28),
                                      fontSize: 14,
                                      height: 1.2,
                                      fontWeight: option.id == widget.selectedId
                                          ? FontWeight.w600
                                          : FontWeight.w400,
                                      letterSpacing: 0.6,
                                    ),
                                  ),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}
