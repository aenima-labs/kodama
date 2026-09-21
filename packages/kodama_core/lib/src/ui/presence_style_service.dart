import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'presence/presence_visual.dart';

const _presenceStyleKey = 'kodama_presence_style';

/// Persists which presence animation the session screen shows, mirroring the
/// pattern used by `BackendProfileStore`.
class PresenceStyleStore {
  const PresenceStyleStore();

  Future<PresenceStyle> load() async {
    final prefs = await SharedPreferences.getInstance();
    return PresenceStyle.fromName(prefs.getString(_presenceStyleKey));
  }

  Future<void> save(PresenceStyle style) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_presenceStyleKey, style.name);
  }
}

/// The selected presence style. Starts at [PresenceStyle.fallback] and is
/// replaced by the persisted choice once [restore] completes, so the first
/// frame never waits on disk.
class PresenceStyleNotifier extends Notifier<PresenceStyle> {
  static const _store = PresenceStyleStore();

  @override
  PresenceStyle build() => PresenceStyle.fallback;

  Future<void> restore() async {
    state = await _store.load();
  }

  Future<void> select(PresenceStyle style) async {
    state = style;
    await _store.save(style);
  }

  /// Steps to the next style, wrapping. Wired to a debug-only double-tap so
  /// styles can be compared mid-conversation.
  Future<void> cycle() {
    final next =
        PresenceStyle.values[(state.index + 1) % PresenceStyle.values.length];
    return select(next);
  }
}

final presenceStyleProvider =
    NotifierProvider<PresenceStyleNotifier, PresenceStyle>(
      PresenceStyleNotifier.new,
    );
