import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'package:kodama_core/ui.dart';

import '../screen/debug/activity_log_screen.dart';
import '../screen/debug/listening_screen.dart';
import '../screen/donor_screen.dart' show donorProvider;
import '../screen/memorome/memorome_hub_screen.dart';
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
/// Collapsed, a faded indicator bar for the current pane sits on the right
/// edge. Tap expands the rail (it auto-collapses after a timeout, or as
/// soon as another pane is chosen). Press-and-hold expands for the hold
/// and collapses on release.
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
  });

  /// Width of the expanded overlay rail.
  static const double railWidth = 56;

  /// Hit-target width of the collapsed indicator. Overlay chrome (the
  /// progress pill) insets by this amount so it does not sit on the bar.
  static const double collapsedHitWidth = 20;

  static const double collapsedBarWidth = 3;

  static const double tabHeight = 48;

  /// First tab sits close to the top of the screen — higher than page
  /// titles, which keep a Dynamic Island gap.
  static const double railTopGap = 25;

  static const Duration collapseTimeout = Duration(milliseconds: 2500);

  /// Holds longer than this collapse on release; shorter taps stay open
  /// until timeout / a pane is chosen.
  static const Duration holdCollapseAfter = Duration(milliseconds: 280);

  static const Duration railAnim = Duration(milliseconds: 220);

  final Widget presence;
  final OnboardingService? onboardingService;
  final MemoromeService? memoromeService;
  final OnboardingProgress? liveProgress;

  @override
  ConsumerState<DonorPaneShell> createState() => _DonorPaneShellState();
}

class _DonorPaneShellState extends ConsumerState<DonorPaneShell> {
  OnboardingStatus? _status;
  bool _expanded = false;
  bool _holding = false;
  bool _holdPastThreshold = false;
  Timer? _collapseTimer;
  Timer? _holdTimer;

  bool get _hasPortrait => widget.onboardingService != null;
  bool get _hasMemorome => widget.memoromeService != null;

  bool get _formCurrent {
    final live = widget.liveProgress;
    if (live != null && !live.complete) return live.isForm;
    final status = _status;
    if (status == null || status.complete) return false;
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

  List<DonorPane> _visibleTabs(DonorPane current) =>
      [..._mainTabs(current), ..._utilityTabs()];

  @override
  void initState() {
    super.initState();
    _refreshStatus();
  }

  @override
  void dispose() {
    _collapseTimer?.cancel();
    _holdTimer?.cancel();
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
    } catch (_) {
      // Tabs that need a frontier simply stay hidden.
    }
  }

  void _syncAvailability() {
    ref.read(donorPaneProvider.notifier).ensureAvailable(
          formCurrent: _formCurrent,
          askCurrent: _askCurrent,
        );
  }

  void _onStatusLoaded(OnboardingStatus status) {
    setState(() => _status = status);
    _syncAvailability();
  }

  void _expand() {
    _collapseTimer?.cancel();
    if (!_expanded) setState(() => _expanded = true);
  }

  void _collapse() {
    _collapseTimer?.cancel();
    if (_expanded) setState(() => _expanded = false);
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
    _expand();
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

  void _swipe(int direction) {
    final current = ref.read(donorPaneProvider).pane;
    final tabs = _visibleTabs(current);
    final i = tabs.indexOf(current);
    if (i < 0) return;
    final next = i + direction;
    if (next < 0 || next >= tabs.length) return;
    _select(tabs[next]);
  }

  @override
  Widget build(BuildContext context) {
    final paneState = ref.watch(donorPaneProvider);
    final pane = paneState.pane;
    final tabs = _visibleTabs(pane);
    final tabIndex = tabs.indexOf(pane).clamp(0, tabs.length - 1);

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
        Positioned(
          top: DonorPaneShell.railTopGap,
          right: 0,
          bottom: _expanded ? 0 : null,
          width: _expanded
              ? DonorPaneShell.railWidth + DonorPaneShell.collapsedHitWidth
              : DonorPaneShell.collapsedHitWidth,
          child: Stack(
            alignment: Alignment.topRight,
            children: [
              if (_expanded)
                Positioned(
                  top: 0,
                  right: DonorPaneShell.collapsedHitWidth,
                  bottom: 0,
                  width: DonorPaneShell.railWidth,
                  child: _ExpandedRail(
                    mainTabs: _mainTabs(pane),
                    utilityTabs: _utilityTabs(),
                    current: pane,
                    onSelect: _select,
                    onSwipeToPrevious: () => _swipe(-1),
                    onSwipeToNext: () => _swipe(1),
                  ),
                ),
              _CollapsedHandle(
                tabIndex: tabIndex,
                faded: !_expanded,
                onPointerDown: _onHandleDown,
                onPointerUp: _onHandleUp,
                onPointerCancel: _onHandleUp,
                onSwipeToPrevious: () => _swipe(-1),
                onSwipeToNext: () => _swipe(1),
              ),
            ],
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
            ref.read(donorPaneProvider.notifier).openForm(
                  ref: task.ref,
                  past: !current,
                );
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
        return Theme(
          data: KodamaTheme.dark,
          child: Navigator(
            onGenerateRoute: (settings) => MaterialPageRoute(
              settings: settings,
              builder: (_) => MemoromeHubScreen(memoromeService: memorome),
            ),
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
    final baseUrl = sess.apiUrl ??
        (backend?.kind == BackendKind.fixed ? backend!.baseUrl : null);
    final token =
        resolvedBearerToken(backend, ref.watch(sessionTokenProvider));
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
      optionsService: ModelOptionsService(baseUrl: baseUrl, bearerToken: token),
      settingsService: ProfileSettingsService(
        baseUrl: baseUrl,
        bearerToken: token,
        presenceSlug: sess.activePresenceSlug,
      ),
    );
  }
}

class _CollapsedHandle extends StatelessWidget {
  const _CollapsedHandle({
    required this.tabIndex,
    required this.faded,
    required this.onPointerDown,
    required this.onPointerUp,
    required this.onPointerCancel,
    required this.onSwipeToPrevious,
    required this.onSwipeToNext,
  });

  final int tabIndex;
  final bool faded;
  final VoidCallback onPointerDown;
  final VoidCallback onPointerUp;
  final VoidCallback onPointerCancel;
  final VoidCallback onSwipeToPrevious;
  final VoidCallback onSwipeToNext;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: DonorPaneShell.collapsedHitWidth,
      height: (tabIndex + 1) * DonorPaneShell.tabHeight,
      child: Stack(
        children: [
          Positioned(
            top: tabIndex * DonorPaneShell.tabHeight,
            right: 0,
            width: DonorPaneShell.collapsedHitWidth,
            height: DonorPaneShell.tabHeight,
            child: Tooltip(
              message: 'Pages',
              child: Listener(
                behavior: HitTestBehavior.opaque,
                onPointerDown: (_) => onPointerDown(),
                onPointerUp: (_) => onPointerUp(),
                onPointerCancel: (_) => onPointerCancel(),
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onHorizontalDragEnd: (details) {
                    final v = details.primaryVelocity ?? 0;
                    if (v < -200) onSwipeToNext();
                    if (v > 200) onSwipeToPrevious();
                  },
                  child: Center(
                    child: AnimatedContainer(
                      duration: DonorPaneShell.railAnim,
                      width: DonorPaneShell.collapsedBarWidth,
                      height: 22,
                      decoration: BoxDecoration(
                        color: KodamaColors.mark.withValues(
                          alpha: faded ? 0.28 : 0,
                        ),
                        borderRadius: BorderRadius.circular(2),
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ],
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
    required this.onSwipeToPrevious,
    required this.onSwipeToNext,
  });

  final List<DonorPane> mainTabs;
  final List<DonorPane> utilityTabs;
  final DonorPane current;
  final ValueChanged<DonorPane> onSelect;
  final VoidCallback onSwipeToPrevious;
  final VoidCallback onSwipeToNext;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      behavior: HitTestBehavior.translucent,
      onHorizontalDragEnd: (details) {
        final v = details.primaryVelocity ?? 0;
        if (v < -200) onSwipeToNext();
        if (v > 200) onSwipeToPrevious();
      },
      child: Material(
        color: KodamaColors.background.withValues(alpha: 0.92),
        child: SizedBox(
          width: DonorPaneShell.railWidth,
          child: Column(
            children: [
              for (final tab in mainTabs)
                _RailTab(
                  pane: tab,
                  selected: current == tab,
                  onTap: () => onSelect(tab),
                ),
              const Spacer(),
              for (final tab in utilityTabs)
                _RailTab(
                  pane: tab,
                  selected: current == tab,
                  onTap: () => onSelect(tab),
                ),
            ],
          ),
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
  });

  final DonorPane pane;
  final bool selected;
  final VoidCallback onTap;

  (IconData, String) get _spec => switch (pane) {
        DonorPane.presence => (Icons.blur_on, 'Presence'),
        DonorPane.selfPortrait => (Icons.portrait, 'Self-portrait'),
        DonorPane.questionnaire => (Icons.auto_stories_outlined, 'Questionnaire'),
        DonorPane.ask => (Icons.edit_outlined, 'Details'),
        DonorPane.knowledgeBase => (Icons.folder_open, 'Knowledge Base'),
        DonorPane.transcript => (Icons.forum_outlined, 'Transcript'),
        DonorPane.listening => (Icons.hearing, 'Listening'),
        DonorPane.modelSettings => (Icons.tune, 'Model settings'),
        DonorPane.pairBrowser => (Icons.qr_code_scanner, 'Pair a browser'),
        DonorPane.presenceVisual => (Icons.auto_awesome, 'Presence visual'),
        DonorPane.activity => (Icons.terminal, 'Activity'),
      };

  @override
  Widget build(BuildContext context) {
    final spec = _spec;
    final color = selected
        ? KodamaColors.mark
        : KodamaColors.mark.withValues(alpha: 0.45);
    return SizedBox(
      height: DonorPaneShell.tabHeight,
      child: Stack(
        children: [
          AnimatedPositioned(
            duration: const Duration(milliseconds: 180),
            left: 0,
            top: selected ? 13 : 24,
            bottom: selected ? 13 : 24,
            child: Container(
              width: DonorPaneShell.collapsedBarWidth,
              decoration: BoxDecoration(
                color: selected ? KodamaColors.mark : Colors.transparent,
                borderRadius: BorderRadius.circular(2),
              ),
            ),
          ),
          Center(
            child: IconButton(
              icon: Icon(spec.$1, color: color),
              tooltip: spec.$2,
              onPressed: onTap,
            ),
          ),
        ],
      ),
    );
  }
}
