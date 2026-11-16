import 'dart:convert';

import 'package:http/http.dart' as http;

import 'known_passkeys.dart';
import 'passkey/passkey_platform.dart' as platform;

/// What a passkey opens: one presence, in one role, for the donor or a
/// named listener. An [admin] passkey may open every presence, so the app
/// shows its presence picker after unlock.
class PasskeySignIn {
  const PasskeySignIn({
    required this.token,
    required this.role,
    required this.presenceSlug,
    required this.presenceName,
    this.listenerName = '',
    this.admin = false,
    this.label = '',
  });

  final String token;
  final String role;
  final String presenceSlug;
  final String presenceName;
  final String listenerName;
  final bool admin;

  /// The name the passkey was saved under (empty from an older server).
  final String label;

  factory PasskeySignIn.fromJson(Map<String, dynamic> json) {
    final listener = json['listener'];
    return PasskeySignIn(
      token: json['token'] as String? ?? '',
      role: json['role'] as String? ?? '',
      presenceSlug: json['presence_slug'] as String? ?? '',
      presenceName: json['presence_name'] as String? ?? '',
      listenerName: listener is Map
          ? (listener['display_name'] as String? ?? '')
          : '',
      admin: json['admin'] as bool? ?? false,
      label: json['label'] as String? ?? '',
    );
  }
}

/// A sign-in ceremony the server has opened: the challenge the browser or
/// password manager signs. Valid for a few minutes, and only once.
class PasskeyLogin {
  const PasskeyLogin({
    required this.ceremonyId,
    required this.options,
    required this.openedAt,
  });

  final String ceremonyId;
  final Map<String, dynamic> options;
  final DateTime openedAt;
}

/// An enrollment the server is waiting on: who the passkey will be for.
class PasskeyEnrollment {
  const PasskeyEnrollment({
    required this.ceremonyId,
    required this.label,
    required this.options,
  });

  final String ceremonyId;
  final String label;
  final Map<String, dynamic> options;
}

typedef PasskeyCeremony =
    Future<Map<String, dynamic>> Function(Map<String, dynamic> options);

class PasskeyException implements Exception {
  PasskeyException(this.message, {this.statusCode});
  final String message;

  /// The HTTP status kodama-api refused with, if it did.
  final int? statusCode;
  @override
  String toString() => message;
}

/// kodama-api's passkey routes: enroll from an invite code, sign in with
/// any passkey this device holds (the browser or password manager asks), or
/// with one of the [knownPasskeys] the person picked.
class PasskeyService {
  PasskeyService({
    required this.baseUrl,
    http.Client? client,
    PasskeyCeremony? create,
    PasskeyCeremony? get,
    KnownPasskeyStore known = const KnownPasskeyStore(),
    DateTime Function()? now,
  }) : _client = client ?? http.Client(),
       _create = create ?? platform.createPasskey,
       _get = get ?? platform.getPasskey,
       _known = known,
       _now = now ?? DateTime.now;

  final String baseUrl;
  final http.Client _client;
  final PasskeyCeremony _create;
  final PasskeyCeremony _get;
  final KnownPasskeyStore _known;
  final DateTime Function() _now;

  static bool get supported => platform.passkeysSupported;

  /// Starts enrolling the invite [code]; the returned label names who the
  /// passkey is for. Call [finishEnrollment] from a user gesture.
  Future<PasskeyEnrollment> beginEnrollment(String code) async {
    final body = await _post('/v1/passkeys/register/begin', {'code': code});
    return PasskeyEnrollment(
      ceremonyId: body['ceremony_id'] as String,
      label: body['label'] as String? ?? '',
      options: (body['options'] as Map).cast<String, dynamic>(),
    );
  }

  Future<PasskeySignIn> finishEnrollment(PasskeyEnrollment enrollment) async {
    final credential = await _create(enrollment.options);
    final body = await _post('/v1/passkeys/register/finish', {
      'ceremony_id': enrollment.ceremonyId,
      'credential': credential,
    });
    final signIn = PasskeySignIn.fromJson(body);
    await _remember(credential, signIn, label: enrollment.label);
    return signIn;
  }

  /// The passkeys this device has created or signed in with on this
  /// server for [role], most recently used first. Empty if they cannot be
  /// read.
  Future<List<KnownPasskey>> knownPasskeys({required String role}) async {
    try {
      return await _known.list(baseUrl, role: role);
    } catch (_) {
      return const [];
    }
  }

  /// Takes a passkey off this device's list. It stays in the password
  /// manager, and comes back the next time it signs in here.
  Future<void> forgetPasskey(String credentialId) async {
    try {
      await _known.forget(baseUrl, credentialId);
    } catch (_) {}
  }

  Future<PasskeySignIn> signIn({String? credentialId}) async =>
      finishSignIn(await beginSignIn(), credentialId: credentialId);

  /// Opens a sign-in ceremony. Opening it early (while the tree is still
  /// being held) lets [finishSignIn] ask for the passkey straight away,
  /// inside the browser's window for a user gesture.
  Future<PasskeyLogin> beginSignIn() async {
    final begin = await _post('/v1/passkeys/login/begin', const {});
    return PasskeyLogin(
      ceremonyId: begin['ceremony_id'] as String,
      options: (begin['options'] as Map).cast<String, dynamic>(),
      openedAt: DateTime.now(),
    );
  }

  /// Asks for a passkey and finishes [login] with it. With [credentialId]
  /// the browser or OS asks for that passkey only; without, it offers every
  /// passkey this device holds for kodama.house.
  Future<PasskeySignIn> finishSignIn(
    PasskeyLogin login, {
    String? credentialId,
  }) async {
    final credential = await _get(
      credentialId == null
          ? login.options
          : onlyCredential(login.options, credentialId),
    );
    final Map<String, dynamic> body;
    try {
      body = await _post('/v1/passkeys/login/finish', {
        'ceremony_id': login.ceremonyId,
        'credential': credential,
      });
    } on PasskeyException catch (e) {
      // Revoked, or unknown to this server: no use offering it again.
      final id = credential['id'];
      if (e.statusCode == 401 && id is String) {
        await forgetPasskey(id);
        throw PasskeyException(
          'This passkey is no longer accepted.',
          statusCode: 401,
        );
      }
      rethrow;
    }
    final signIn = PasskeySignIn.fromJson(body);
    await _remember(credential, signIn);
    return signIn;
  }

  /// Request [options] narrowed to one passkey.
  static Map<String, dynamic> onlyCredential(
    Map<String, dynamic> options,
    String credentialId,
  ) => {
    ...options,
    'allowCredentials': [
      {'type': 'public-key', 'id': credentialId},
    ],
  };

  // Best effort: a sign-in that worked must not fail on local storage.
  Future<void> _remember(
    Map<String, dynamic> credential,
    PasskeySignIn signIn, {
    String label = '',
  }) async {
    final id = credential['id'];
    if (id is! String || id.isEmpty) return;
    try {
      await _known.remember(
        baseUrl,
        KnownPasskey(
          credentialId: id,
          role: signIn.role,
          label: signIn.label.isNotEmpty ? signIn.label : label,
          presenceSlug: signIn.presenceSlug,
          presenceName: signIn.presenceName,
          listenerName: signIn.listenerName,
          admin: signIn.admin,
          lastUsed: _now(),
        ),
      );
    } catch (_) {}
  }

  Future<Map<String, dynamic>> _post(String path, Object body) async {
    final res = await _client.post(
      Uri.parse(baseUrl).resolve(path),
      headers: {'Content-Type': 'application/json'},
      body: jsonEncode(body),
    );
    if (res.statusCode != 200) {
      throw PasskeyException(
        res.body.trim().isEmpty ? 'HTTP ${res.statusCode}' : res.body.trim(),
        statusCode: res.statusCode,
      );
    }
    return (jsonDecode(res.body) as Map).cast<String, dynamic>();
  }
}
