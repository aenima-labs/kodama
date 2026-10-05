import 'package:flutter_riverpod/flutter_riverpod.dart';

/// Which family app a build is. Decides token role, link scheme and web host.
enum KodamaRole {
  donor('donor', 'kodama-donor', 'donor.kodama.house', 'dev.donor.kodama.house'),
  listener(
    'listener',
    'kodama-listener',
    'listener.kodama.house',
    'dev.listener.kodama.house',
  );

  const KodamaRole(
    this.wire,
    this.linkScheme,
    this.webHost,
    this.webDevHost,
  );

  /// Role string the API expects and returns (`donor`, `listener`).
  final String wire;

  /// Custom URL scheme the native app registers for pairing links.
  final String linkScheme;

  /// Production web origin host.
  final String webHost;

  /// Dev web origin host.
  final String webDevHost;
}

/// Build-time configuration baked into each app by
/// `uv run inv donor.config-gen` / `listener.config-gen`.
///
/// Each app's gitignored `lib/generated/config.dart` exports one
/// `const kodamaConfig = KodamaConfig(...)` and installs it from `main()`.
/// Shared code in this package reads [KodamaConfig.current], so it never
/// imports a per-app file.
class KodamaConfig {
  const KodamaConfig({
    this.role = KodamaRole.donor,
    this.apiPort = 8080,
    this.livekitPort = 7880,
    this.useTls = false,
    this.bearerToken = '',
    this.devListenerId = '',
    this.manualHostOverride = '',
    this.defaultBackendId = '',
    this.forceBackendId = '',
    this.gcpDevBearerToken = '',
    this.gcpProdBearerToken = '',
  });

  final KodamaRole role;
  final int apiPort;
  final int livekitPort;

  /// https/wss instead of http/ws for [manualHostOverride] domains.
  final bool useTls;

  /// Token for the local-network and loopback backends.
  final String bearerToken;

  /// Fixed listener identity for local dev so donor and listener share one id.
  final String devListenerId;

  /// Skips mDNS discovery and talks to this host.
  final String manualHostOverride;

  /// Backend a fresh install starts on (`local`, `gcp-dev`, `gcp-prod`).
  final String defaultBackendId;

  /// When set, pins that backend even if SharedPreferences remembers another.
  final String forceBackendId;

  final String gcpDevBearerToken;
  final String gcpProdBearerToken;

  static KodamaConfig _current = const KodamaConfig();

  /// The installed config. Defaults to an empty [KodamaConfig] so package
  /// tests run without a generated file; apps must call [install] first.
  static KodamaConfig get current => _current;

  static void install(KodamaConfig config) => _current = config;
}

/// Riverpod handle for [KodamaConfig.current]. Override it in tests.
final kodamaConfigProvider = Provider<KodamaConfig>(
  (ref) => KodamaConfig.current,
);
