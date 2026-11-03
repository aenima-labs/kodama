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

/// Picks the [UnlockMethod] for this build. Hosted web never carries a baked
/// bearer, so it always asks for a passkey; a tester build with one keeps
/// working without a passkey on the device.
UnlockMethod unlockMethodFor({
  required bool webHosted,
  required bool passkeysSupported,
  required String deploymentToken,
}) {
  if (webHosted) return UnlockMethod.passkey;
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

/// Signs in with a passkey as the lock screen's hold completes.
///
/// [prepare] opens the server's ceremony while the hold is still running,
/// so [unlock] can ask for the passkey at once: browsers only allow the
/// request shortly after the press.
class PasskeyUnlocker {
  PasskeyUnlocker({
    required Future<String> Function() apiBase,
    PasskeyService Function(String baseUrl)? service,
  }) : _apiBase = apiBase,
       _service = service ?? ((url) => PasskeyService(baseUrl: url));

  /// The server keeps a ceremony for five minutes; leave a margin.
  static const ceremonyFresh = Duration(minutes: 4);

  final Future<String> Function() _apiBase;
  final PasskeyService Function(String baseUrl) _service;

  PasskeyService? _open;
  Future<PasskeyLogin>? _pending;

  /// Opens a ceremony unless a fresh one is already waiting. Errors surface
  /// from [unlock], which tries again.
  void prepare() {
    _pending ??= _begin();
  }

  Future<PasskeyLogin> _begin() async {
    final service = _open ??= _service(await _apiBase());
    return service.beginSignIn();
  }

  Future<UnlockGrant> unlock() async {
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
    final signIn = await _open!.finishSignIn(login);
    return UnlockGrant.fromPasskey(signIn);
  }
}
