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
