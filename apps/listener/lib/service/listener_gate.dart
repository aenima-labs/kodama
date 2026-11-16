import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

/// Where the listener stands: behind the lock, picking a presence (admin
/// passkeys only), or with a presence open.
enum ListenerGate { locked, choosing, open }

class ListenerGateState {
  const ListenerGateState({this.gate = ListenerGate.locked, this.message});

  final ListenerGate gate;

  /// Why the last unlock was refused, shown under the tree.
  final String? message;
}

/// How this build unlocks on [backend]. Hosted web asks for a passkey; a
/// tester build with a baked listener bearer for that house unlocks on the
/// hold alone, unless it was built with [kPasskeyUnlock] (TestFlight).
UnlockMethod listenerUnlockMethod(BackendProfile? backend) => unlockMethodFor(
  webHosted: requiresWebLogin,
  passkeysSupported: PasskeyService.supported,
  deploymentToken: resolvedBearerToken(backend, null),
  passkeyFirst: kPasskeyUnlock,
);

/// How many passkeys this device must know before the hold asks which one.
/// The native app has one person behind it, who wants the choice every
/// time; on the web a booth visitor's hold should go straight to Touch ID
/// or Face ID while the device knows only Kaisa's.
const passkeyChooserFrom = kIsWeb ? 2 : 1;

/// The listener's lock, as in the donor app: holding the tree unlocks, and
/// holding it again in a session locks. Unlocking proves who is listening
/// ([listenerUnlockMethod]); locking ends the session and forgets that
/// sign-in, so the next unlock asks again.
///
/// An admin grant goes to the presence picker; any other goes straight to
/// its own presence and connects.
class ListenerGateNotifier extends Notifier<ListenerGateState> {
  UnlockGrant? _grant;

  UnlockMethod get method => ref.read(listenerUnlockMethodProvider);
  PasskeyUnlocker get _passkeys => ref.read(passkeyUnlockerProvider);

  @override
  ListenerGateState build() => const ListenerGateState();

  /// The hold has started: open the passkey ceremony while it runs.
  void prepare() {
    if (method == UnlockMethod.passkey) _passkeys.prepare();
  }

  void _log(String line) => ref.read(sessionProvider.notifier).log(line);

  /// The hold has completed. Returns whether the lock screen may unlock.
  /// [choose] shows this device's passkeys when it knows
  /// [passkeyChooserFrom] or more.
  Future<bool> authorize({PasskeyChooser? choose}) async {
    _log('Unlocking with ${method.name}.');
    switch (method) {
      case UnlockMethod.houseKey:
        _grant = const UnlockGrant.houseKey();
        return true;
      case UnlockMethod.passkey:
        try {
          final grant = await _passkeys.unlock(
            choose: choose,
            askFrom: passkeyChooserFrom,
          );
          await storePasskeySignIn(
            ref.read(sessionTokenProvider.notifier),
            grant.signIn!,
          );
          _grant = grant;
          state = const ListenerGateState();
          return true;
        } catch (e) {
          _log('Passkey refused: $e');
          state = ListenerGateState(message: unlockRefusal(e));
          return false;
        }
      case UnlockMethod.nfc:
        throw UnsupportedError('NFC unlock is not built yet.');
    }
  }

  /// The lock screen's wordmark beat has finished.
  Future<void> open() async {
    final grant = _grant ?? const UnlockGrant.houseKey();
    _log(
      grant.admin
          ? 'Unlocked: every presence is open.'
          : 'Unlocked: ${grant.presenceSlug}.',
    );
    if (grant.admin) {
      state = const ListenerGateState(gate: ListenerGate.choosing);
      return;
    }
    final session = ref.read(sessionProvider.notifier);
    // The sign-in stored its presence as the last one opened.
    await session.restoreSession();
    state = const ListenerGateState(gate: ListenerGate.open);
    await session.connect();
  }

  /// An admin picked a presence.
  Future<void> choose(BackendSelection selection) async {
    final session = ref.read(sessionProvider.notifier);
    await session.applySelection(selection);
    state = const ListenerGateState(gate: ListenerGate.open);
    await session.connect();
  }

  /// Held the tree in a session: end it and lock.
  Future<void> lock() async {
    _log('Locking.');
    _grant = null;
    await ref.read(sessionProvider.notifier).disconnect();
    if (method == UnlockMethod.passkey) {
      await ref.read(sessionTokenProvider.notifier).signOut();
    }
    state = const ListenerGateState();
  }
}

/// A short reason for a refused passkey, for the line under the tree.
String unlockRefusal(Object error) {
  final text = error.toString();
  if (text.contains('NotAllowedError') || text.contains('No passkey')) {
    return 'No passkey was used. Hold the tree to try again.';
  }
  if (error is PasskeyException) return text;
  return 'Could not unlock: $text';
}

final listenerUnlockMethodProvider = Provider<UnlockMethod>(
  (ref) => listenerUnlockMethod(
    ref.watch(sessionProvider.select((s) => s.selectedBackend)),
  ),
);

final passkeyUnlockerProvider = Provider<PasskeyUnlocker>(
  (ref) => PasskeyUnlocker(apiBase: passkeyApiBase),
);

final listenerGateProvider =
    NotifierProvider<ListenerGateNotifier, ListenerGateState>(
      ListenerGateNotifier.new,
    );
