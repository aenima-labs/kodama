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

  /// Device field on `listen.mode`. Hold and tap both use wire mode
  /// `manual`; this is how the session tells them apart.
  String get deviceMode => switch (this) {
    ListenMode.auto => 'auto',
    ListenMode.hold => 'hold',
    ListenMode.toggle => 'tap',
  };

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

/// JSON body for a `listen.mode` data-channel packet. `tts: queue` tells the
/// agent this client plays `tts.audio` clips one after another (`TtsQueue`),
/// so it may send fillers and speak a reply sentence by sentence.
Map<String, String> listenModeWireMessage(ListenMode mode) => {
  'type': 'listen.mode',
  'mode': mode.wireMode,
  'device': mode.deviceMode,
  'tts': 'queue',
};

/// Maps a `settings.apply` pair onto [ListenMode]. Unknown settings and
/// values return null so the caller leaves the current mode alone.
ListenMode? listenModeFromSettingsApply({String? setting, String? value}) {
  if (setting != 'listen_mode') return null;
  return switch (value) {
    'auto' => ListenMode.auto,
    'hold' => ListenMode.hold,
    'tap' => ListenMode.toggle,
    _ => null,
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

final listenModeProvider = NotifierProvider<ListenModeNotifier, ListenMode>(
  ListenModeNotifier.new,
);
