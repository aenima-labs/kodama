import 'dart:async';
import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart' as gestures;
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'package:kodama_core/ui.dart';

import '../screen/debug/activity_log_screen.dart';
import '../screen/debug/listening_screen.dart';
import '../screen/donor_screen.dart' show donorProvider;
import '../screen/memorome/memorome_browser_screen.dart';
import '../screen/model_settings_screen.dart';
import '../screen/onboarding/ask_form_screen.dart';
import '../screen/onboarding/onboarding_status_screen.dart';
import '../screen/onboarding/questionnaire_form_screen.dart';
import '../screen/pair_browser_scan_screen.dart';
import '../screen/transcript_screen.dart';
import '../service/backend_profile_service.dart';
import '../service/donor_pane.dart';
import '../service/memorome_service.dart';
import '../service/model_settings_service.dart';
import '../service/onboarding_service.dart';
import '../service/session_token_store.dart';
import 'kodama_onboarding_scaffold.dart';

/// Persistent lock/session chrome: page content is full-bleed, and a
/// trailing rail of tabs overlays it only while expanded.
///
/// Collapsed, the near end of the current pane's gold dab sits on the
/// edge, lined up with that pane's icon — enough to grab. The dab and the
/// icons are one sheet: pulling the dab draws the rail out with it, and
/// the dab stays under that icon the whole way. Tap or a leftward drag
/// opens the rail (it auto-collapses after a timeout, or as soon as
/// another pane is chosen). Press-and-hold expands for the hold; sliding
/// along the rail selects the tab under the finger, and release collapses.
///
/// [presence] stays mounted (offstage + [TickerMode]) so the lock ensō and
/// the live presence visual do not reset when the donor leaves and returns.
/// Other panes are built only while selected so the questionnaire still
/// clears `questionnaire.focus` on leave.
class DonorPaneShell extends ConsumerStatefulWidget {
  const DonorPaneShell({
    super.key,
    required this.presence,
    this.onboardingService,
    this.memoromeService,
    this.liveProgress,
    this.sessionUnlocked = false,
  });

  /// Width of the solid part of the expanded overlay rail.
  static const double railWidth = 56;

  /// Soft left edge: the panel fades in across this width so it does not
  /// cut a hard line against the page.
  static const double fadeWidth = 32;

  /// Overlay chrome (the progress pill) insets past the fade and the rail.
  static double get chromeInset => railWidth + fadeWidth;

  /// Hit-target width of the collapsed indicator: the dab's leading end.
  static const double collapsedHitWidth = PaneIndicator.peek;

  static const double tabHeight = 48;

  /// Keys for tests: the collapsed handle and the expanded rail material.
  static const Key handleKey = ValueKey<String>('donor-pane-handle');
  static const Key railKey = ValueKey<String>('donor-pane-rail');

  static const Duration collapseTimeout = Duration(milliseconds: 2500);

  /// Holds longer than this collapse on release; shorter taps stay open
  /// until timeout / a pane is chosen.
  static const Duration holdCollapseAfter = Duration(milliseconds: 280);

  static const Duration railAnim = Duration(milliseconds: 220);

  final Widget presence;
  final OnboardingService? onboardingService;
  final MemoromeService? memoromeService;
  final OnboardingProgress? liveProgress;

  /// False on the lock screen. Becoming true is the unlock, which opens the
  /// questionnaire when that stage is already current.
  final bool sessionUnlocked;

  @override
  ConsumerState<DonorPaneShell> createState() => _DonorPaneShellState();
}

class _DonorPaneShellState extends ConsumerState<DonorPaneShell>
    with SingleTickerProviderStateMixin {
  final _overlayKey = GlobalKey();
  OnboardingStatus? _status;

  /// Frontier node we already auto-opened a questionnaire for this unlock.
  /// Cleared when the presence locks again, so the next unlock opens it.
  String? _autoOpenedNodeId;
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
      AnimationController(vsync: this, duration: DonorPaneShell.railAnim)
        ..addListener(() {
          if (mounted) setState(() {});
        });

  bool get _hasPortrait => widget.onboardingService != null;
  bool get _hasMemorome => widget.memoromeService != null;

  bool get _formCurrent {
    final live = widget.liveProgress;
    if (live != null && !live.complete) return live.opensQuestionnaire;
    final status = _status;
    if (status == null || status.complete) return false;
    if (status.form != null) return true;
    for (final t in status.tasks) {
      if (t.id == status.nodeId) return t.isForm;
    }
    return false;
  }

  bool get _askCurrent {
    final live = widget.liveProgress;
    if (live != null && !live.complete) return live.isAsk;
    final status = _status;
    if (status == null || status.complete) return false;
    for (final t in status.tasks) {
      if (t.id == status.nodeId) return t.isAsk;
    }
    return false;
  }

  List<DonorPane> _mainTabs(DonorPane current) => [
    DonorPane.presence,
    if (_hasPortrait) DonorPane.selfPortrait,
    if (_formCurrent || current == DonorPane.questionnaire)
      DonorPane.questionnaire,
    if (_askCurrent) DonorPane.ask,
    if (_hasMemorome) DonorPane.knowledgeBase,
    DonorPane.transcript,
  ];

  List<DonorPane> _utilityTabs() => [
    DonorPane.listening,
    DonorPane.modelSettings,
    if (!kIsWeb) DonorPane.pairBrowser,
    DonorPane.presenceVisual,
    DonorPane.activity,
  ];

  @override
  void initState() {
    super.initState();
    _refreshStatus();
  }

  @override
  void dispose() {
    _collapseTimer?.cancel();
    _holdTimer?.cancel();
    _open.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(covariant DonorPaneShell oldWidget) {
    super.didUpdateWidget(oldWidget);
    final serviceChanged =
        oldWidget.onboardingService?.presenceSlug !=
            widget.onboardingService?.presenceSlug ||
        oldWidget.onboardingService?.baseUrl !=
            widget.onboardingService?.baseUrl;
    if (serviceChanged) _refreshStatus();
    if (oldWidget.liveProgress?.nodeId != widget.liveProgress?.nodeId ||
        oldWidget.liveProgress?.nodeType != widget.liveProgress?.nodeType) {
      _syncAvailability();
    }
    if (oldWidget.sessionUnlocked && !widget.sessionUnlocked) {
      _autoOpenedNodeId = null;
    }
    if (!oldWidget.sessionUnlocked && widget.sessionUnlocked) {
      _scheduleOpenQuestionnaire();
    }
  }

  Future<void> _refreshStatus() async {
    final service = widget.onboardingService;
    if (service == null) {
      if (_status != null) setState(() => _status = null);
      return;
    }
    try {
      final status = await service.fetchStatus();
      if (!mounted) return;
      setState(() => _status = status);
      _syncAvailability();
      _scheduleOpenQuestionnaire();
    } catch (_) {
      // Tabs that need a frontier simply stay hidden.
    }
  }

  void _scheduleOpenQuestionnaire() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      _openQuestionnaireIfCurrent();
    });
  }

  /// Opens the questionnaire when unlock finds that stage already current.
  /// The lock screen fetches status first; the switch waits until the
  /// presence is actually unlocked, and does not repeat for that same node.
  void _openQuestionnaireIfCurrent() {
    if (!widget.sessionUnlocked) return;
    final status = _status;
    if (status == null || status.complete) return;
    final refId = _currentFormRef(status);
    if (refId == null) return;
    final nodeId = status.nodeId.isNotEmpty
        ? status.nodeId
        : (status.form?.nodeId ?? '');
    if (nodeId.isNotEmpty && nodeId == _autoOpenedNodeId) return;
    final pane = ref.read(donorPaneProvider).pane;
    _autoOpenedNodeId = nodeId;
    if (pane != DonorPane.presence) return;
    ref.read(donorPaneProvider.notifier).openForm(ref: refId);
  }

  String? _currentFormRef(OnboardingStatus status) {
    final form = status.form;
    if (form != null && form.ref.isNotEmpty) return form.ref;
    for (final task in status.tasks) {
      if (task.id == status.nodeId && task.isForm && task.ref.isNotEmpty) {
        return task.ref;
      }
    }
    return null;
  }

  void _syncAvailability() {
    ref
        .read(donorPaneProvider.notifier)
        .ensureAvailable(formCurrent: _formCurrent, askCurrent: _askCurrent);
  }

  void _onStatusLoaded(OnboardingStatus status) {
    setState(() => _status = status);
    _syncAvailability();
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
    _collapseTimer = Timer(DonorPaneShell.collapseTimeout, () {
      if (!mounted || _holding) return;
      _collapse();
    });
  }

  void _onHandleDown() {
    _holding = true;
    _holdPastThreshold = false;
    _holdTimer?.cancel();
    _holdTimer = Timer(DonorPaneShell.holdCollapseAfter, () {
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

  void _select(DonorPane pane) {
    ref.read(donorPaneProvider.notifier).select(pane);
    if (!_holding) _collapse();
  }

  /// Select the tab under [global] without collapsing — used while the
  /// pointer is still down from a handle press.
  void _selectAt(Offset global) {
    final pane = _paneAtY(global.dy);
    if (pane == null) return;
    if (ref.read(donorPaneProvider).pane == pane) return;
    ref.read(donorPaneProvider.notifier).select(pane);
  }

  /// Top of [pane]'s slot. Main tabs stack down from the status bar; utility
  /// tabs stack up from the home indicator — the same split as [_paneAtY].
  double _slotTop(DonorPane pane) {
    final padding = MediaQuery.viewPaddingOf(context);
    final height = MediaQuery.sizeOf(context).height;
    final tabH = DonorPaneShell.tabHeight;
    final mainIndex = _mainTabs(pane).indexOf(pane);
    if (mainIndex >= 0) return padding.top + mainIndex * tabH;
    final utility = _utilityTabs();
    final utilityIndex = utility.indexOf(pane);
    final index = utilityIndex < 0 ? 0 : utilityIndex;
    return height - padding.bottom - utility.length * tabH + index * tabH;
  }

  /// Main tabs occupy the top of the rail (below the status bar); utility
  /// tabs the bottom (above the home indicator). The spacer is a no-op.
  DonorPane? _paneAtY(double globalY) {
    final padding = MediaQuery.viewPaddingOf(context);
    final height = MediaQuery.sizeOf(context).height;
    if (height <= 0) return null;
    final current = ref.read(donorPaneProvider).pane;
    final main = _mainTabs(current);
    final utility = _utilityTabs();
    final tabH = DonorPaneShell.tabHeight;
    final mainTop = padding.top;
    if (main.isNotEmpty &&
        globalY >= mainTop &&
        globalY < mainTop + main.length * tabH) {
      return main[((globalY - mainTop) / tabH).floor().clamp(
        0,
        main.length - 1,
      )];
    }
    final utilityHeight = utility.length * tabH;
    final utilityTop = height - padding.bottom - utilityHeight;
    if (utility.isNotEmpty && globalY >= utilityTop && globalY <= height) {
      return utility[((globalY - utilityTop) / tabH).floor().clamp(
        0,
        utility.length - 1,
      )];
    }
    return null;
  }

  bool _isHandleHit(Offset global) {
    final box = _overlayKey.currentContext?.findRenderObject() as RenderBox?;
    if (box == null || !box.hasSize) return true;
    final local = box.globalToLocal(global);
    return local.dx >= box.size.width - DonorPaneShell.collapsedHitWidth;
  }

  void _onOverlayDown(PointerDownEvent event) {
    _downPos = event.position;
    _openAtDown = _open.value;
    _draggingPanel = false;
    _sliding = false;
    if (!_expanded || _isHandleHit(event.position)) {
      _onHandleDown();
    }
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
      final travel =
          DonorPaneShell.railWidth - DonorPaneShell.collapsedHitWidth;
      final t = (_openAtDown + (origin.dx - event.position.dx) / travel).clamp(
        0.0,
        1.0,
      );
      if (t > 0 && !_expanded) setState(() => _expanded = true);
      _open.value = t;
      if (_sliding) _selectAt(event.position);
      return;
    }
    if (_holding && _sliding) {
      if (_open.value < 1) {
        _open.value = 1;
        if (!_expanded) setState(() => _expanded = true);
      }
      _selectAt(event.position);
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

  @override
  Widget build(BuildContext context) {
    final paneState = ref.watch(donorPaneProvider);
    final pane = paneState.pane;
    final slotTop = _slotTop(pane);
    // The rail is the page's own margin, on the same sheet as every pane.
    final palette = PaperPalette.of(context);

    final t = _open.value;
    final railW = ui.lerpDouble(
      DonorPaneShell.collapsedHitWidth,
      DonorPaneShell.railWidth,
      t,
    )!;
    final chromeW = ui.lerpDouble(
      DonorPaneShell.collapsedHitWidth,
      DonorPaneShell.chromeInset,
      t,
    )!;
    // How far the sheet still sits past the screen edge. Zero when open,
    // so a full pull lands the rail flush. The dab is painted on this
    // sheet — the same translation as the icons — rather than grown in
    // place, so the grab and the current icon move as one piece.
    final sheetOverhang =
        (1 - t) * (DonorPaneShell.railWidth - DonorPaneShell.collapsedHitWidth);

    return Stack(
      children: [
        Positioned.fill(
          child: Stack(
            children: [
              TickerMode(
                enabled: pane == DonorPane.presence,
                child: Offstage(
                  offstage: pane != DonorPane.presence,
                  child: widget.presence,
                ),
              ),
              if (pane != DonorPane.presence)
                Positioned.fill(child: _page(paneState)),
            ],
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
                key: DonorPaneShell.railKey,
                colour: palette.ground,
                fade: DonorPaneShell.fadeWidth / DonorPaneShell.chromeInset,
              ),
            ),
          ),
        Positioned(
          top: _expanded ? 0 : slotTop,
          right: 0,
          bottom: _expanded ? 0 : null,
          height: _expanded ? null : DonorPaneShell.tabHeight,
          width: _expanded ? railW : DonorPaneShell.collapsedHitWidth,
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
                // One sheet: the dab and the icons share [sheetOverhang],
                // so pulling the visible end of the stroke brings the rail
                // with it. The clip keeps that end on screen when the rest
                // of the sheet is still past the edge.
                Positioned(
                  top: 0,
                  right: 0,
                  bottom: _expanded ? 0 : null,
                  height: _expanded ? null : DonorPaneShell.tabHeight,
                  width: DonorPaneShell.railWidth,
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
                          width: DonorPaneShell.railWidth,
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
                                    width: DonorPaneShell.railWidth,
                                    height: DonorPaneShell.tabHeight,
                                    child: child!,
                                  ),
                                ],
                              ),
                              child: PaneIndicator(
                                width: DonorPaneShell.railWidth,
                                height: DonorPaneShell.tabHeight,
                                colour: palette.ring,
                              ),
                            ),
                          ),
                        ),
                        if (_expanded)
                          Positioned.fill(
                            child: _ExpandedRail(
                              mainTabs: _mainTabs(pane),
                              utilityTabs: _utilityTabs(),
                              current: pane,
                              onSelect: _select,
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
                  width: DonorPaneShell.collapsedHitWidth,
                  height: DonorPaneShell.tabHeight,
                  child: _CollapsedHandle(visible: !_expanded),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _page(DonorPaneState paneState) {
    final service = widget.onboardingService;
    switch (paneState.pane) {
      case DonorPane.presence:
        return const SizedBox.shrink();
      case DonorPane.selfPortrait:
        if (service == null) return const SizedBox.shrink();
        return OnboardingStatusScreen(
          key: const ValueKey('pane-overview'),
          service: service,
          liveProgress: widget.liveProgress,
          showCloseButton: false,
          onStatusLoaded: _onStatusLoaded,
          onOpenForm: (task) {
            final current = _status?.nodeId == task.id && task.isForm;
            ref
                .read(donorPaneProvider.notifier)
                .openForm(ref: task.ref, past: !current);
          },
          onOpenAsk: () => ref.read(donorPaneProvider.notifier).openAsk(),
        );
      case DonorPane.questionnaire:
        if (service == null) return const SizedBox.shrink();
        return QuestionnaireFormScreen(
          key: ValueKey('pane-form-${paneState.formRef ?? ""}'),
          service: service,
          ref: paneState.formRef,
          showCloseButton: false,
          onComplete: () => _select(DonorPane.selfPortrait),
        );
      case DonorPane.ask:
        if (service == null) return const SizedBox.shrink();
        return AskFormScreen(
          key: const ValueKey('pane-ask'),
          service: service,
          showCloseButton: false,
          onComplete: () => _select(DonorPane.selfPortrait),
        );
      case DonorPane.knowledgeBase:
        final memorome = widget.memoromeService;
        if (memorome == null) return const SizedBox.shrink();
        return Navigator(
          onGenerateRoute: (settings) => MaterialPageRoute(
            settings: settings,
            builder: (_) => MemoromeBrowserScreen(memoromeService: memorome),
          ),
        );
      case DonorPane.transcript:
        return const TranscriptScreen();
      case DonorPane.listening:
        return const ListeningScreen();
      case DonorPane.modelSettings:
        return _ModelSettingsPane();
      case DonorPane.pairBrowser:
        return const PairBrowserScanScreen(showCloseButton: false);
      case DonorPane.presenceVisual:
        return const KodamaOnboardingScaffold(
          title: 'Presence visual',
          showCloseButton: false,
          body: PresenceGalleryScreen(embedded: true),
        );
      case DonorPane.activity:
        return const ActivityLogScreen(showCloseButton: false);
    }
  }
}

class _ModelSettingsPane extends ConsumerWidget {
  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final sess = ref.watch(donorProvider);
    final backend = sess.selectedBackend;
    final baseUrl =
        sess.apiUrl ??
        (backend?.kind == BackendKind.fixed ? backend!.baseUrl : null);
    final token = resolvedBearerToken(backend, ref.watch(sessionTokenProvider));
    if (baseUrl == null || baseUrl.isEmpty) {
      return const KodamaOnboardingScaffold(
        title: 'Model settings',
        showCloseButton: false,
        body: AEmptyState(
          icon: Icons.tune,
          message: 'Connect to a backend first.',
        ),
      );
    }
    return ModelSettingsScreen(
      showCloseButton: false,
      allowLocalModels: backend?.offersLocalModels ?? false,
      optionsService: ModelOptionsService(baseUrl: baseUrl, bearerToken: token),
      settingsService: ProfileSettingsService(
        baseUrl: baseUrl,
        bearerToken: token,
        presenceSlug: sess.activePresenceSlug,
      ),
    );
  }
}

/// Hit target for the collapsed rail. The mark itself is the
/// [PaneIndicator] under it.
class _CollapsedHandle extends StatelessWidget {
  const _CollapsedHandle({required this.visible});

  /// True while the rail is collapsed.
  final bool visible;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: 'Pages',
      triggerMode: TooltipTriggerMode.manual,
      child: SizedBox(
        key: DonorPaneShell.handleKey,
        width: DonorPaneShell.collapsedHitWidth,
        height: DonorPaneShell.tabHeight,
      ),
    );
  }
}

class _ExpandedRail extends StatelessWidget {
  const _ExpandedRail({
    required this.mainTabs,
    required this.utilityTabs,
    required this.current,
    required this.onSelect,
    required this.palette,
  });

  final List<DonorPane> mainTabs;
  final List<DonorPane> utilityTabs;
  final DonorPane current;
  final ValueChanged<DonorPane> onSelect;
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
            for (final tab in mainTabs)
              _RailTab(
                pane: tab,
                selected: current == tab,
                onTap: () => onSelect(tab),
                palette: palette,
              ),
            const Spacer(),
            for (final tab in utilityTabs)
              _RailTab(
                pane: tab,
                selected: current == tab,
                onTap: () => onSelect(tab),
                palette: palette,
              ),
          ],
        ),
      ),
    );
  }
}

class _RailTab extends StatelessWidget {
  const _RailTab({
    required this.pane,
    required this.selected,
    required this.onTap,
    required this.palette,
  });

  final DonorPane pane;
  final bool selected;
  final VoidCallback onTap;
  final PaperPalette palette;

  (IconData, String) get _spec => switch (pane) {
    DonorPane.presence => (Icons.park_outlined, 'Presence'),
    DonorPane.selfPortrait => (Icons.portrait, 'Self-portrait'),
    DonorPane.questionnaire => (Icons.auto_stories_outlined, 'Questionnaire'),
    DonorPane.ask => (Icons.edit_outlined, 'Details'),
    DonorPane.knowledgeBase => (Icons.folder_open, 'Knowledge Base'),
    DonorPane.transcript => (Icons.forum_outlined, 'Transcript'),
    DonorPane.listening => (Icons.mic_none_outlined, 'Speaking'),
    DonorPane.modelSettings => (Icons.tune, 'Model settings'),
    DonorPane.pairBrowser => (Icons.qr_code_scanner, 'Pair a browser'),
    DonorPane.presenceVisual => (Icons.auto_awesome, 'Presence visual'),
    DonorPane.activity => (Icons.terminal, 'Activity'),
  };

  @override
  Widget build(BuildContext context) {
    final spec = _spec;
    final color = selected ? palette.iconOnStroke : palette.iconRest;
    return SizedBox(
      height: DonorPaneShell.tabHeight,
      child: Center(
        child: IconButton(
          // The gold dab is the feedback; a grey splash reads as plastic
          // on paper.
          style: const ButtonStyle(
            overlayColor: WidgetStatePropertyAll(Colors.transparent),
          ),
          icon: pane == DonorPane.presence
              ? ColorFiltered(
                  colorFilter: ColorFilter.mode(color, BlendMode.srcIn),
                  child: const BonsaiMark(size: 22),
                )
              : Icon(spec.$1, color: color),
          tooltip: spec.$2,
          onPressed: onTap,
        ),
      ),
    );
  }
}
