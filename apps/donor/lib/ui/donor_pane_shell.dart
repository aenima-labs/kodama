import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

import '../screen/memorome/memorome_browser_screen.dart';
import '../screen/model_settings_screen.dart';
import '../screen/onboarding/ask_form_screen.dart';
import '../screen/onboarding/onboarding_status_screen.dart';
import '../screen/onboarding/questionnaire_form_screen.dart';
import '../screen/transcript_screen.dart';
import '../service/donor_pane.dart';
import '../service/memorome_service.dart';
import '../service/model_settings_service.dart';
import '../service/onboarding_service.dart';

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

  /// Same rail the listener uses. These names stay so existing call sites
  /// and tests keep compiling.
  static const double railWidth = PageRail.railWidth;
  static const double fadeWidth = PageRail.fadeWidth;
  static const double chromeInset = PageRail.chromeInset;
  static const double collapsedHitWidth = PageRail.collapsedHitWidth;
  static const double tabHeight = PageRail.tabHeight;
  static const Key handleKey = PageRail.defaultHandleKey;
  static const Key railKey = PageRail.defaultRailKey;
  static const Duration collapseTimeout = PageRail.collapseTimeout;
  static const Duration holdCollapseAfter = PageRail.holdCollapseAfter;
  static const Duration railAnim = PageRail.railAnim;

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

class _DonorPaneShellState extends ConsumerState<DonorPaneShell> {
  OnboardingStatus? _status;

  /// Frontier node we already auto-opened a questionnaire for this unlock.
  /// Cleared when the presence locks again, so the next unlock opens it.
  String? _autoOpenedNodeId;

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
    if (_askCurrent || current == DonorPane.ask) DonorPane.ask,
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

  PageRailTab _tab(DonorPane pane) {
    final (icon, tooltip) = switch (pane) {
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
    return PageRailTab(
      id: pane.name,
      tooltip: tooltip,
      icon: (color) => pane == DonorPane.presence
          ? ColorFiltered(
              colorFilter: ColorFilter.mode(color, BlendMode.srcIn),
              child: const BonsaiMark(size: 22),
            )
          : Icon(icon, color: color),
    );
  }

  @override
  Widget build(BuildContext context) {
    final paneState = ref.watch(donorPaneProvider);
    final pane = paneState.pane;
    return PageRail(
      presence: widget.presence,
      presenceId: DonorPane.presence.name,
      selectedId: pane.name,
      mainTabs: [for (final tab in _mainTabs(pane)) _tab(tab)],
      utilityTabs: [for (final tab in _utilityTabs()) _tab(tab)],
      onSelected: (id) => ref
          .read(donorPaneProvider.notifier)
          .select(DonorPane.values.byName(id)),
      pageFor: (_) => _page(paneState),
      handleKey: DonorPaneShell.handleKey,
      railKey: DonorPaneShell.railKey,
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
          onOpenAsk: (nodeId) =>
              ref.read(donorPaneProvider.notifier).openAsk(nodeId: nodeId),
        );
      case DonorPane.questionnaire:
        if (service == null) return const SizedBox.shrink();
        return QuestionnaireFormScreen(
          key: ValueKey('pane-form-${paneState.formRef ?? ""}'),
          service: service,
          ref: paneState.formRef,
          showCloseButton: false,
          onComplete: () => ref
              .read(donorPaneProvider.notifier)
              .select(DonorPane.selfPortrait),
        );
      case DonorPane.ask:
        if (service == null) return const SizedBox.shrink();
        return AskFormScreen(
          key: ValueKey('pane-ask-${paneState.askNodeId ?? ""}'),
          service: service,
          nodeId: paneState.askNodeId,
          showCloseButton: false,
          onComplete: () => ref
              .read(donorPaneProvider.notifier)
              .select(DonorPane.selfPortrait),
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
        return PairBrowserScanScreen(
          showCloseButton: false,
          onCode: (code) => context.go('/l/handoff/$code'),
        );
      case DonorPane.presenceVisual:
        return const KodamaPageScaffold(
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
    final sess = ref.watch(sessionProvider);
    final backend = sess.selectedBackend;
    final baseUrl =
        sess.apiUrl ??
        (backend?.kind == BackendKind.fixed ? backend!.baseUrl : null);
    final token = resolvedBearerToken(backend, ref.watch(sessionTokenProvider));
    if (baseUrl == null || baseUrl.isEmpty) {
      return const KodamaPageScaffold(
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
        presenceSlug: sess.presenceSlug,
      ),
    );
  }
}
