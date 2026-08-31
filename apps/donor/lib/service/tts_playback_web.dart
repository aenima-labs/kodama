import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

Future<void> playWav(AudioPlayer player, Uint8List wavBytes) async {
  await player.play(BytesSource(wavBytes, mimeType: 'audio/wav'));
}
