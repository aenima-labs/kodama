import 'dart:typed_data';

import 'package:flutter/foundation.dart' show ValueNotifier;

/// Never true off the web: native players need no tap.
final ValueNotifier<bool> speechWaitingForTap = ValueNotifier(false);

bool get webAudioSpeechPreferred => false;

void installWebAudioUnlock({void Function(String message)? onLog}) {}

Future<bool> playWebAudioSpeech(
  Uint8List audio, {
  void Function()? onStarted,
  void Function()? onEnded,
}) async => false;

void stopWebAudioSpeech() {}

void setVoiceTrackBlocked(bool blocked) {}
