import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../../config/kodama_config.dart';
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

/// A named backend a family app can talk to: either the local network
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
  /// ([KodamaConfig.bearerToken], typically `dev-donor-token` or
  /// `dev-listener-token`). Hosted
  /// (fixed) backends must use their own baked token — substituting the
  /// local-dev credential is what made TestFlight 401 against GCP-dev.
  String get effectiveBearerToken {
    if (bearerToken.isNotEmpty) return bearerToken;
    if (kind == BackendKind.fixed) return '';
    return KodamaConfig.current.bearerToken;
  }

  /// Whisper, Ollama, and Piper exist only beside a laptop-stack API.
  /// Hosted houses (GCP dev/prod) must not offer them in model settings.
  bool get offersLocalModels =>
      kind == BackendKind.local || id == localhostBackendId;

  /// Short house label for the lock screen and chooser chips.
  /// Testers still need Here / Dev / Prod.
  String get houseLabel {
    switch (id) {
      case localBackendId:
      case localhostBackendId:
        return 'Here';
      case gcpDevBackendId:
        return 'Dev';
      case gcpProdBackendId:
        return 'Prod';
      default:
        return name;
    }
  }
}

/// Device-token from QR login wins; otherwise the profile's baked token.
String resolvedBearerToken(BackendProfile? profile, String? deviceToken) {
  if (deviceToken != null && deviceToken.isNotEmpty) return deviceToken;
  return profile?.effectiveBearerToken ?? KodamaConfig.current.bearerToken;
}

/// Well-known backend ids. The "local" entry is always present on native
/// and cannot be removed; it defers to mDNS/manual-host discovery exactly
/// as before. Web has no mDNS, so loopback Chrome gets a fixed localhost
/// profile instead, and hosted web gets GCP URLs with no baked tokens.
const localBackendId = 'local';
const localhostBackendId = 'localhost';
const gcpDevBackendId = 'gcp-dev';
const gcpProdBackendId = 'gcp-prod';

/// The id the listener app used before it shared this store: one entry baked
/// at build time. Persisted selections and last-presence maps under it are
/// moved to the build's default backend on first read.
const legacyBuildDefaultBackendId = 'build-default';

/// Resolves which backend this run should talk to.
///
/// [forceBackendId] wins so `<app>.run --hosted` can pin Cloud Run even
/// when SharedPreferences still says "Local network" from a previous
/// `dev.up` session.
String effectiveSelectedBackendId({
  required String forceBackendId,
  required String? persistedId,
  required String fallback,
}) {
  if (forceBackendId.isNotEmpty) return forceBackendId;
  if (persistedId != null && persistedId.isNotEmpty) return persistedId;
  return fallback;
}

/// Live hosted Cloud Run domain (Patient-0 / Terraform env=dev).
/// `api.kodama.house` is reserved for Horizon B and currently has no DNS.
const hostedApiBaseUrl = 'https://dev.api.kodama.house';

List<BackendProfile> _builtinProfiles() {
  if (kIsWeb && isWebHosted) {
    return const [
      BackendProfile(
        id: gcpDevBackendId,
        name: 'GCP — dev',
        kind: BackendKind.fixed,
        baseUrl: hostedApiBaseUrl,
        builtin: true,
      ),
      BackendProfile(
        id: gcpProdBackendId,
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
        baseUrl: 'http://localhost:${KodamaConfig.current.apiPort}',
        bearerToken: KodamaConfig.current.bearerToken,
        builtin: true,
      ),
      BackendProfile(
        id: gcpDevBackendId,
        name: 'GCP — dev',
        kind: BackendKind.fixed,
        baseUrl: hostedApiBaseUrl,
        bearerToken: KodamaConfig.current.gcpDevBearerToken,
        builtin: true,
      ),
      BackendProfile(
        id: gcpProdBackendId,
        name: 'GCP — prod',
        kind: BackendKind.fixed,
        baseUrl: 'https://api.kodama.house',
        bearerToken: KodamaConfig.current.gcpProdBearerToken,
        builtin: true,
      ),
    ];
  }
  return [
    const BackendProfile(
      id: localBackendId,
      name: 'Local network',
      kind: BackendKind.local,
      builtin: true,
    ),
    BackendProfile(
      id: gcpDevBackendId,
      name: 'GCP — dev',
      kind: BackendKind.fixed,
      baseUrl: hostedApiBaseUrl,
      bearerToken: KodamaConfig.current.gcpDevBearerToken,
      builtin: true,
    ),
    BackendProfile(
      id: gcpProdBackendId,
      name: 'GCP — prod',
      kind: BackendKind.fixed,
      baseUrl: 'https://api.kodama.house',
      bearerToken: KodamaConfig.current.gcpProdBearerToken,
      builtin: true,
    ),
  ];
}

/// Last presence woken on a given house. Unlock is gated on this being set —
/// a backend id alone is not enough (and never falls back to `donor-elias`).
class LastPresence {
  final String slug;
  final String displayName;

  const LastPresence({required this.slug, this.displayName = ''});

  /// Name shown on the lock screen: display name if we have one, else slug.
  String get visibleName => displayName.isNotEmpty ? displayName : slug;

  Map<String, dynamic> toJson() => {'slug': slug, 'displayName': displayName};

  /// Accepts the current `{slug, displayName}` object or the legacy bare
  /// slug string from installs that predate this field.
  factory LastPresence.fromJson(dynamic value) {
    if (value is String) {
      return LastPresence(slug: value);
    }
    if (value is Map) {
      final slug = value['slug'] as String? ?? '';
      final name = value['displayName'] as String? ?? '';
      return LastPresence(slug: slug, displayName: name);
    }
    return const LastPresence(slug: '');
  }
}

const _selectedIdKey = 'kodama_backend_selected_id';
const _lastProfileByBackendKey = 'kodama_backend_last_profile';

/// Persists the list of backend profiles and the currently-selected one in
/// [SharedPreferences], mirroring the existing host-cache pattern used by
/// `backend_discovery.dart`.
class BackendProfileStore {
  const BackendProfileStore();

  /// Built-in backend profiles. Custom houses are no longer a thing — leftover
  /// `kodama_backend_profiles` keys in SharedPreferences are ignored.
  Future<List<BackendProfile>> list() async =>
      List<BackendProfile>.of(_builtinProfiles());

  /// The id a fresh install starts on: [KodamaConfig.defaultBackendId]
  /// (local for `<app>.run`, gcp-dev for TestFlight), else the local house.
  static String get _defaultId => KodamaConfig.current.defaultBackendId.isNotEmpty
      ? KodamaConfig.current.defaultBackendId
      : localBackendId;

  /// The id of the currently-selected backend. A persisted choice always
  /// wins unless [KodamaConfig.forceBackendId] is set (`<app>.run --hosted`).
  /// On web the local-network id does not exist, so we fall through to
  /// the first builtin.
  Future<String> selectedId() async {
    final prefs = await SharedPreferences.getInstance();
    await _migrateLegacyIds(prefs);
    return effectiveSelectedBackendId(
      forceBackendId: KodamaConfig.current.forceBackendId,
      persistedId: prefs.getString(_selectedIdKey),
      fallback: _defaultId,
    );
  }

  /// Moves the listener's old `build-default` selection and last-presence
  /// entry onto this build's default backend so existing installs keep their
  /// house and presence instead of dropping back to the chooser.
  Future<void> _migrateLegacyIds(SharedPreferences prefs) async {
    final target = _defaultId;
    if (prefs.getString(_selectedIdKey) == legacyBuildDefaultBackendId) {
      await prefs.setString(_selectedIdKey, target);
    }
    final raw = prefs.getString(_lastProfileByBackendKey);
    if (raw == null || !raw.contains('"$legacyBuildDefaultBackendId"')) return;
    try {
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      final legacy = decoded.remove(legacyBuildDefaultBackendId);
      if (legacy != null) decoded.putIfAbsent(target, () => legacy);
      await prefs.setString(_lastProfileByBackendKey, jsonEncode(decoded));
    } catch (_) {
      // Unreadable legacy map: leave it; _lastPresenceByBackend ignores it.
    }
  }

  /// The currently-selected backend profile (falls back to "Local network"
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

  /// The last presence woken on [backendId], or `null` if none has been
  /// chosen yet. A null result means the chooser must run before unlock —
  /// there is no `donor-elias` fallback.
  Future<LastPresence?> lastPresence(String backendId) async {
    final all = await _lastPresenceByBackend();
    final found = all[backendId];
    if (found == null || found.slug.isEmpty) return null;
    return found;
  }

  /// The last presence-profile slug used with the given backend, if any.
  Future<String?> lastProfileSlug(String backendId) async =>
      (await lastPresence(backendId))?.slug;

  /// Remember [presence] as the last-used presence for [backendId].
  Future<void> setLastPresence(String backendId, LastPresence presence) async {
    final all = await _lastPresenceByBackend();
    all[backendId] = presence;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(
      _lastProfileByBackendKey,
      jsonEncode(all.map((k, v) => MapEntry(k, v.toJson()))),
    );
  }

  /// Remember `slug` as the last-used presence for `backendId`.
  Future<void> setLastProfileSlug(String backendId, String slug) =>
      setLastPresence(backendId, LastPresence(slug: slug));

  Future<Map<String, LastPresence>> _lastPresenceByBackend() async {
    final prefs = await SharedPreferences.getInstance();
    await _migrateLegacyIds(prefs);
    final raw = prefs.getString(_lastProfileByBackendKey);
    if (raw == null) return {};
    try {
      final decoded = jsonDecode(raw) as Map<String, dynamic>;
      final out = <String, LastPresence>{};
      for (final entry in decoded.entries) {
        final parsed = LastPresence.fromJson(entry.value);
        if (parsed.slug.isNotEmpty) out[entry.key] = parsed;
      }
      return out;
    } catch (_) {
      return {};
    }
  }
}
