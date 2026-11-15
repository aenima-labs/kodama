import 'dart:typed_data';

/// ElevenLabs and OpenAI replies are MP3 (`ID3…` or a frame sync). Piper
/// still sends RIFF WAV. The extension and MIME have to match or iOS
/// AVPlayer refuses the file and the reply is silent.
bool isMp3(Uint8List bytes) {
  if (bytes.length >= 3 &&
      bytes[0] == 0x49 &&
      bytes[1] == 0x44 &&
      bytes[2] == 0x33) {
    return true;
  }
  return bytes.length >= 2 && bytes[0] == 0xFF && (bytes[1] & 0xE0) == 0xE0;
}

String speechExtension(Uint8List bytes) => isMp3(bytes) ? 'mp3' : 'wav';

String speechMimeType(Uint8List bytes) =>
    isMp3(bytes) ? 'audio/mpeg' : 'audio/wav';

/// Rough playback length of a clip, for a timeout on waiting for it to end:
/// WAV from its RIFF header, MP3 at the 128 kbps the backend requests from
/// ElevenLabs. Null when the format is not recognised.
Duration? estimatedSpeechDuration(Uint8List bytes) {
  if (isMp3(bytes)) {
    return Duration(microseconds: bytes.length * 8 * 1000000 ~/ 128000);
  }
  if (bytes.length >= 44 &&
      bytes[0] == 0x52 &&
      bytes[1] == 0x49 &&
      bytes[2] == 0x46 &&
      bytes[3] == 0x46) {
    final header = ByteData.sublistView(bytes);
    final byteRate = header.getUint32(28, Endian.little);
    final dataSize = header.getUint32(40, Endian.little);
    if (byteRate == 0) return null;
    return Duration(microseconds: dataSize * 1000000 ~/ byteRate);
  }
  return null;
}
