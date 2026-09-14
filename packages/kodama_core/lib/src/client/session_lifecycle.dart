import 'package:flutter/widgets.dart';

/// What a voice session should do for an [AppLifecycleState] change.
///
/// Locking the phone walks `inactive → hidden → paused` in well under the
/// Control Center debounce. Only [AppLifecycleState.inactive] is delayed;
/// [hidden]/[paused]/[detached] interrupt immediately so the work runs
/// before the UI isolate sleeps (otherwise the LiveKit mic and TTS keep
/// running in the native layer).
enum SessionLifecycleAction {
  debounceInterrupt,
  interruptNow,
  resume,
}

SessionLifecycleAction sessionLifecycleAction(AppLifecycleState state) {
  return switch (state) {
    AppLifecycleState.inactive => SessionLifecycleAction.debounceInterrupt,
    AppLifecycleState.hidden ||
    AppLifecycleState.paused ||
    AppLifecycleState.detached =>
      SessionLifecycleAction.interruptNow,
    AppLifecycleState.resumed => SessionLifecycleAction.resume,
  };
}

/// Whether [connect] should publish the microphone after joining LiveKit.
/// False when the OS interrupted during discovering/connecting so we freeze
/// instead of capturing in the background.
bool shouldPublishMicAfterConnect({required bool pauseWhenLive}) =>
    !pauseWhenLive;
