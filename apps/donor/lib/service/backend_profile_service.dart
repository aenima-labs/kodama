import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../generated/config.dart';
import 'web_runtime.dart';

/// How a [BackendProfile] resolves its API/LiveKit endpoints.
enum BackendKind {
  /// Defer to the existing mDNS/cache/manual-host discovery flow
  /// (see `backend_discovery.dart`). [BackendProfile.baseUrl] is unused.
  local,

  /// Connect directly to a fixed API base URL (e.g. a GCP Cloud Run
  /// deployment). Discovery is skipped entirely.
  fixed,
}

/// A named backend the donor app can talk to: either the local network
/// (auto-discovered) or a fixed hosted URL (e.g. GCP dev/prod).
class BackendProfile {
  final String id;
  final String name;
  final BackendKind kind;
  final String baseUrl;
  final String bearerToken;

  /// Built-in profiles (local network + GCP dev/prod) cannot be deleted.
  final bool builtin;

  const BackendProfile({
    required this.id,
    required this.name,
    required this.kind,
    this.baseUrl = '',
    this.bearerToken = '',
    this.builtin = false,
  });

  /// The bearer token to use for requests against this backend.
  ///
  /// Local-network profiles fall back to the build-time default
  /// ([KodamaConfig.bearerToken], typically `dev-donor-token`). Hosted
  /// (fixed) backends must use their own baked token — substituting the
  /// local-dev credential is what made TestFlight 401 against GCP-dev.
  String get effectiveBearerToken {
    if (bearerToken.isNotEmpty) return bearerToken;
    if (kind == BackendKind.fixed) return '';
    return KodamaConfig.bearerToken;
  }

  BackendProfile copyWith({
    String? name,
    BackendKind? kind,
    String? baseUrl,
    String? bearerToken,
  }) => BackendProfile(
        id: id,
        name: name ?? this.name,
        kind: kind ?? this.kind,
        baseUrl: baseUrl ?? this.baseUrl,
        bearerToken: bearerToken ?? this.bearerToken,
        builtin: builtin,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'kind': kind.name,
        'baseUrl': baseUrl,
        'bearerToken': bearerToken,
        'builtin': builtin,
      };

  factory BackendProfile.fromJson(Map<String, dynamic> j) => BackendProfile(
        id: j['id'] as String,
        name: j['name'] as String,
        kind: BackendKind.values.firstWhere(
          (k) => k.name == j['kind'],
          orElse: () => BackendKind.fixed,
        ),
        baseUrl: j['baseUrl'] as String? ?? '',
        bearerToken: j['bearerToken'] as String? ?? '',
        builtin: j['builtin'] as bool? ?? false,
      );
}

/// Device-token from QR login wins; otherwise the profile's baked token.
String resolvedBearerToken(BackendProfile? profile, String? deviceToken) {
  if (deviceToken != null && deviceToken.isNotEmpty) return deviceToken;
  return profile?.effectiveBearerToken ?? KodamaConfig.bearerToken;
}

/// Well-known backend ids. The "local" entry is always present on native
/// and cannot be removed; it defers to mDNS/manual-host discovery exactly
/// as before. Web has no mDNS, so loopback Chrome gets a fixed localhost
/// profile instead, and hosted web gets GCP URLs with no baked tokens.
const localBackendId = 'local';
const localhostBackendId = 'localhost';

List<BackendProfile> _builtinProfiles() {
  if (kIsWeb && isWebHosted) {
    return const [
      BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        kind: BackendKind.fixed,
        baseUrl: 'https://dev.api.kodama.house',
        builtin: true,
      ),
      BackendProfile(
        id: 'gcp-prod',
        name: 'GCP — prod',
        kind: BackendKind.fixed,
        baseUrl: 'https://api.kodama.house',
        builtin: true,
      ),
    ];
  }
  if (kIsWeb) {
    return [
      BackendProfile(
        id: localhostBackendId,
        name: 'Local API',
        kind: BackendKind.fixed,
        baseUrl: 'http://localhost:${KodamaConfig.apiPort}',
        bearerToken: KodamaConfig.bearerToken,
        builtin: true,
      ),
      const BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        kind: BackendKind.fixed,
        baseUrl: 'https://dev.api.kodama.house',
        bearerToken: KodamaConfig.gcpDevBearerToken,
        builtin: true,
      ),
      const BackendProfile(
        id: 'gcp-prod',
        name: 'GCP — prod',
        kind: BackendKind.fixed,
        baseUrl: 'https://api.kodama.house',
        bearerToken: KodamaConfig.gcpProdBearerToken,
        builtin: true,
      ),
    ];
  }
  return const [
    BackendProfile(
      id: localBackendId,
      name: 'Local network',
      kind: BackendKind.local,
      builtin: true,
    ),
    BackendProfile(
      id: 'gcp-dev',
      name: 'GCP — dev',
      kind: BackendKind.fixed,
      baseUrl: 'https://dev.api.kodama.house',
      bearerToken: KodamaConfig.gcpDevBearerToken,
      builtin: true,
    ),
    BackendProfile(
      id: 'gcp-prod',
      name: 'GCP — prod',
      kind: BackendKind.fixed,
      baseUrl: 'https://api.kodama.house',
      bearerToken: KodamaConfig.gcpProdBearerToken,
      builtin: true,
    ),
  ];
}

const _profilesKey = 'kodama_backend_profiles';
const _selectedIdKey = 'kodama_backend_selected_id';
const _lastProfileByBackendKey = 'kodama_backend_last_profile';

/// Persists the list of backend profiles and the currently-selected one in
/// [SharedPreferences], mirroring the existing host-cache pattern used by
/// `backend_discovery.dart`.
class BackendProfileStore {
  const BackendProfileStore();

  /// All known backend profiles: built-ins first, then any custom ones the
  /// user has added. Built-in presets are always present even if the saved
  /// list predates a preset change.
  Future<List<BackendProfile>> list() async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(_profilesKey);
    final custom = <BackendProfile>[];
    if (raw != null) {
      try {
        final decoded = jsonDecode(raw) as List<dynamic>;
        for (final item in decoded.cast<Map<String, dynamic>>()) {
          final profile = BackendProfile.fromJson(item);
          if (!profile.builtin) custom.add(profile);
        }
      } catch (_) {
        // Corrupt/old data — fall back to just the builtins.
      }
    }
    return [..._builtinProfiles(), ...custom];
  }

  /// Add (or update, by id) a custom backend profile.
  Future<void> upsert(BackendProfile profile) async {
    final all = await list();
    final custom = all.where((p) => !p.builtin && p.id != profile.id).toList()
      ..add(profile);
    await _saveCustom(custom);
  }

  /// Remove a custom backend profile. Built-in profiles cannot be removed.
  Future<void> remove(String id) async {
    final all = await list();
    final custom = all.where((p) => !p.builtin && p.id != id).toList();
    await _saveCustom(custom);
  }

  Future<void> _saveCustom(List<BackendProfile> custom) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(
      _profilesKey,
      jsonEncode(custom.map((p) => p.toJson()).toList()),
    );
  }

  /// The id of the currently-selected backend. Fresh installs use
  /// [KodamaConfig.defaultBackendId] (local for `donor.run`, gcp-dev for
  /// TestFlight); a persisted choice always wins. On web the local-network
  /// id does not exist, so we fall through to the first builtin.
  Future<String> selectedId() async {
    final prefs = await SharedPreferences.getInstance();
    final fallback = KodamaConfig.defaultBackendId.isNotEmpty
        ? KodamaConfig.defaultBackendId
        : localBackendId;
    return prefs.getString(_selectedIdKey) ?? fallback;
  }

  /// The currently-selected backend profile (falls back to "Local network"
  /// if the saved id no longer exists, e.g. a deleted custom profile).
  Future<BackendProfile> selected() async {
    final id = await selectedId();
    final all = await list();
    return all.firstWhere(
      (p) => p.id == id,
      orElse: () => all.first,
    );
  }

  Future<void> setSelectedId(String id) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_selectedIdKey, id);
  }

  /// The last presence-profile slug used with the given backend, if any.
  /// Profiles are fetched live per-backend, so the last-used slug is
  /// remembered per backend id rather than globally.
  Future<String?> lastProfileSlug(String backendId) async {
    final all = await _lastProfileByBackend();
    return all[backendId];
  }

  /// Remember `slug` as the last-used presence profile for `backendId`.
  Future<void> setLastProfileSlug(String backendId, String slug) async {
    final all = await _lastProfileByBackend();
    all[backendId] = slug;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_lastProfileByBackendKey, jsonEncode(all));
  }

  Future<Map<String, String>> _lastProfileByBackend() async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(_lastProfileByBackendKey);
    if (raw == null) return {};
    try {
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      return decoded.map((k, v) => MapEntry(k, v as String));
    } catch (_) {
      return {};
    }
  }
}
