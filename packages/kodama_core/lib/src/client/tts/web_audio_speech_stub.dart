import 'dart:typed_data';

bool get webAudioSpeechPreferred => false;

void installWebAudioUnlock({void Function(String message)? onLog}) {}

Future<bool> playWebAudioSpeech(Uint8List audio) async => false;

void stopWebAudioSpeech() {}
