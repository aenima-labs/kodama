import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:wakelock_plus/wakelock_plus.dart';

/// Holds the screen on, or hands it back to the OS idle timer.
typedef ScreenAwakeSetter = Future<void> Function(bool awake);

/// Turns the OS idle timer off and on. Overridden in tests to avoid the
/// plugin.
final screenAwakeProvider = Provider<ScreenAwakeSetter>(
  (ref) =>
      (awake) => WakelockPlus.toggle(enable: awake),
);

/// Keeps the screen awake while a voice conversation can be heard.
///
/// The OS auto-lock only counts touches, and a voice session has none: a
/// long story or reply locks the phone, which backgrounds the app and
/// pauses the session mid-sentence. While [setActive] is on, the guard
/// samples `audible` every [sampleEvery] and holds the screen on until
/// neither side has been heard for [quietAfter]. Then it lets go, and the
/// phone's own auto-lock applies again.
class ConversationAwake {
  ConversationAwake({
    required bool Function() audible,
    required ScreenAwakeSetter apply,
    void Function(String message)? onLog,
    this.quietAfter = defaultQuietAfter,
    this.sampleEvery = const Duration(seconds: 1),
  }) : _audible = audible,
       _apply = apply,
       _onLog = onLog;

  /// iOS's shortest auto-lock, so a quiet session never locks sooner than
  /// the phone would have locked without the guard.
  static const defaultQuietAfter = Duration(seconds: 30);

  final bool Function() _audible;
  final ScreenAwakeSetter _apply;
  final void Function(String message)? _onLog;
  final Duration quietAfter;
  final Duration sampleEvery;

  Timer? _ticker;
  Duration _quietFor = Duration.zero;
  bool _awake = false;

  /// Whether the guard is holding the screen on.
  bool get awake => _awake;

  /// Starts or stops guarding. Starting counts as activity: the user has
  /// just opened the session.
  void setActive(bool active) {
    if (active == (_ticker != null)) return;
    if (active) {
      _ticker = Timer.periodic(sampleEvery, (_) => _sample());
      heard();
    } else {
      _ticker?.cancel();
      _ticker = null;
      _set(false);
    }
  }

  /// Someone spoke; restarts the quiet countdown. Ignored while inactive.
  void heard() {
    if (_ticker == null) return;
    _quietFor = Duration.zero;
    _set(true);
  }

  void dispose() => setActive(false);

  void _sample() {
    if (_audible()) {
      heard();
      return;
    }
    _quietFor += sampleEvery;
    if (_awake && _quietFor >= quietAfter) {
      _onLog?.call(
        'Quiet for ${quietAfter.inSeconds} s — the screen may lock.',
      );
      _set(false);
    }
  }

  void _set(bool awake) {
    if (_awake == awake) return;
    _awake = awake;
    unawaited(
      Future.sync(() => _apply(awake)).catchError((Object e) {
        _onLog?.call('Failed to ${awake ? 'hold' : 'release'} the screen: $e');
      }),
    );
  }
}
