import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

import 'speech_format.dart';

Future<void> playWav(AudioPlayer player, Uint8List wavBytes) async {
  await player.play(BytesSource(wavBytes, mimeType: speechMimeType(wavBytes)));
}
