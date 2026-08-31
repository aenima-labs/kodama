import 'dart:io';
import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

/// audioplayers BytesSource writes to a temp file with no extension, which
/// causes iOS AVPlayer to fail because it cannot determine the audio format
/// from the filename. Write to a named .wav file instead.
Future<void> playWav(AudioPlayer player, Uint8List wavBytes) async {
  final tmpFile = File('${Directory.systemTemp.path}/tts_kodama.wav');
  await tmpFile.writeAsBytes(wavBytes, flush: true);
  await player.play(DeviceFileSource(tmpFile.path));
}
