import 'dart:typed_data';

import 'package:flutter/foundation.dart' show ValueListenable;

import 'web_audio_speech_stub.dart'
    if (dart.library.html) 'web_audio_speech_web.dart'
    if (dart.library.js_interop) 'web_audio_speech_web.dart'
    as impl;

/// The guide's speech through one shared Web Audio context, for WebKit.
///
/// Safari (and every browser on iOS, which are all WebKit) lets an `<audio>`
/// element make sound only when its `play()` runs inside a tap. Replies
/// arrive seconds after the hold on the tree, and a long press never counts
/// as a tap there, so `audioplayers`' fresh element per clip is always
/// blocked ("NotAllowedError"). A Web Audio context, once a tap has started
/// it, can be resumed and played later without one. So on WebKit one context
/// is unlocked by the first tap anywhere on the page, every reply plays
/// through it, and a reply that arrives before any tap waits for the next
/// one. Chrome keeps `audioplayers`: its policy lets the hold unlock sound.

/// True where speech must go through Web Audio (WebKit browsers).
bool get webAudioSpeechPreferred => impl.webAudioSpeechPreferred;

/// True while a reply is held until the next tap (WebKit only). Hands-free
/// listening and the hold that unlocks the presence never tap, so without a
/// visible prompt the guide stays silent: rehearsal, 16 Nov 2026, on an
/// iPhone in Safari. Show the listener something to tap while it is true.
ValueListenable<bool> get speechWaitingForTap => impl.speechWaitingForTap;

/// Listens for taps that unlock the shared context. Call it at startup so a
/// tap before the first session counts. No-op off WebKit. [onLog] receives
/// unlock and waiting messages.
void installWebAudioUnlock({void Function(String message)? onLog}) =>
    impl.installWebAudioUnlock(onLog: onLog);

/// Plays one clip (MP3 or WAV), replacing the one playing. Returns false
/// when the caller should play it another way. When it returns true,
/// [onStarted] runs once the clip starts to sound (after a tap, if it had to
/// wait for one) and [onEnded] exactly once when it finishes, is stopped or
/// replaced, or cannot be decoded.
Future<bool> playWebAudioSpeech(
  Uint8List audio, {
  void Function()? onStarted,
  void Function()? onEnded,
}) => impl.playWebAudioSpeech(audio, onStarted: onStarted, onEnded: onEnded);

/// Stops the clip playing and drops one waiting for a tap.
void stopWebAudioSpeech() => impl.stopWebAudioSpeech();

/// Whether the browser refused to start the agent's voice track, the audio
/// track Kodama speaks on (Gemini Live, and the cascade with voice.audio:
/// track). WebKit starts an `<audio>` element only from a tap, as with clips.
/// While blocked, the "tap to hear" cue shows and the next tap anywhere
/// starts the track. No-op off the web.
void setVoiceTrackBlocked(bool blocked) => impl.setVoiceTrackBlocked(blocked);
