import 'package:shared_preferences/shared_preferences.dart';
import 'package:uuid/uuid.dart';

import '../generated/config.dart';

const _kListenerIdKey = 'kodama_listener_id';

/// Returns a stable listener UUID for this device.
///
/// Priority:
///   1. KodamaConfig.devListenerId — injected at build time for local dev so
///      that the donor app and listener app share the same identity.
///   2. SharedPreferences — generated on first run and persisted across sessions.
Future<String> getListenerIdentity() async {
  if (KodamaConfig.devListenerId.isNotEmpty) {
    return KodamaConfig.devListenerId;
  }
  final prefs = await SharedPreferences.getInstance();
  final existing = prefs.getString(_kListenerIdKey);
  if (existing != null && existing.isNotEmpty) {
    return existing;
  }
  final newId = const Uuid().v4();
  await prefs.setString(_kListenerIdKey, newId);
  return newId;
}
