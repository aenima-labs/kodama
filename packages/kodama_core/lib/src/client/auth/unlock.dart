import '../../config/kodama_config.dart';
import 'known_passkeys.dart';
import 'passkey_service.dart';

/// How the lock screen's hold proves who is unlocking.
enum UnlockMethod {
  /// A kodama.house passkey: the browser or the OS asks for it as the hold
  /// completes. Hosted web always unlocks this way.
  passkey,

  /// A build with a baked deployment bearer (the laptop stack, `--hosted`
  /// runs): the hold alone unlocks, and every presence is open to it.
  houseKey,

  /// Tapping the bonsai's NFC pad. Not built yet: it would resolve the tag
  /// with `NfcApi.resolve` (wired by `NfcWakeBinder`) into an [UnlockGrant]
  /// for that tag's presence, the way [PasskeyUnlocker] does for a passkey.
  nfc,
}

/// A build that unlocks with a passkey even though it carries a baked
/// bearer: `--dart-define=KODAMA_PASSKEY_UNLOCK=true`. The listener's
/// TestFlight builds set it (in their fastlane lane), so the hold asks for
/// a passkey on hosted dev instead of opening every presence with the house
/// key.
const kPasskeyUnlock = bool.fromEnvironment('KODAMA_PASSKEY_UNLOCK');

/// Picks the [UnlockMethod] for this build. Hosted web never carries a baked
/// bearer, so it always asks for a passkey; a tester build with one keeps
/// working without a passkey on the device, unless [passkeyFirst] says to
/// ask for one wherever passkeys work.
UnlockMethod unlockMethodFor({
  required bool webHosted,
  required bool passkeysSupported,
  required String deploymentToken,
  bool passkeyFirst = false,
}) {
  if (webHosted) return UnlockMethod.passkey;
  if (passkeyFirst && passkeysSupported) return UnlockMethod.passkey;
  if (deploymentToken.isNotEmpty) return UnlockMethod.houseKey;
  if (passkeysSupported) return UnlockMethod.passkey;
  return UnlockMethod.houseKey;
}

/// What an unlock opens. An [admin] grant may open every presence, so the
/// app shows its presence picker; otherwise it goes straight to
/// [presenceSlug].
class UnlockGrant {
  const UnlockGrant({
    required this.admin,
    this.presenceSlug = '',
    this.presenceName = '',
    this.signIn,
  });

  /// A deployment bearer is not a person's sign-in: it sees every presence.
  const UnlockGrant.houseKey() : this(admin: true);

  factory UnlockGrant.fromPasskey(PasskeySignIn signIn) => UnlockGrant(
    admin: signIn.admin,
    presenceSlug: signIn.presenceSlug,
    presenceName: signIn.presenceName,
    signIn: signIn,
  );

  final bool admin;
  final String presenceSlug;
  final String presenceName;

  /// The passkey sign-in behind this grant, for the app to store.
  final PasskeySignIn? signIn;

  /// Goes straight to one presence, without the picker.
  bool get opensOnePresence => !admin && presenceSlug.isNotEmpty;
}

/// What the person picked in the passkey chooser: one of this device's
/// known passkeys, or [PasskeyChoice.any] for the system's own list.
class PasskeyChoice {
  const PasskeyChoice(KnownPasskey this.passkey);
  const PasskeyChoice.any() : passkey = null;

  final KnownPasskey? passkey;
}

/// Takes a passkey off this device's list.
typedef PasskeyForget = Future<void> Function(KnownPasskey passkey);

/// Shows [known] and returns the pick, or null when the person closed the
/// chooser.
typedef PasskeyChooser =
    Future<PasskeyChoice?> Function(
      List<KnownPasskey> known,
      PasskeyForget forget,
    );

/// Which passkey to ask the browser or OS for. When this device knows at
/// least [askFrom] passkeys for [role] (two by default, one at the least),
/// [choose] lets the person pick one; returns its credential id, or null to
/// offer every passkey (the system's list, which also holds synced passkeys
/// this device has not used yet).
///
/// Throws [PasskeyException] when the chooser is closed without a pick.
Future<String?> pickPasskey(
  PasskeyService service, {
  required String role,
  PasskeyChooser? choose,
  int askFrom = 2,
}) async {
  if (choose == null) return null;
  final known = await service.knownPasskeys(role: role);
  if (known.isEmpty || known.length < askFrom) return null;
  final choice = await choose(
    known,
    (passkey) => service.forgetPasskey(passkey.credentialId),
  );
  if (choice == null) throw PasskeyException('No passkey was chosen.');
  return choice.passkey?.credentialId;
}

/// Signs in with a passkey as the lock screen's hold completes.
///
/// [prepare] opens the server's ceremony while the hold is still running,
/// so [unlock] can ask for the passkey at once: browsers only allow the
/// request shortly after the press. When this device knows more than one
/// passkey, [unlock] first lets the person pick (see [pickPasskey]).
class PasskeyUnlocker {
  PasskeyUnlocker({
    required Future<String> Function() apiBase,
    PasskeyService Function(String baseUrl)? service,
    String Function()? role,
  }) : _apiBase = apiBase,
       _service = service ?? ((url) => PasskeyService(baseUrl: url)),
       _role = role ?? (() => KodamaConfig.current.role.wire);

  /// The server keeps a ceremony for five minutes; leave a margin.
  static const ceremonyFresh = Duration(minutes: 4);

  final Future<String> Function() _apiBase;
  final PasskeyService Function(String baseUrl) _service;
  final String Function() _role;

  Future<PasskeyService>? _open;
  Future<PasskeyLogin>? _pending;

  /// Opens a ceremony unless a fresh one is already waiting. Errors surface
  /// from [unlock], which tries again.
  void prepare() {
    _pending ??= _begin()..ignore();
  }

  Future<PasskeyService> _opened() async {
    final open = _open ??= _apiBase().then(_service);
    try {
      return await open;
    } catch (_) {
      _open = null;
      rethrow;
    }
  }

  Future<PasskeyLogin> _begin() async => (await _opened()).beginSignIn();

  /// Asks for the passkey ([choose] picks one when this device knows
  /// [askFrom] or more, see [pickPasskey]) and signs in with it.
  Future<UnlockGrant> unlock({PasskeyChooser? choose, int askFrom = 2}) async {
    // The ceremony opens while the chooser is up; a closed chooser leaves
    // it waiting for the next hold.
    prepare();
    final service = await _opened();
    final credentialId = await pickPasskey(
      service,
      role: _role(),
      choose: choose,
      askFrom: askFrom,
    );
    PasskeyLogin login;
    try {
      login = await (_pending ?? _begin());
      if (DateTime.now().difference(login.openedAt) > ceremonyFresh) {
        login = await _begin();
      }
    } catch (_) {
      _pending = null;
      login = await _begin();
    }
    // A ceremony can be finished once, whatever the outcome.
    _pending = null;
    final signIn = await service.finishSignIn(
      login,
      credentialId: credentialId,
    );
    return UnlockGrant.fromPasskey(signIn);
  }
}
