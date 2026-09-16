import 'package:kodama_core/client.dart' as core;

import '../generated/config.dart';

/// Stable device UUID. Forwards to `kodama_core` with this app's
/// build-time [KodamaConfig.devListenerId] so donor and listener share
/// one identity in local dev.
Future<String> getListenerIdentity() =>
    core.getListenerIdentity(devListenerId: KodamaConfig.devListenerId);
