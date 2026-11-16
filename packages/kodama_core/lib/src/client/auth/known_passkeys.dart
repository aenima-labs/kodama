import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// A passkey this device has created or signed in with.
///
/// Browsers and the OS never tell an app which passkeys a device holds, so
/// the app remembers the ones it has seen. When it knows more than one, it
/// lets the person pick before the system asks for Face ID or Touch ID.
class KnownPasskey {
  const KnownPasskey({
    required this.credentialId,
    required this.role,
    this.label = '',
    this.presenceSlug = '',
    this.presenceName = '',
    this.listenerName = '',
    this.admin = false,
    this.lastUsed,
  });

  /// The credential id, base64url, as WebAuthn JSON carries it.
  final String credentialId;

  /// `listener` or `donor`: which app the passkey opens.
  final String role;

  /// The name the passkey was saved under, the one the password manager
  /// shows: `Aina Kaarnisto → Kaisa · slush-aina · 16 Nov`. Empty when the
  /// server did not say.
  final String label;

  final String presenceSlug;
  final String presenceName;
  final String listenerName;

  /// An admin passkey opens every presence.
  final bool admin;

  final DateTime? lastUsed;

  /// Who the passkey is for: the label up to its first ` · `, or the same
  /// shape put together from the sign-in.
  String get title {
    final cut = label.indexOf(_sep);
    if (cut > 0) return label.substring(0, cut);
    if (label.isNotEmpty) return label;
    final from = presenceName.isNotEmpty ? presenceName : presenceSlug;
    if (role == 'donor') return '$from (donor)';
    return '$from → ${listenerName.isNotEmpty ? listenerName : 'listener'}';
  }

  /// Where and since when: the rest of the label (presence slug and the day
  /// it was made), or the slug.
  String get detail {
    final cut = label.indexOf(_sep);
    if (cut > 0) return label.substring(cut + _sep.length);
    if (label.isNotEmpty) return '';
    return presenceSlug != presenceName ? presenceSlug : '';
  }

  static const _sep = ' · ';

  KnownPasskey copyWith({String? label, DateTime? lastUsed}) => KnownPasskey(
    credentialId: credentialId,
    role: role,
    label: label ?? this.label,
    presenceSlug: presenceSlug,
    presenceName: presenceName,
    listenerName: listenerName,
    admin: admin,
    lastUsed: lastUsed ?? this.lastUsed,
  );

  Map<String, dynamic> toJson() => {
    'id': credentialId,
    'role': role,
    if (label.isNotEmpty) 'label': label,
    if (presenceSlug.isNotEmpty) 'presence_slug': presenceSlug,
    if (presenceName.isNotEmpty) 'presence_name': presenceName,
    if (listenerName.isNotEmpty) 'listener_name': listenerName,
    if (admin) 'admin': true,
    if (lastUsed != null) 'last_used': lastUsed!.toUtc().toIso8601String(),
  };

  factory KnownPasskey.fromJson(Map<String, dynamic> json) => KnownPasskey(
    credentialId: json['id'] as String? ?? '',
    role: json['role'] as String? ?? '',
    label: json['label'] as String? ?? '',
    presenceSlug: json['presence_slug'] as String? ?? '',
    presenceName: json['presence_name'] as String? ?? '',
    listenerName: json['listener_name'] as String? ?? '',
    admin: json['admin'] as bool? ?? false,
    lastUsed: DateTime.tryParse(json['last_used'] as String? ?? ''),
  );
}

/// The passkeys this device has used, per kodama-api (a credential belongs
/// to the server that enrolled it), in SharedPreferences: localStorage on
/// web, the app's own preferences on iOS and macOS.
class KnownPasskeyStore {
  const KnownPasskeyStore();

  static const prefsKey = 'kodama_known_passkeys';

  /// Plenty for one device; the oldest drop off.
  static const maxPerServer = 12;

  /// This device's passkeys for [server], most recently used first; only
  /// [role]'s when it is given.
  Future<List<KnownPasskey>> list(String server, {String? role}) async {
    final all = await _read();
    final mine = all[_key(server)] ?? const <KnownPasskey>[];
    return [
      for (final p in mine)
        if (role == null || p.role == role) p,
    ];
  }

  /// Records [passkey] as used now. A passkey seen again keeps the label it
  /// was saved with when the new sighting has none.
  Future<void> remember(String server, KnownPasskey passkey) async {
    if (passkey.credentialId.isEmpty) return;
    final all = await _read();
    final key = _key(server);
    final mine = [...?all[key]];
    final i = mine.indexWhere((p) => p.credentialId == passkey.credentialId);
    var next = passkey;
    if (i >= 0) {
      final old = mine.removeAt(i);
      if (next.label.isEmpty) next = next.copyWith(label: old.label);
    }
    mine.insert(0, next);
    all[key] = mine.take(maxPerServer).toList();
    await _write(all);
  }

  Future<void> forget(String server, String credentialId) async {
    final all = await _read();
    final key = _key(server);
    final mine = all[key];
    if (mine == null) return;
    all[key] = [
      for (final p in mine)
        if (p.credentialId != credentialId) p,
    ];
    await _write(all);
  }

  static String _key(String server) => server.replaceFirst(RegExp(r'/+$'), '');

  Future<Map<String, List<KnownPasskey>>> _read() async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(prefsKey);
    if (raw == null || raw.isEmpty) return {};
    try {
      final json = (jsonDecode(raw) as Map).cast<String, dynamic>();
      final out = <String, List<KnownPasskey>>{};
      for (final MapEntry(:key, :value) in json.entries) {
        final list = [
          for (final item in value as List)
            KnownPasskey.fromJson((item as Map).cast<String, dynamic>()),
        ]..removeWhere((p) => p.credentialId.isEmpty);
        list.sort(
          (a, b) =>
              (b.lastUsed ?? DateTime(0)).compareTo(a.lastUsed ?? DateTime(0)),
        );
        out[key] = list;
      }
      return out;
    } on FormatException {
      return {};
    } on TypeError {
      return {};
    }
  }

  Future<void> _write(Map<String, List<KnownPasskey>> all) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(
      prefsKey,
      jsonEncode({
        for (final MapEntry(:key, :value) in all.entries)
          if (value.isNotEmpty) key: [for (final p in value) p.toJson()],
      }),
    );
  }
}
