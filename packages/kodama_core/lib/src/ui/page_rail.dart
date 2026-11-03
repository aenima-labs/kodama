import 'dart:async';
import 'dart:ui' as ui;

import 'package:flutter/gestures.dart' as gestures;
import 'package:flutter/material.dart';

import 'pane_indicator.dart';
import 'paper_theme.dart';

/// One tab on the page rail. [icon] receives the ink for the current
/// selection so a mark and a Material icon tint the same way.
class PageRailTab {
  const PageRailTab({
    required this.id,
    required this.tooltip,
    required this.icon,
  });

  final String id;
  final String tooltip;
  final Widget Function(Color color) icon;
}

/// The family apps' control panel: a gold dab on the right edge that pulls
/// out into a rail of pages.
///
/// Collapsed, the near end of the current page's dab sits on the edge,
/// lined up with that page's icon. The dab and the icons are one sheet, so
/// pulling the dab draws the rail out with it and the dab stays under the
/// current icon. This is the rail the donor app grew on the phone; the
/// listener uses the same widget.
///
/// With [splitWhenWide], a screen at least [splitMinWidth] wide keeps the
/// presence in view: a page slides in over the right half, and the
/// presence narrows to the left half. Narrower screens show pages full
/// screen, as on a phone.
class PageRail extends StatefulWidget {
  const PageRail({
    super.key,
    required this.presence,
    required this.presenceId,
    required this.selectedId,
    required this.mainTabs,
    required this.utilityTabs,
    required this.onSelected,
    required this.pageFor,
    this.handleKey = defaultHandleKey,
    this.railKey = defaultRailKey,
    this.splitWhenWide = false,
  });

  /// Kept mounted while another page is showing, so a live presence does
  /// not reset when the reader leaves and comes back.
  final Widget presence;

  /// [selectedId] of [presence]. Other ids are built with [pageFor].
  final String presenceId;
  final String selectedId;
  final List<PageRailTab> mainTabs;
  final List<PageRailTab> utilityTabs;
  final ValueChanged<String> onSelected;
  final Widget Function(String id) pageFor;

  final Key handleKey;
  final Key railKey;
  final bool splitWhenWide;

  static const double railWidth = 56;
  static const double fadeWidth = 32;
  static const double collapsedHitWidth = PaneIndicator.peek;
  static const double tabHeight = 48;
  static const double chromeInset = railWidth + fadeWidth;

  static const Key defaultHandleKey = ValueKey<String>('page-rail-handle');
  static const Key defaultRailKey = ValueKey<String>('page-rail-fade');
  static const Key indicatorKey = ValueKey<String>('page-rail-indicator');

  static const Duration collapseTimeout = Duration(milliseconds: 2500);
  static const Duration holdCollapseAfter = Duration(milliseconds: 280);
  static const Duration railAnim = Duration(milliseconds: 220);

  /// Narrowest screen that shows a page beside the presence.
  static const double splitMinWidth = 840;
  static const Duration splitAnim = Duration(milliseconds: 380);
  static const Key splitPageKey = ValueKey<String>('page-rail-split-page');

  @override
  State<PageRail> createState() => _PageRailState();
}

class _PageRailState extends State<PageRail> with TickerProviderStateMixin {
  final _overlayKey = GlobalKey();
  bool _expanded = false;
  bool _holding = false;
  bool _holdPastThreshold = false;
  bool _draggingPanel = false;
  bool _sliding = false;
  Offset? _downPos;
  double _openAtDown = 0;
  Timer? _collapseTimer;
  Timer? _holdTimer;
  late final AnimationController _open =
      AnimationController(vsync: this, duration: PageRail.railAnim)
        ..addListener(() {
          if (mounted) setState(() {});
        });

  /// 0 = presence alone, 1 = page beside it. Only moves when split.
  late final AnimationController _split =
      AnimationController(vsync: this, duration: PageRail.splitAnim)
        ..addListener(() {
          if (mounted) setState(() {});
        });

  /// The page in the right half, kept while it slides back out.
  String? _splitPage;
  bool _isSplit = false;

  @override
  void dispose() {
    _collapseTimer?.cancel();
    _holdTimer?.cancel();
    _open.dispose();
    _split.dispose();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _syncSplit();
  }

  @override
  void didUpdateWidget(covariant PageRail oldWidget) {
    super.didUpdateWidget(oldWidget);
    _syncSplit();
  }

  void _syncSplit() {
    final split =
        widget.splitWhenWide &&
        MediaQuery.sizeOf(context).width >= PageRail.splitMinWidth;
    final onPresence = widget.selectedId == widget.presenceId;
    if (split != _isSplit) {
      _isSplit = split;
      // Crossing the threshold jumps rather than animating a resize.
      _split.value = split && !onPresence ? 1 : 0;
    }
    if (!split) return;
    if (onPresence) {
      _split.reverse();
    } else {
      _splitPage = widget.selectedId;
      _split.forward();
    }
  }

  void _expand() {
    _collapseTimer?.cancel();
    if (!_expanded) setState(() => _expanded = true);
    _open.forward();
  }

  void _collapse() {
    _collapseTimer?.cancel();
    _open.reverse().whenComplete(() {
      if (!mounted || _open.status != AnimationStatus.dismissed) return;
      if (_expanded) setState(() => _expanded = false);
    });
  }

  void _scheduleCollapse() {
    _collapseTimer?.cancel();
    _collapseTimer = Timer(PageRail.collapseTimeout, () {
      if (!mounted || _holding) return;
      _collapse();
    });
  }

  void _onHandleDown() {
    _holding = true;
    _holdPastThreshold = false;
    _holdTimer?.cancel();
    _holdTimer = Timer(PageRail.holdCollapseAfter, () {
      _holdPastThreshold = true;
    });
  }

  void _onHandleUp() {
    _holdTimer?.cancel();
    _holding = false;
    if (_holdPastThreshold) {
      _collapse();
    } else {
      _scheduleCollapse();
    }
    _holdPastThreshold = false;
  }

  void _choose(String id, {required bool collapse}) {
    if (widget.selectedId != id) widget.onSelected(id);
    if (collapse && !_holding) _collapse();
  }

  double _slotTop(String id) {
    final padding = MediaQuery.viewPaddingOf(context);
    final height = MediaQuery.sizeOf(context).height;
    const tabH = PageRail.tabHeight;
    final mainIndex = widget.mainTabs.indexWhere((tab) => tab.id == id);
    if (mainIndex >= 0) return padding.top + mainIndex * tabH;
    final utilityIndex = widget.utilityTabs.indexWhere((tab) => tab.id == id);
    final index = utilityIndex < 0 ? 0 : utilityIndex;
    return height -
        padding.bottom -
        widget.utilityTabs.length * tabH +
        index * tabH;
  }

  String? _idAtY(double globalY) {
    final padding = MediaQuery.viewPaddingOf(context);
    final height = MediaQuery.sizeOf(context).height;
    if (height <= 0) return null;
    const tabH = PageRail.tabHeight;
    final main = widget.mainTabs;
    final utility = widget.utilityTabs;
    final mainTop = padding.top;
    if (main.isNotEmpty &&
        globalY >= mainTop &&
        globalY < mainTop + main.length * tabH) {
      return main[((globalY - mainTop) / tabH).floor().clamp(
            0,
            main.length - 1,
          )]
          .id;
    }
    final utilityHeight = utility.length * tabH;
    final utilityTop = height - padding.bottom - utilityHeight;
    if (utility.isNotEmpty && globalY >= utilityTop && globalY <= height) {
      return utility[((globalY - utilityTop) / tabH).floor().clamp(
            0,
            utility.length - 1,
          )]
          .id;
    }
    return null;
  }

  bool _isHandleHit(Offset global) {
    final box = _overlayKey.currentContext?.findRenderObject() as RenderBox?;
    if (box == null || !box.hasSize) return true;
    final local = box.globalToLocal(global);
    return local.dx >= box.size.width - PageRail.collapsedHitWidth;
  }

  void _onOverlayDown(PointerDownEvent event) {
    _downPos = event.position;
    _openAtDown = _open.value;
    _draggingPanel = false;
    _sliding = false;
    if (!_expanded || _isHandleHit(event.position)) _onHandleDown();
  }

  void _onOverlayMove(PointerMoveEvent event) {
    final origin = _downPos;
    if (origin == null) return;
    final delta = event.position - origin;
    if (delta.dy.abs() > gestures.kTouchSlop) _sliding = true;
    if (!_draggingPanel &&
        delta.dx.abs() > gestures.kTouchSlop &&
        delta.dx.abs() > delta.dy.abs()) {
      _draggingPanel = true;
      _holdTimer?.cancel();
      _holding = false;
    }
    if (_draggingPanel) {
      const travel = PageRail.railWidth - PageRail.collapsedHitWidth;
      final t = (_openAtDown + (origin.dx - event.position.dx) / travel).clamp(
        0.0,
        1.0,
      );
      if (t > 0 && !_expanded) setState(() => _expanded = true);
      _open.value = t;
      if (_sliding) {
        final id = _idAtY(event.position.dy);
        if (id != null) _choose(id, collapse: false);
      }
      return;
    }
    if (_holding && _sliding) {
      if (_open.value < 1) {
        _open.value = 1;
        if (!_expanded) setState(() => _expanded = true);
      }
      final id = _idAtY(event.position.dy);
      if (id != null) _choose(id, collapse: false);
    }
  }

  void _onOverlayUp(PointerEvent event) {
    final origin = _downPos;
    _downPos = null;
    if (_draggingPanel) {
      _draggingPanel = false;
      _holding = false;
      _holdTimer?.cancel();
      if (_open.value > 0.4) {
        _expand();
        _scheduleCollapse();
      } else {
        _collapse();
      }
      return;
    }
    final moved =
        origin != null &&
        (event.position - origin).distance > gestures.kTouchSlop;
    if (!moved && _holding && _open.value < 0.5) {
      _holding = false;
      _holdTimer?.cancel();
      _expand();
      _scheduleCollapse();
      return;
    }
    if (_holding) _onHandleUp();
  }

  /// The presence and the selected page. Full screen, the page covers the
  /// presence; split, they sit side by side. The presence keeps the same
  /// place in the tree either way, so a live session survives the switch.
  Widget _pages(double width, bool onPresence) {
    final palette = PaperPalette.of(context);
    final t = Curves.easeOutCubic.transform(_split.value);
    final half = width / 2;
    final String? page;
    final bool presenceVisible;
    if (_isSplit) {
      page = onPresence ? (t > 0 ? _splitPage : null) : widget.selectedId;
      presenceVisible = true;
    } else {
      page = onPresence ? null : widget.selectedId;
      presenceVisible = onPresence;
    }
    final presenceWidth = _isSplit ? width - half * t : width;
    return Stack(
      children: [
        Positioned(
          left: 0,
          top: 0,
          bottom: 0,
          width: presenceWidth,
          child: TickerMode(
            enabled: presenceVisible,
            child: Offstage(offstage: !presenceVisible, child: widget.presence),
          ),
        ),
        if (page != null)
          Positioned(
            key: _isSplit ? PageRail.splitPageKey : null,
            top: 0,
            bottom: 0,
            left: _isSplit ? presenceWidth : 0,
            width: _isSplit ? half : width,
            child: _isSplit
                ? DecoratedBox(
                    decoration: BoxDecoration(
                      border: Border(
                        left: BorderSide(
                          color: palette.text.withValues(alpha: 0.12),
                        ),
                      ),
                    ),
                    child: KeyedSubtree(
                      key: ValueKey(page),
                      child: widget.pageFor(page),
                    ),
                  )
                : widget.pageFor(page),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final palette = PaperPalette.of(context);
    final selected = widget.selectedId;
    final onPresence = selected == widget.presenceId;
    final slotTop = _slotTop(selected);
    final t = _open.value;
    final railW = ui.lerpDouble(
      PageRail.collapsedHitWidth,
      PageRail.railWidth,
      t,
    )!;
    final chromeW = ui.lerpDouble(
      PageRail.collapsedHitWidth,
      PageRail.chromeInset,
      t,
    )!;
    final sheetOverhang =
        (1 - t) * (PageRail.railWidth - PageRail.collapsedHitWidth);

    return Stack(
      children: [
        Positioned.fill(
          child: LayoutBuilder(
            builder: (context, box) => _pages(box.maxWidth, onPresence),
          ),
        ),
        if (_expanded)
          Positioned(
            top: 0,
            right: 0,
            bottom: 0,
            width: chromeW,
            child: IgnorePointer(
              child: PaperRailFade(
                key: widget.railKey,
                colour: palette.ground,
                fade: PageRail.fadeWidth / PageRail.chromeInset,
              ),
            ),
          ),
        Positioned(
          top: _expanded ? 0 : slotTop,
          right: 0,
          bottom: _expanded ? 0 : null,
          height: _expanded ? null : PageRail.tabHeight,
          width: _expanded ? railW : PageRail.collapsedHitWidth,
          child: Listener(
            key: _overlayKey,
            behavior: HitTestBehavior.opaque,
            onPointerDown: _onOverlayDown,
            onPointerMove: _onOverlayMove,
            onPointerUp: _onOverlayUp,
            onPointerCancel: _onOverlayUp,
            child: Stack(
              clipBehavior: Clip.hardEdge,
              alignment: Alignment.topRight,
              children: [
                Positioned(
                  top: 0,
                  right: 0,
                  bottom: _expanded ? 0 : null,
                  height: _expanded ? null : PageRail.tabHeight,
                  width: PageRail.railWidth,
                  child: Transform.translate(
                    offset: Offset(sheetOverhang, 0),
                    child: Stack(
                      fit: StackFit.expand,
                      clipBehavior: Clip.none,
                      children: [
                        Positioned(
                          top: 0,
                          right: 0,
                          bottom: 0,
                          width: PageRail.railWidth,
                          child: IgnorePointer(
                            child: TweenAnimationBuilder<double>(
                              tween: Tween(end: slotTop),
                              duration:
                                  _draggingPanel ||
                                      (_downPos != null && _holding)
                                  ? Duration.zero
                                  : const Duration(milliseconds: 180),
                              curve: Curves.easeOutCubic,
                              builder: (context, top, child) => Stack(
                                clipBehavior: Clip.none,
                                children: [
                                  Positioned(
                                    top: _expanded ? top : 0,
                                    right: 0,
                                    width: PageRail.railWidth,
                                    height: PageRail.tabHeight,
                                    child: child!,
                                  ),
                                ],
                              ),
                              child: PaneIndicator(
                                key: PageRail.indicatorKey,
                                width: PageRail.railWidth,
                                height: PageRail.tabHeight,
                                colour: palette.ring,
                              ),
                            ),
                          ),
                        ),
                        if (_expanded)
                          Positioned.fill(
                            child: _RailTabs(
                              mainTabs: widget.mainTabs,
                              utilityTabs: widget.utilityTabs,
                              selectedId: selected,
                              onSelect: (id) => _choose(id, collapse: true),
                              palette: palette,
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
                Positioned(
                  top: _expanded ? slotTop : 0,
                  right: 0,
                  width: PageRail.collapsedHitWidth,
                  height: PageRail.tabHeight,
                  child: Tooltip(
                    message: 'Pages',
                    triggerMode: TooltipTriggerMode.manual,
                    child: SizedBox(
                      key: widget.handleKey,
                      width: PageRail.collapsedHitWidth,
                      height: PageRail.tabHeight,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

class _RailTabs extends StatelessWidget {
  const _RailTabs({
    required this.mainTabs,
    required this.utilityTabs,
    required this.selectedId,
    required this.onSelect,
    required this.palette,
  });

  final List<PageRailTab> mainTabs;
  final List<PageRailTab> utilityTabs;
  final String selectedId;
  final ValueChanged<String> onSelect;
  final PaperPalette palette;

  @override
  Widget build(BuildContext context) {
    final padding = MediaQuery.viewPaddingOf(context);
    return Material(
      type: MaterialType.transparency,
      child: Padding(
        padding: EdgeInsets.only(top: padding.top, bottom: padding.bottom),
        child: Column(
          children: [
            for (final tab in mainTabs) _tab(tab),
            const Spacer(),
            for (final tab in utilityTabs) _tab(tab),
          ],
        ),
      ),
    );
  }

  Widget _tab(PageRailTab tab) {
    final selected = tab.id == selectedId;
    final color = selected ? palette.iconOnStroke : palette.iconRest;
    return SizedBox(
      height: PageRail.tabHeight,
      child: Center(
        child: IconButton(
          style: const ButtonStyle(
            overlayColor: WidgetStatePropertyAll(Colors.transparent),
          ),
          tooltip: tab.tooltip,
          onPressed: () => onSelect(tab.id),
          icon: tab.icon(color),
        ),
      ),
    );
  }
}
