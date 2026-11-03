import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';
import 'package:kodama_permissions/kodama_permissions.dart';

import '../service/donor_live.dart';
import '../service/memorome_service.dart';
import '../service/onboarding_service.dart';
import '../ui/donor_pane_shell.dart';

/// Builds an [OnboardingService] for the active session, or null if there is
/// no backend/presence to talk to yet. A top-level function (rather than a
/// private method) so both `_DonorScreenState` and `GlobalSessionOverlay`
/// (which needs one to open the self-portrait flow from its progress pill,
/// without going through `DonorScreen`'s widget state) can build one.
OnboardingService? buildOnboardingService(
  SessionState sess,
  WidgetRef ref,
) {
  if (sess.apiUrl == null || !sess.hasPresence) return null;
  return OnboardingService(
    baseUrl: sess.apiUrl!,
    bearerToken: resolvedBearerToken(
      sess.selectedBackend,
      ref.read(sessionTokenProvider),
    ),
    presenceSlug: sess.presenceSlug,
  );
}

// ---- Screen ---------------------------------------------------------------

class DonorScreen extends ConsumerStatefulWidget {
  const DonorScreen({super.key});

  @override
  ConsumerState<DonorScreen> createState() => _DonorScreenState();
}

class _DonorScreenState extends ConsumerState<DonorScreen> {
  @override
  void initState() {
    super.initState();
    // Restore the persisted backend selection and last-used presence profile.
    Future.microtask(() => ref.read(sessionProvider.notifier).restoreSession());
    Future.microtask(() => ref.read(presenceStyleProvider.notifier).restore());
    Future.microtask(() => ref.read(paperModeProvider.notifier).restore());
    Future.microtask(() => ref.read(listenModeProvider.notifier).restore());
  }

  Future<void> _openChooser(BuildContext context) async {
    final notifier = ref.read(sessionProvider.notifier);
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => PresenceChooserScreen(
          allowDismiss: true,
          allowCreate: true,
          onSelected: (selection) {
            Navigator.of(context).pop();
            notifier.applySelection(selection);
          },
        ),
      ),
    );
  }

  Future<void> _showManualHostSheet(BuildContext context) {
    final notifier = ref.read(sessionProvider.notifier);
    return showManualHostSheet(
      context,
      onConnect: (host) => notifier.connect(manualHost: host),
    );
  }

  MemoromeService? _memoromeService(SessionState sess) {
    if (sess.apiUrl == null || !sess.hasPresence) return null;
    return MemoromeService(
      baseUrl: sess.apiUrl!,
      bearerToken: resolvedBearerToken(
        sess.selectedBackend,
        ref.read(sessionTokenProvider),
      ),
      presenceSlug: sess.presenceSlug,
    );
  }

  /// Every pane shares the sheet from [KodamaPaper].
  Widget _shell({required Widget presence, required SessionState sess}) {
    return Scaffold(
      backgroundColor: Colors.transparent,
      body: DonorPaneShell(
        presence: presence,
        onboardingService: buildOnboardingService(sess, ref),
        memoromeService: _memoromeService(sess),
        liveProgress: ref.watch(donorLiveProvider),
        sessionUnlocked: sess.agentState != AgentState.idle,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return KodamaPaper(child: _session(context));
  }

  Widget _session(BuildContext context) {
    final sess = ref.watch(sessionProvider);
    final notifier = ref.read(sessionProvider.notifier);
    final listenMode = ref.watch(listenModeProvider);
    final passkey = signedInWithPasskey(ref.watch(sessionTokenProvider));
    ref.listen(sessionTokenProvider, (prev, next) {
      if (signedInWithPasskey(next) && next != prev) {
        notifier.restoreSession();
      }
    });

    // Listen-mode publishing, and the armed/enabled state machine for the
    // listen button itself, now live in GlobalSessionOverlay (which hosts
    // the button so it can render above every route, not just this one).

    if (sess.agentState == AgentState.idle) {
      if (!sess.sessionReady) {
        return const Scaffold(backgroundColor: Colors.transparent);
      }
      if (!sess.hasPresence) {
        if (passkey) {
          return const Scaffold(
            backgroundColor: Colors.transparent,
            body: Center(child: KodamaLoadingView()),
          );
        }
        return PresenceChooserScreen(
          allowCreate: true,
          onSelected: (selection) => notifier.applySelection(selection),
        );
      }
      return _shell(
        sess: sess,
        presence: LockScreen(
          onUnlock: () => notifier.connect(),
          presenceName: sess.presenceName.isNotEmpty
              ? sess.presenceName
              : sess.presenceSlug,
          houseLabel: passkey ? null : sess.selectedBackend?.houseLabel,
          onChangePresence: passkey ? null : () => _openChooser(context),
        ),
      );
    }

    final mood = sessionMoodFor(
      sess.agentState,
      listenMode: listenMode,
      listenArmed: sess.listenArmed,
    );
    final presenceStyle = ref.watch(presenceStyleProvider);
    final gatedAmplitude = mood == SessionMood.speaking ? sess.amplitude : 0.0;
    final showManualHost =
        sess.agentState == AgentState.error &&
        (sess.errorMessage?.contains('Could not find') ?? false);

    final paper = PaperPalette.resolve(
      ref.watch(paperModeProvider),
      MediaQuery.platformBrightnessOf(context),
    );

    return _shell(
      sess: sess,
      presence: PaperSurface(
        child: SafeArea(
          child: Stack(
            children: [
              // Full bleed: the falling styles use the whole screen, so the
              // hold-to-end gesture covers it rather than a centered object.
              SizedBox.expand(
                child: HoldToTrigger(
                  duration: KMotion.draw,
                  onComplete: () {
                    if (sess.agentState == AgentState.error) {
                      notifier.clearError();
                    } else {
                      notifier.disconnect();
                    }
                  },
                  // Debug-only: a stray double-tap must not change what a real
                  // donor is looking at mid-conversation. Release builds pick
                  // the style from the gallery instead.
                  onDoubleTap: kDebugMode
                      ? () => ref.read(presenceStyleProvider.notifier).cycle()
                      : null,
                  builder: (context, progress) => PresenceVisual(
                    style: presenceStyle,
                    mood: mood,
                    amplitude: gatedAmplitude,
                    errorTint: sess.agentState == AgentState.error,
                    holdProgress: progress,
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
              if (showManualHost)
                Positioned(
                  bottom: 24,
                  left: 0,
                  right: 0,
                  child: Center(
                    child: IconButton(
                      icon: Icon(
                        Icons.wifi_off,
                        color: paper.text.withValues(alpha: 0.5),
                      ),
                      tooltip: 'Enter server address manually',
                      onPressed: () => _showManualHostSheet(context),
                    ),
                  ),
                ),
              if (sess.showOpenSettings)
                Positioned(
                  bottom: 24,
                  left: 24,
                  right: 24,
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        sess.errorMessage ??
                            'Microphone access is needed to continue.',
                        textAlign: TextAlign.center,
                        style: TextStyle(
                          color: paper.text.withValues(alpha: 0.8),
                        ),
                      ),
                      IconButton(
                        icon: Icon(
                          Icons.settings,
                          color: paper.text.withValues(alpha: 0.7),
                        ),
                        tooltip: 'Open Settings',
                        onPressed: () =>
                            const MicrophonePermission().openSettings(),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}
