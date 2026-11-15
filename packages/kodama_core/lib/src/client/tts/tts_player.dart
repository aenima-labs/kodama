import 'dart:async';
import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

import 'speech_format.dart';
import 'tts_playback.dart';
import 'web_audio_speech.dart';

/// Plays assembled TTS audio and survives a wedged platform player.
///
/// The [AudioPlayer] is created on first use so constructing a session (and
/// every widget test around one) never touches the platform channel. On
/// WebKit (Safari, every iOS browser) speech goes through Web Audio instead;
/// see web_audio_speech.dart.
class TtsPlayer {
  TtsPlayer({void Function(String message)? onLog}) : _onLog = onLog {
    installWebAudioUnlock(onLog: onLog);
  }

  final void Function(String message)? _onLog;

  /// The player whose clip the shared Web Audio context last played. A
  /// session's player is disposed without waiting, so an old one must not
  /// stop the next session's greeting.
  static TtsPlayer? _webAudioOwner;

  AudioPlayer? _player;
  bool _audioContextSet = false;

  AudioPlayer get _active => _player ??= AudioPlayer();

  /// PlayAndRecord keeps the microphone live while TTS plays through the
  /// speaker; `defaultToSpeaker` routes to the loudspeaker, not the earpiece.
  Future<void> configureAudioSession({bool force = false}) async {
    if (_audioContextSet && !force) return;
    _audioContextSet = true;
    await AudioPlayer.global.setAudioContext(
      AudioContext(
        iOS: AudioContextIOS(
          category: AVAudioSessionCategory.playAndRecord,
          options: {
            AVAudioSessionOptions.defaultToSpeaker,
            AVAudioSessionOptions.allowBluetooth,
          },
        ),
        android: const AudioContextAndroid(
          isSpeakerphoneOn: false,
          stayAwake: true,
          contentType: AndroidContentType.speech,
          usageType: AndroidUsageType.media,
          audioFocus: AndroidAudioFocus.gain,
        ),
      ),
    );
  }

  /// Plays [audio]. On failure the audio session is reconfigured and the
  /// player recreated once before giving up.
  Future<void> play(Uint8List audio) async {
    if (webAudioSpeechPreferred) {
      _webAudioOwner = this;
      if (await playWebAudioSpeech(audio)) return;
    }
    try {
      await playWav(_active, audio);
    } catch (e) {
      _onLog?.call('TTS playback error: $e — recreating player.');
      await configureAudioSession(force: true);
      await _recreate();
      try {
        await playWav(_active, audio);
      } catch (e2) {
        _onLog?.call('TTS playback error after recreate: $e2');
      }
    }
  }

  /// Plays [audio] and completes when it has finished, so [TtsQueue] can
  /// start the next clip. A completion event that never comes (a stopped or
  /// wedged player) is cut off a little after the clip's estimated length.
  Future<void> playToEnd(Uint8List audio) async {
    final estimate = estimatedSpeechDuration(audio);
    final limit = estimate == null
        ? const Duration(seconds: 60)
        : estimate + const Duration(seconds: 3);
    final completed = _active.onPlayerComplete.first;
    await play(audio);
    try {
      await completed.timeout(limit);
    } on TimeoutException {
      _onLog?.call('TTS clip did not report completion — continuing.');
    }
  }

  /// Stops any in-progress playback. Safe when nothing is playing.
  Future<void> stop() async {
    if (identical(_webAudioOwner, this)) stopWebAudioSpeech();
    final player = _player;
    if (player == null) return;
    try {
      await player.stop();
    } catch (e) {
      _onLog?.call('Error stopping TTS playback: $e');
    }
  }

  Future<void> _recreate() async {
    try {
      await _player?.dispose();
    } catch (_) {}
    _player = AudioPlayer();
  }

  Future<void> dispose() async {
    if (identical(_webAudioOwner, this)) {
      stopWebAudioSpeech();
      _webAudioOwner = null;
    }
    final player = _player;
    _player = null;
    if (player == null) return;
    try {
      await player.dispose();
    } catch (_) {}
  }
}
