import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:kodama_permissions/kodama_permissions.dart';

import '../service/listener_gate.dart';
import '../service/listener_live.dart';
import '../ui/heard_quiet_cue.dart';
import '../ui/listener_pane_shell.dart';
import '../ui/photo_print.dart';
import '../ui/tap_to_hear_cue.dart';
import '../ui/tour_card.dart';

/// The listener's one screen, as in the donor app: the lock (hold the tree
/// to unlock), the presence picker for an admin passkey, and the live
/// presence (hold the tree again to lock).
class SessionScreen extends ConsumerStatefulWidget {
  const SessionScreen({super.key});

  @override
  ConsumerState<SessionScreen> createState() => _SessionScreenState();
}

class _SessionScreenState extends ConsumerState<SessionScreen> {
  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence, so the
    // lock can name who it opens.
    Future.microtask(() => ref.read(sessionProvider.notifier).restoreSession());
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(sessionProvider);
    final gate = ref.watch(listenerGateProvider);
    final gates = ref.read(listenerGateProvider.notifier);

    if (!sess.sessionReady) {
      return const Scaffold(backgroundColor: Colors.transparent);
    }

    final name = sess.presenceName.isNotEmpty
        ? sess.presenceName
        : sess.presenceSlug;

    return switch (gate.gate) {
      ListenerGate.locked => ListenerPaneShell(
        presence: LockScreen(
          key: const ValueKey('listener-lock'),
          presenceName: name,
          message: gate.message,
          onHoldStart: gates.prepare,
          authorize: () => gates.authorize(
            choose: (known, forget) async {
              if (!mounted) return null;
              return showPasskeyChooser(context, known, forget);
            },
          ),
          onUnlock: gates.open,
        ),
      ),
      ListenerGate.choosing => ListenerPaneShell(
        presence: PresenceChooserScreen(
          title: 'Who are you visiting?',
          emptyMessage:
              'No one here yet — create a presence from the donor app.',
          trailingInset: ListenerPaneShell.collapsedHitWidth,
          onSelected: gates.choose,
        ),
      ),
      ListenerGate.open => ListenerPaneShell(
        presence: sess.agentState == AgentState.idle
            // The session ended on its own: still signed in, so the hold
            // reconnects without asking again.
            ? LockScreen(
                key: const ValueKey('listener-rejoin'),
                presenceName: name,
                onUnlock: () => ref.read(sessionProvider.notifier).connect(),
              )
            : const _LivePresence(),
      ),
    };
  }
}

/// The open presence, full bleed. Holding the tree locks, as in the donor
/// app; on an error the same hold clears it.
class _LivePresence extends ConsumerWidget {
  const _LivePresence();

  /// The tree grows until it spans this much of its pane's short side.
  static final _growTree = GrowWithSpace.toFraction(
    markSize: MarkGeometry.markSize,
    fraction: 0.46,
  );

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final sess = ref.watch(sessionProvider);
    final notifier = ref.read(sessionProvider.notifier);
    final listenMode = ref.watch(listenModeProvider);
    final cards = ref.watch(revealCardsProvider);
    final photo = ref.watch(revealPhotoProvider);
    final tour = ref.watch(revealTourProvider);
    final paper = PaperPalette.resolve(
      ref.watch(paperModeProvider),
      MediaQuery.platformBrightnessOf(context),
    );

    final mood = sessionMoodFor(
      sess.agentState,
      listenMode: listenMode,
      listenArmed: sess.listenArmed,
    );
    final error = sess.agentState == AgentState.error;
    final showManualHost =
        error && (sess.errorMessage?.contains('Could not find') ?? false);

    return PaperSurface(
      child: SafeArea(
        child: Stack(
          children: [
            SizedBox.expand(
              child: HoldToTrigger(
                duration: KMotion.draw,
                onComplete: () {
                  if (error) {
                    notifier.clearError();
                  } else {
                    ref.read(listenerGateProvider.notifier).lock();
                  }
                },
                builder: (context, progress) => GrowWithSpace(
                  scaleFor: _growTree,
                  child: PresenceVisual(
                    style: PresenceStyle.bonsaiStardust,
                    mood: mood,
                    amplitude: mood == SessionMood.speaking
                        ? sess.amplitude
                        : 0,
                    errorTint: error,
                    holdProgress: progress,
                  ),
                ),
              ),
            ),
            if (sess.agentState == AgentState.interrupted)
              Positioned.fill(
                child: IgnorePointer(
                  child: ColoredBox(
                    color: paper.ground.withValues(alpha: 0.72),
                  ),
                ),
              ),
            Positioned(
              top: 24,
              left: 24,
              right: PageRail.collapsedHitWidth + 24,
              child: const Center(child: HeardQuietCue()),
            ),
            Positioned(
              top: 72,
              left: 24,
              right: PageRail.collapsedHitWidth + 24,
              child: const Center(child: TapToHearCue()),
            ),
            Positioned(
              left: 24,
              right: PageRail.collapsedHitWidth + 24,
              bottom: cards.isNotEmpty || tour != null ? 312 : 24,
              child: Center(
                child: AnimatedSwitcher(
                  duration: KMotion.draw,
                  child: photo == null
                      ? const SizedBox.shrink()
                      : PhotoPrint(
                          key: ValueKey(photo.file),
                          photo: photo,
                          onDismiss: ref
                              .read(revealPhotoProvider.notifier)
                              .dismiss,
                        ),
                ),
              ),
            ),
            // A tour beat's card takes the slot the reveal cards use.
            if (tour != null)
              Positioned(
                left: 24,
                right: PageRail.collapsedHitWidth + 24,
                bottom: 24,
                child: Center(
                  child: AnimatedSwitcher(
                    duration: KMotion.draw,
                    child: TourCard(
                      key: ValueKey('${tour.layer}-${tour.beat}'),
                      tour: tour,
                    ),
                  ),
                ),
              )
            else if (cards.isNotEmpty)
              Positioned(
                left: 24,
                right: PageRail.collapsedHitWidth + 24,
                bottom: 24,
                child: Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(
                      maxWidth: 520,
                      maxHeight: 280,
                    ),
                    child: ListView.builder(
                      shrinkWrap: true,
                      reverse: true,
                      itemCount: cards.length,
                      itemBuilder: (_, i) =>
                          _RevealCardWidget(card: cards[cards.length - 1 - i]),
                    ),
                  ),
                ),
              ),
            if (error)
              Positioned(
                bottom: 24,
                left: 24,
                right: 24,
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      sess.errorMessage ?? 'Something went wrong.',
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        color: paper.text.withValues(alpha: 0.8),
                      ),
                    ),
                    const SizedBox(height: 4),
                    Text(
                      'Hold the tree to start again.',
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        color: paper.text.withValues(alpha: 0.5),
                        fontSize: 12,
                      ),
                    ),
                    if (sess.showOpenSettings)
                      IconButton(
                        icon: Icon(
                          Icons.settings,
                          color: paper.text.withValues(alpha: 0.7),
                        ),
                        tooltip: 'Open Settings',
                        onPressed: () =>
                            const MicrophonePermission().openSettings(),
                      ),
                    if (showManualHost)
                      IconButton(
                        icon: Icon(
                          Icons.wifi_off,
                          color: paper.text.withValues(alpha: 0.5),
                        ),
                        tooltip: 'Enter server address manually',
                        onPressed: () => showManualHostSheet(
                          context,
                          onConnect: (host) =>
                              notifier.connect(manualHost: host),
                        ),
                      ),
                  ],
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _RevealCardWidget extends StatelessWidget {
  final RevealCard card;
  const _RevealCardWidget({required this.card});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: ACard(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '"${card.caption}"',
              style: context.aText.bodyMedium?.copyWith(
                color: colors.textPrimary,
                fontStyle: FontStyle.italic,
              ),
            ),
            if (card.path.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  card.path,
                  style: context.aText.bodySmall?.copyWith(
                    color: colors.textTertiary,
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}
