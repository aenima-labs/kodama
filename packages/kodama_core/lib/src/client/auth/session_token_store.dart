import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _tokenKey = 'kodama_device_token';

/// Browser (and optional native) session token minted by POST /v1/handoff
/// complete. Hosted web uses this instead of baked GCP donor tokens.
class SessionTokenStore {
  const SessionTokenStore();

  Future<String?> read() async {
    final prefs = await SharedPreferences.getInstance();
    return prefs.getString(_tokenKey);
  }

  Future<void> write(String token) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_tokenKey, token);
  }

  Future<void> clear() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_tokenKey);
  }
}

class SessionTokenNotifier extends Notifier<String?> {
  final _store = const SessionTokenStore();

  @override
  String? build() => null;

  Future<void> restore() async {
    state = await _store.read();
  }

  Future<void> setToken(String token) async {
    await _store.write(token);
    state = token;
  }

  Future<void> signOut() async {
    await _store.clear();
    state = null;
  }
}

final sessionTokenProvider = NotifierProvider<SessionTokenNotifier, String?>(
  SessionTokenNotifier.new,
);

/// A passkey (or a QR handoff) minted this device token. The static listener
/// and donor bearers are not stored here, so an empty value is the tester
/// path that still shows the chooser and the house name.
bool signedInWithPasskey(String? deviceToken) =>
    deviceToken != null && deviceToken.isNotEmpty;
