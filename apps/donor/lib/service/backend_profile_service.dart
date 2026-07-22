import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import '../generated/config.dart';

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

  /// The bearer token to use for requests against this backend, falling back
  /// to the build-time default when none was configured for this profile.
  String get effectiveBearerToken =>
      bearerToken.isNotEmpty ? bearerToken : KodamaConfig.bearerToken;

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

/// Well-known backend ids. The "local" entry is always present and cannot be
/// removed; it defers to mDNS/manual-host discovery exactly as before.
const localBackendId = 'local';

/// Built-in backend catalog, seeded on first run and always merged back in so
/// updates to these presets (e.g. a domain change) reach existing installs.
///
/// The GCP entries ship with their bearer tokens already baked in via
/// [KodamaConfig] (generated from the gitignored `config/secrets.yaml` at
/// build time by `uv run inv donor.config-gen`) — no manual token entry is
/// needed for the default dev/prod backends. The per-backend token override
/// in [BackendProfileStore] still exists for custom backends or to swap in a
/// rotated token without rebuilding the app.
List<BackendProfile> _builtinProfiles() => const [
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

const _profilesKey = 'kodama_backend_profiles';
const _selectedIdKey = 'kodama_backend_selected_id';
const _tokenOverridesKey = 'kodama_backend_token_overrides';

/// Persists the list of backend profiles and the currently-selected one in
/// [SharedPreferences], mirroring the existing host-cache pattern used by
/// `backend_discovery.dart`.
class BackendProfileStore {
  const BackendProfileStore();

  /// All known backend profiles: built-ins first, then any custom ones the
  /// user has added. Built-in presets are always present even if the saved
  /// list predates a preset change. Bearer-token overrides (see [setToken])
  /// are merged in for both built-in and custom profiles — this is how a
  /// developer plugs in the real `donor_token` secret for a hosted backend
  /// like "GCP — dev" without having to duplicate it as a custom entry.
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
    final overrides = await _tokenOverrides();
    return [..._builtinProfiles(), ...custom].map((p) {
      final override = overrides[p.id];
      return override != null ? p.copyWith(bearerToken: override) : p;
    }).toList();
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

  /// The id of the currently-selected backend, defaulting to "local".
  Future<String> selectedId() async {
    final prefs = await SharedPreferences.getInstance();
    return prefs.getString(_selectedIdKey) ?? localBackendId;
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

  /// Set (or clear, with an empty string) the bearer-token override for any
  /// backend by id, built-in or custom. Needed because built-in hosted
  /// backends (e.g. "GCP — dev") ship with no baked-in token — each
  /// developer supplies their own copy of the `kodama-donor-token` secret.
  Future<void> setToken(String id, String token) async {
    final overrides = await _tokenOverrides();
    if (token.isEmpty) {
      overrides.remove(id);
    } else {
      overrides[id] = token;
    }
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_tokenOverridesKey, jsonEncode(overrides));
  }

  Future<Map<String, String>> _tokenOverrides() async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(_tokenOverridesKey);
    if (raw == null) return {};
    try {
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      return decoded.map((k, v) => MapEntry(k, v as String));
    } catch (_) {
      return {};
    }
  }
}
