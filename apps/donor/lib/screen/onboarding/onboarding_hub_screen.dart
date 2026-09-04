import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../service/onboarding_service.dart';
import '../donor_screen.dart' show donorProvider;
import 'ask_form_screen.dart';
import 'onboarding_status_screen.dart';
import 'questionnaire_form_screen.dart';

/// Which self-portrait pane is currently showing inside [OnboardingHubScreen].
enum OnboardingHubTab { overview, questionnaire, ask }

/// Single screen for the donor's whole self-portrait flow.
///
/// Replaces the old push/pop navigation between the task list and
/// individual forms with a tab-like switch: a column of icon buttons in the
/// top-right corner — the same spot `DonorScreen` uses for its
/// self-portrait/debug icons — swaps between the Overview task list, the
/// active questionnaire form, and the active ask form *in place*. There is
/// no "back" button between onboarding pages anymore; the only remaining
/// pop (the × in [KodamaOnboardingScaffold]) leaves the whole flow.
///
/// Defaults to whichever step the backend currently has active
/// (`OnboardingStatus.nodeId`) rather than always opening on the task
/// list, so a donor who is mid-questionnaire (or has an ask waiting) lands
/// straight back on it — see [_handleStatus].
class OnboardingHubScreen extends ConsumerStatefulWidget {
  final OnboardingService service;

  /// Seeds the initial tab before the first status fetch resolves — e.g.
  /// from the live `onboarding.progress` data-channel snapshot that
  /// triggered this screen to open (auto-navigate or the progress pill),
  /// so there's no flash of the Overview tab before jumping to the right
  /// one.
  final OnboardingProgress? initialProgress;

  const OnboardingHubScreen({
    super.key,
    required this.service,
    this.initialProgress,
  });

  @override
  ConsumerState<OnboardingHubScreen> createState() => _OnboardingHubScreenState();
}

class _OnboardingHubScreenState extends ConsumerState<OnboardingHubScreen> {
  late OnboardingHubTab _tab;

  /// The instrument `ref` the Questionnaire tab is showing (null once the
  /// backend's `sequence`-driven form screen falls back to whatever it
  /// considers "next").
  String? _formRef;

  /// Whether the Ask tab currently has something to show — separate from
  /// `_tab` so the corner button can stay visible while the donor briefly
  /// looks at Overview mid-ask.
  bool _askVisible = false;

  /// The last status/live-progress node id we auto-switched tabs for, so a
  /// donor who deliberately switches back to Overview isn't yanked back to
  /// the same still-active step.
  String? _autoNodeId;

  OnboardingStatus? _lastStatus;

  @override
  void initState() {
    super.initState();
    final progress = widget.initialProgress;
    if (progress != null && !progress.complete) {
      _autoNodeId = progress.nodeId.isNotEmpty ? progress.nodeId : null;
      if (progress.isAsk) {
        _tab = OnboardingHubTab.ask;
        _askVisible = true;
      } else {
        _tab = OnboardingHubTab.questionnaire;
        _formRef = progress.ref.isNotEmpty ? progress.ref : null;
      }
    } else {
      _tab = OnboardingHubTab.overview;
    }
  }

  /// Called by the embedded [OnboardingStatusScreen] every time it loads a
  /// fresh [OnboardingStatus] (initial fetch, refresh, or after a skip).
  void _handleStatus(OnboardingStatus status) {
    OnboardingTask? current;
    for (final t in status.tasks) {
      if (t.id == status.nodeId) {
        current = t;
        break;
      }
    }
    setState(() {
      _lastStatus = status;
      if (current != null && current.id != _autoNodeId) {
        _autoNodeId = current.id;
        if (current.isForm) {
          _formRef = current.ref.isNotEmpty ? current.ref : null;
          _tab = OnboardingHubTab.questionnaire;
        } else if (current.isAsk) {
          _askVisible = true;
          _tab = OnboardingHubTab.ask;
        }
      }
    });
  }

  void _openForm(OnboardingTask task) {
    setState(() {
      _formRef = task.ref.isNotEmpty ? task.ref : null;
      _tab = OnboardingHubTab.questionnaire;
    });
  }

  void _openAsk() {
    setState(() {
      _askVisible = true;
      _tab = OnboardingHubTab.ask;
    });
  }

  void _backToOverview() {
    setState(() => _tab = OnboardingHubTab.overview);
  }

  void _selectTab(OnboardingHubTab tab) {
    if (_tab == tab) return;
    setState(() => _tab = tab);
  }

  /// Whether the currently loaded status names an active task of the given
  /// type — drives both the corner button's visibility and (indirectly,
  /// via [_handleStatus]) the default tab.
  bool _currentTaskIs(bool Function(OnboardingTask) match) {
    final status = _lastStatus;
    if (status == null) return false;
    for (final t in status.tasks) {
      if (t.id == status.nodeId) return match(t);
    }
    return false;
  }

  bool get _questionnaireRelevant =>
      _tab == OnboardingHubTab.questionnaire ||
      _formRef != null ||
      _currentTaskIs((t) => t.isForm);

  bool get _askRelevant =>
      _tab == OnboardingHubTab.ask || _askVisible || _currentTaskIs((t) => t.isAsk);

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Stack(
        children: [
          _pane(),
          Positioned(
            top: 8,
            right: 8,
            child: SafeArea(
              bottom: false,
              child: _cornerTabs(context),
            ),
          ),
        ],
      ),
    );
  }

  Widget _pane() {
    switch (_tab) {
      case OnboardingHubTab.overview:
        return OnboardingStatusScreen(
          key: const ValueKey('hub-overview'),
          service: widget.service,
          liveProgress: ref.watch(donorProvider).onboardingProgress,
          onStatusLoaded: _handleStatus,
          onOpenForm: _openForm,
          onOpenAsk: _openAsk,
        );
      case OnboardingHubTab.questionnaire:
        return QuestionnaireFormScreen(
          key: ValueKey('hub-form-${_formRef ?? ""}'),
          service: widget.service,
          ref: _formRef,
          onComplete: _backToOverview,
        );
      case OnboardingHubTab.ask:
        return AskFormScreen(
          key: const ValueKey('hub-ask'),
          service: widget.service,
          onComplete: _backToOverview,
        );
    }
  }

  Widget _cornerTabs(BuildContext context) {
    final entries = <_HubTabItem>[
      const _HubTabItem(OnboardingHubTab.overview, Icons.list_alt, 'Overview'),
      if (_questionnaireRelevant)
        const _HubTabItem(OnboardingHubTab.questionnaire, Icons.auto_stories_outlined, 'Questionnaire'),
      if (_askRelevant) const _HubTabItem(OnboardingHubTab.ask, Icons.edit_outlined, 'Ask'),
    ];
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (final entry in entries) _TabButton(item: entry, active: _tab == entry.tab, onTap: () => _selectTab(entry.tab)),
      ],
    );
  }
}

class _HubTabItem {
  const _HubTabItem(this.tab, this.icon, this.tooltip);

  final OnboardingHubTab tab;
  final IconData icon;
  final String tooltip;
}

/// One corner tab button. Mirrors `DonorScreen._cornerIcons`'s `~0.5` alpha
/// convention for inactive icons, and adds a filled circle behind the
/// active tab so the current pane is obvious at a glance.
class _TabButton extends StatelessWidget {
  const _TabButton({required this.item, required this.active, required this.onTap});

  final _HubTabItem item;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final dim = KodamaColors.mark.withValues(alpha: 0.5);
    return Container(
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: active ? KodamaColors.mark.withValues(alpha: 0.16) : null,
      ),
      child: IconButton(
        icon: Icon(item.icon, color: active ? KodamaColors.mark : dim),
        tooltip: item.tooltip,
        onPressed: onTap,
      ),
    );
  }
}
