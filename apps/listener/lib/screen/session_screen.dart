import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:kodama_permissions/kodama_permissions.dart';

import '../service/listener_live.dart';
import '../ui/heard_quiet_cue.dart';
import '../ui/listener_pane_shell.dart';

class SessionScreen extends ConsumerStatefulWidget {
  const SessionScreen({super.key});

  @override
  ConsumerState<SessionScreen> createState() => _SessionScreenState();
}

class _SessionScreenState extends ConsumerState<SessionScreen> {
  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(sessionProvider.notifier).restoreSession());
  }

  Future<void> _openChooser(BuildContext context) async {
    final notifier = ref.read(sessionProvider.notifier);
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => _chooser(
          allowDismiss: true,
          onSelected: (selection) {
            Navigator.of(context).pop();
            notifier.applySelection(selection);
          },
        ),
      ),
    );
  }

  Widget _chooser({
    bool allowDismiss = false,
    double trailingInset = 0,
    required ValueChanged<BackendSelection> onSelected,
  }) {
    return PresenceChooserScreen(
      title: 'Who are you visiting?',
      emptyMessage: 'No one here yet — create a presence from the donor app.',
      allowDismiss: allowDismiss,
      trailingInset: trailingInset,
      onSelected: onSelected,
    );
  }

  @override
  Widget build(BuildContext context) {
    final sess = ref.watch(sessionProvider);
    final notifier = ref.read(sessionProvider.notifier);
    final passkey = signedInWithPasskey(ref.watch(sessionTokenProvider));
    ref.listen(sessionTokenProvider, (prev, next) {
      if (signedInWithPasskey(next) && next != prev) {
        notifier.restoreSession();
      }
    });
    final colors = context.aColors;
    final listenMode = ref.watch(listenModeProvider);
    final cards = ref.watch(revealCardsProvider);

    if (!sess.sessionReady) {
      return const Scaffold(
        backgroundColor: Colors.transparent,
        body: SizedBox.expand(),
      );
    }

    if (sess.agentState == AgentState.idle && !sess.hasPresence) {
      if (passkey) {
        return const Scaffold(
          backgroundColor: Colors.transparent,
          body: Center(child: KodamaLoadingView(gold: true)),
        );
      }
      return ListenerPaneShell(
        presence: _chooser(
          trailingInset: ListenerPaneShell.collapsedHitWidth,
          onSelected: notifier.applySelection,
        ),
      );
    }

    final mood = sessionMoodFor(
      sess.agentState,
      listenMode: listenMode,
      listenArmed: sess.listenArmed,
    );
    final busy =
        sess.agentState == AgentState.discovering ||
        sess.agentState == AgentState.connecting;
    final canEnterHost =
        sess.agentState == AgentState.error &&
        (sess.errorMessage?.contains('Could not find') ?? false);

    return ListenerPaneShell(
      presence: Scaffold(
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          automaticallyImplyLeading: false,
          leading: sess.agentState == AgentState.idle
              ? null
              : IconButton(
                  icon: Icon(Icons.close, color: colors.textTertiary),
                  tooltip: 'End session',
                  onPressed: () => notifier.disconnect(),
                ),
          title: Text(
            'Kodama',
            style: context.aText.titleMedium?.copyWith(
              color: colors.textSecondary,
              fontWeight: FontWeight.w300,
            ),
          ),
        ),
        body: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            children: [
              Expanded(
                flex: 1,
                child: PresenceVisual(
                  style: PresenceStyle.bonsaiStardust,
                  mood: mood,
                  amplitude: mood == SessionMood.speaking ? sess.amplitude : 0,
                  errorTint: sess.agentState == AgentState.error,
                ),
              ),

              if (sess.errorMessage != null)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: Text(
                    sess.errorMessage!,
                    style: context.aText.bodySmall?.copyWith(
                      color: colors.error,
                    ),
                    textAlign: TextAlign.center,
                  ),
                ),

              const HeardQuietCue(),

              if (cards.isNotEmpty)
                Expanded(
                  flex: 2,
                  child: ListView.builder(
                    itemCount: cards.length,
                    reverse: true,
                    itemBuilder: (_, i) =>
                        _RevealCardWidget(card: cards[cards.length - 1 - i]),
                  ),
                ),

              const SizedBox(height: 24),

              if (sess.agentState == AgentState.idle) ...[
                _IdleIdentity(
                  name: sess.presenceName.isNotEmpty
                      ? sess.presenceName
                      : sess.presenceSlug,
                  house: passkey ? null : sess.selectedBackend?.houseLabel,
                  onTap: passkey ? null : () => _openChooser(context),
                ),
                const SizedBox(height: 20),
                _ConnectButton(onTap: () => notifier.connect()),
              ] else if (busy)
                const _ConnectButton(onTap: null, loading: true)
              else if (sess.agentState == AgentState.error) ...[
                _ConnectButton(
                  onTap: () => notifier.connect(),
                  semanticLabel: 'Retry connection',
                ),
                if (sess.showOpenSettings) ...[
                  const SizedBox(height: 16),
                  AButton.icon(
                    icon: Icons.settings,
                    label: 'Open Settings',
                    variant: AButtonVariant.outlined,
                    size: AButtonSize.medium,
                    onPressed: () =>
                        const MicrophonePermission().openSettings(),
                  ),
                ],
                if (canEnterHost) ...[
                  const SizedBox(height: 16),
                  AButton.icon(
                    icon: Icons.wifi_off,
                    label: 'Enter server address',
                    variant: AButtonVariant.outlined,
                    size: AButtonSize.medium,
                    onPressed: () => showManualHostSheet(
                      context,
                      onConnect: (host) => notifier.connect(manualHost: host),
                    ),
                  ),
                ],
              ],

              const SizedBox(height: 32),
            ],
          ),
        ),
      ),
    );
  }
}

class _IdleIdentity extends StatelessWidget {
  const _IdleIdentity({required this.name, this.house, this.onTap});

  final String name;
  final String? house;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              name,
              textAlign: TextAlign.center,
              style: GoogleFonts.cinzel(
                color: colors.textPrimary,
                fontSize: 20,
                fontWeight: FontWeight.w500,
                letterSpacing: 1.4,
              ),
            ),
            if (house != null && house!.isNotEmpty) ...[
              const SizedBox(height: 6),
              Text(
                house!,
                style: GoogleFonts.sourceSans3(
                  color: colors.textTertiary,
                  fontSize: 12,
                  letterSpacing: 1.8,
                  fontWeight: FontWeight.w500,
                ),
              ),
            ],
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

class _ConnectButton extends StatelessWidget {
  final VoidCallback? onTap;
  final bool loading;
  final String semanticLabel;
  const _ConnectButton({
    required this.onTap,
    this.loading = false,
    this.semanticLabel = 'Connect and begin session',
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effects = context.aEffects;

    return APressable(
      onTap: onTap,
      loading: loading,
      semanticLabel: semanticLabel,
      child: DecoratedBox(
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: colors.accent,
          boxShadow: effects.accentGlow,
        ),
        child: SizedBox(
          width: 120,
          height: 120,
          child: Icon(Icons.play_arrow, size: 48, color: colors.textOnAccent),
        ),
      ),
    );
  }
}
