import 'package:flutter/material.dart';
import 'package:kodama_core/ui.dart';

/// Listener pages on the shared [PageRail]: the presence stays full-bleed,
/// and Speaking and Activity sit at the bottom of the rail. On a wide screen
/// a page opens beside the presence instead of over it.
class ListenerPaneShell extends StatefulWidget {
  const ListenerPaneShell({super.key, required this.presence});

  final Widget presence;

  static const double collapsedHitWidth = PageRail.collapsedHitWidth;
  static const double tabHeight = PageRail.tabHeight;
  static const Key handleKey = PageRail.defaultHandleKey;
  static const Key railKey = PageRail.defaultRailKey;
  static const Key indicatorKey = PageRail.indicatorKey;
  static const Duration railAnim = PageRail.railAnim;

  @override
  State<ListenerPaneShell> createState() => _ListenerPaneShellState();
}

class _ListenerPaneShellState extends State<ListenerPaneShell> {
  static const _presence = 'presence';
  var _selected = _presence;

  @override
  Widget build(BuildContext context) {
    return PageRail(
      presence: widget.presence,
      presenceId: _presence,
      selectedId: _selected,
      mainTabs: [
        PageRailTab(
          id: _presence,
          tooltip: 'Presence',
          icon: (color) => ColorFiltered(
            colorFilter: ColorFilter.mode(color, BlendMode.srcIn),
            child: const BonsaiMark(size: 22, gold: true),
          ),
        ),
      ],
      utilityTabs: [
        PageRailTab(
          id: 'speaking',
          tooltip: 'Speaking',
          icon: (color) => Icon(Icons.mic_none_outlined, color: color),
        ),
        PageRailTab(
          id: 'activity',
          tooltip: 'Activity',
          icon: (color) => Icon(Icons.terminal, color: color),
        ),
      ],
      splitWhenWide: true,
      onSelected: (id) => setState(() => _selected = id),
      pageFor: (id) => switch (id) {
        'speaking' => const ListeningScreen(),
        'activity' => const ActivityLogScreen(showCloseButton: false),
        _ => const SizedBox.shrink(),
      },
    );
  }
}
