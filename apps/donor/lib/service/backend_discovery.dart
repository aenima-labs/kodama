import 'backend_discovery_io.dart'
    if (dart.library.html) 'backend_discovery_web.dart'
    if (dart.library.js_interop) 'backend_discovery_web.dart' as impl;
import 'backend_endpoints.dart';

export 'backend_endpoints.dart';

/// Discover the Kodama backend on the local network.
///
/// Native: Bonjour/mDNS, host cache, loopback, then RFC1918 /24 sweeps.
/// Web: only [manualHost] is honoured; otherwise returns null.
Future<BackendEndpoints?> discoverBackend({
  String? manualHost,
  LogSink? onLog,
}) =>
    impl.discoverBackend(manualHost: manualHost, onLog: onLog);

/// Rewrite LAN endpoints that still carry a `.local` hostname to an IPv4
/// address. Needed because Dart's HTTP client lowercases hosts and Apple
/// mDNS then fails the lookup. No-op on web and for already-numeric hosts.
Future<BackendEndpoints?> ensureConnectableEndpoints(
  BackendEndpoints endpoints, {
  LogSink? onLog,
}) =>
    impl.ensureConnectableEndpoints(endpoints, onLog: onLog);

/// Whether a Kodama backend appears to be advertising `_kodama._tcp`.
/// Always false on web.
Future<bool> isLocalBackendAdvertising({Duration timeout = const Duration(seconds: 2)}) =>
    impl.isLocalBackendAdvertising(timeout: timeout);
