import 'dart:io';
import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

import 'speech_format.dart';

/// File the previous utterance was written to. AVPlayer keeps that path open
/// for the whole reply, so the next reply must not overwrite it — doing so
/// splices the new PCM into the buffer still being read and sounds like
/// crackle or a warped word.
File? _previousTtsFile;

/// audioplayers BytesSource writes to a temp file with no extension, which
/// causes iOS AVPlayer to fail because it cannot determine the audio format
/// from the filename. The suffix has to be the real container (.mp3 or .wav).
Future<void> playWav(AudioPlayer player, Uint8List wavBytes) async {
  final tmpFile = File(
    '${Directory.systemTemp.path}/tts_kodama_${DateTime.now().microsecondsSinceEpoch}.${speechExtension(wavBytes)}',
  );
  await tmpFile.writeAsBytes(wavBytes, flush: true);
  await player.play(DeviceFileSource(tmpFile.path));
  final previous = _previousTtsFile;
  _previousTtsFile = tmpFile;
  if (previous != null) {
    try {
      await previous.delete();
    } catch (_) {}
  }
}
