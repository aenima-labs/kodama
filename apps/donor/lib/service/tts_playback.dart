import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

import 'tts_playback_io.dart'
    if (dart.library.html) 'tts_playback_web.dart'
    if (dart.library.js_interop) 'tts_playback_web.dart'
    as impl;

/// Play a WAV blob. Native writes a named `.wav` tempfile so iOS AVPlayer
/// can sniff the format; web uses [BytesSource] (no `dart:io`).
Future<void> playWav(AudioPlayer player, Uint8List wavBytes) =>
    impl.playWav(player, wavBytes);
