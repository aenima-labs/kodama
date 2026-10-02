import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'paper_theme.dart';

const _paperModeKey = 'kodama_paper_mode';

/// Persists the light / dark / system paper choice, mirroring
/// [PresenceStyleStore].
class PaperModeStore {
  const PaperModeStore();

  Future<PaperMode> load() async {
    final prefs = await SharedPreferences.getInstance();
    return PaperMode.fromName(prefs.getString(_paperModeKey));
  }

  Future<void> save(PaperMode mode) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_paperModeKey, mode.name);
  }
}

/// The selected paper. Starts at [PaperMode.fallback] (system) and is
/// replaced by the persisted choice once [restore] completes.
class PaperModeNotifier extends Notifier<PaperMode> {
  static const _store = PaperModeStore();

  @override
  PaperMode build() => PaperMode.fallback;

  Future<void> restore() async {
    state = await _store.load();
  }

  Future<void> select(PaperMode mode) async {
    state = mode;
    await _store.save(mode);
  }
}

final paperModeProvider = NotifierProvider<PaperModeNotifier, PaperMode>(
  PaperModeNotifier.new,
);
