import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _listenModeKey = 'kodama_listen_mode';

/// How this device gates the microphone into an utterance.
///
/// Device-local (not a per-presence model setting): auto keeps server-side
/// energy VAD; hold/toggle tell the backend to ignore VAD and treat the
/// session-screen button as the start/end of speech.
enum ListenMode {
  auto,
  hold,
  toggle;

  bool get isManual => this != ListenMode.auto;

  String get wireMode => isManual ? 'manual' : 'auto';

  String get label => switch (this) {
        ListenMode.auto => 'Auto',
        ListenMode.hold => 'Hold',
        ListenMode.toggle => 'Tap',
      };

  static ListenMode fromName(String? name) => switch (name) {
        'hold' => ListenMode.hold,
        'toggle' => ListenMode.toggle,
        _ => ListenMode.auto,
      };
}

/// Persists [ListenMode] in SharedPreferences, mirroring [PresenceStyleStore].
class ListenModeStore {
  const ListenModeStore();

  Future<ListenMode> load() async {
    final prefs = await SharedPreferences.getInstance();
    return ListenMode.fromName(prefs.getString(_listenModeKey));
  }

  Future<void> save(ListenMode mode) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_listenModeKey, mode.name);
  }
}

class ListenModeNotifier extends Notifier<ListenMode> {
  static const _store = ListenModeStore();

  @override
  ListenMode build() => ListenMode.auto;

  Future<void> restore() async {
    state = await _store.load();
  }

  Future<void> select(ListenMode mode) async {
    state = mode;
    await _store.save(mode);
  }
}

final listenModeProvider =
    NotifierProvider<ListenModeNotifier, ListenMode>(ListenModeNotifier.new);
