import 'dart:convert';

import 'package:http/http.dart' as http;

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
  });

  final String token;
  final String role;
  final String presenceSlug;
  final String presenceName;
  final String listenerName;
  final bool admin;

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

typedef PasskeyCeremony = Future<Map<String, dynamic>> Function(
  Map<String, dynamic> options,
);

class PasskeyException implements Exception {
  PasskeyException(this.message);
  final String message;
  @override
  String toString() => message;
}

/// kodama-api's passkey routes: enroll from an invite code, sign in with
/// any passkey this device holds (the browser or password manager asks).
class PasskeyService {
  PasskeyService({
    required this.baseUrl,
    http.Client? client,
    PasskeyCeremony? create,
    PasskeyCeremony? get,
  }) : _client = client ?? http.Client(),
       _create = create ?? platform.createPasskey,
       _get = get ?? platform.getPasskey;

  final String baseUrl;
  final http.Client _client;
  final PasskeyCeremony _create;
  final PasskeyCeremony _get;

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
    return PasskeySignIn.fromJson(body);
  }

  Future<PasskeySignIn> signIn() async => finishSignIn(await beginSignIn());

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

  Future<PasskeySignIn> finishSignIn(PasskeyLogin login) async {
    final credential = await _get(login.options);
    final body = await _post('/v1/passkeys/login/finish', {
      'ceremony_id': login.ceremonyId,
      'credential': credential,
    });
    return PasskeySignIn.fromJson(body);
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
      );
    }
    return (jsonDecode(res.body) as Map).cast<String, dynamic>();
  }
}
