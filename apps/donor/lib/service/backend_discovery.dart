import 'backend_discovery_io.dart'
    if (dart.library.html) 'backend_discovery_web.dart'
    if (dart.library.js_interop) 'backend_discovery_web.dart' as impl;
import 'backend_endpoints.dart';

export 'backend_endpoints.dart';

/// Discover the Kodama backend on the local network.
///
/// Native: Bonjour/mDNS, host cache, then a /24 subnet sweep.
/// Web: only [manualHost] is honoured; otherwise returns null.
Future<BackendEndpoints?> discoverBackend({
  String? manualHost,
  LogSink? onLog,
}) =>
    impl.discoverBackend(manualHost: manualHost, onLog: onLog);

/// Whether a Kodama backend appears to be advertising `_kodama._tcp`.
/// Always false on web.
Future<bool> isLocalBackendAdvertising({Duration timeout = const Duration(seconds: 2)}) =>
    impl.isLocalBackendAdvertising(timeout: timeout);
