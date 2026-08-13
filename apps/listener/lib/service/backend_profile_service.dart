import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import '../generated/config.dart';

/// A named backend the listener app can talk to.
///
/// Unlike the donor app, the listener has no mDNS/Bonjour discovery — every
/// profile is a fixed API base URL. The built-in default is whatever
/// `uv run inv listener.config-gen [--host=…]` baked into [KodamaConfig].
class BackendProfile {
  final String id;
  final String name;
  final String baseUrl;
  final String bearerToken;

  /// Built-in profiles (build default + GCP dev/prod) cannot be deleted.
  final bool builtin;

  const BackendProfile({
    required this.id,
    required this.name,
    required this.baseUrl,
    this.bearerToken = '',
    this.builtin = false,
  });

  /// The bearer token to use for requests against this backend.
  ///
  /// The build-default and custom profiles fall back to
  /// [KodamaConfig.bearerToken]. GCP builtin entries must use their own
  /// baked token — inheriting the default (a different environment's
  /// credential) is what made hosted backends 401.
  String get effectiveBearerToken {
    if (bearerToken.isNotEmpty) return bearerToken;
    if (builtin && id != buildDefaultBackendId) return '';
    return KodamaConfig.bearerToken;
  }

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'baseUrl': baseUrl,
        'bearerToken': bearerToken,
        'builtin': builtin,
      };

  factory BackendProfile.fromJson(Map<String, dynamic> j) => BackendProfile(
        id: j['id'] as String,
        name: j['name'] as String,
        baseUrl: j['baseUrl'] as String? ?? '',
        bearerToken: j['bearerToken'] as String? ?? '',
        builtin: j['builtin'] as bool? ?? false,
      );
}

/// Id of the backend baked in at build time, which is always present and is
/// what a fresh install starts on. For a TestFlight build this is the
/// GCP-dev Cloud Run domain (see `release-ios.yml`), so the app works
/// without anyone opening the selector.
const buildDefaultBackendId = 'build-default';

/// Built-in backend catalog, seeded on first run and always merged back in so
/// updates to these presets (e.g. a domain change, or a rebuild pointing the
/// default somewhere else) reach existing installs.
///
/// The GCP entries ship with their bearer tokens already baked in via
/// [KodamaConfig] (generated from the gitignored `config/secrets.yaml` at
/// build time by `uv run inv listener.config-gen`) — bearer tokens are never
/// entered or edited in the app itself, only ever supplied at build time.
List<BackendProfile> _builtinProfiles() => const [
      BackendProfile(
        id: buildDefaultBackendId,
        name: 'Build default',
        baseUrl: KodamaConfig.apiUrl,
        bearerToken: KodamaConfig.bearerToken,
        builtin: true,
      ),
      BackendProfile(
        id: 'gcp-dev',
        name: 'GCP — dev',
        baseUrl: 'https://dev.api.kodama.house',
        bearerToken: KodamaConfig.gcpDevBearerToken,
        builtin: true,
      ),
      BackendProfile(
        id: 'gcp-prod',
        name: 'GCP — prod',
        baseUrl: 'https://api.kodama.house',
        bearerToken: KodamaConfig.gcpProdBearerToken,
        builtin: true,
      ),
    ];

const _profilesKey = 'kodama_backend_profiles';
const _selectedIdKey = 'kodama_backend_selected_id';
const _lastProfileByBackendKey = 'kodama_backend_last_profile';

/// Persists the list of backend profiles and the currently-selected one in
/// [SharedPreferences], mirroring the donor app's store of the same name.
class BackendProfileStore {
  const BackendProfileStore();

  /// All known backend profiles: built-ins first, then any custom ones the
  /// user has added. Built-in presets are always regenerated rather than read
  /// back, so a rebuild that moves the default backend is picked up even by an
  /// install that already saved a profile list.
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

  /// The id of the currently-selected backend, defaulting to the build default.
  Future<String> selectedId() async {
    final prefs = await SharedPreferences.getInstance();
    return prefs.getString(_selectedIdKey) ?? buildDefaultBackendId;
  }

  /// The currently-selected backend profile (falls back to the build default
  /// if the saved id no longer exists, e.g. a deleted custom profile).
  Future<BackendProfile> selected() async {
    final id = await selectedId();
    final all = await list();
    return all.firstWhere((p) => p.id == id, orElse: () => all.first);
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
