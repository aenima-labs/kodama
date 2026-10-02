import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'session_lifecycle.dart';

/// True while the app is visible and allowed to capture audio.
///
/// App-scoped rather than owned by a screen: replacing the session route
/// (e.g. the handoff flow) must not drop lifecycle handling while a voice
/// session keeps the mic open underneath.
class AppForegroundNotifier extends Notifier<bool> {
  /// How long [AppLifecycleState.inactive] must last before it counts as
  /// background. Screenshots and Control Center flick through inactive.
  static const inactiveDebounce = Duration(milliseconds: 400);

  AppLifecycleListener? _listener;
  Timer? _debounce;

  @override
  bool build() {
    _listener = AppLifecycleListener(onStateChange: onLifecycleState);
    ref.onDispose(() {
      _debounce?.cancel();
      _listener?.dispose();
    });
    return switch (WidgetsBinding.instance.lifecycleState) {
      null || AppLifecycleState.resumed || AppLifecycleState.inactive => true,
      _ => false,
    };
  }

  @visibleForTesting
  void onLifecycleState(AppLifecycleState lifecycle) {
    switch (sessionLifecycleAction(lifecycle)) {
      case SessionLifecycleAction.debounceInterrupt:
        _debounce?.cancel();
        _debounce = Timer(inactiveDebounce, () => state = false);
      case SessionLifecycleAction.interruptNow:
        _debounce?.cancel();
        state = false;
      case SessionLifecycleAction.resume:
        _debounce?.cancel();
        state = true;
    }
  }
}

final appForegroundProvider = NotifierProvider<AppForegroundNotifier, bool>(
  AppForegroundNotifier.new,
);
