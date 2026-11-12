import 'dart:async';
import 'dart:typed_data';

import 'package:audioplayers/audioplayers.dart';

import 'clip_queue.dart';
import 'tts_playback.dart';

/// Plays assembled TTS audio and survives a wedged platform player.
///
/// The [AudioPlayer] is created on first use so constructing a session (and
/// every widget test around one) never touches the platform channel.
class TtsPlayer {
  TtsPlayer({void Function(String message)? onLog}) : _onLog = onLog;

  final void Function(String message)? _onLog;

  AudioPlayer? _player;
  bool _audioContextSet = false;

  AudioPlayer get _active => _player ??= AudioPlayer();

  late final ClipQueue _clips = ClipQueue(_playToEnd);

  /// Longest wait for a clip whose end the platform player never reports.
  static const _unknownClipLimit = Duration(seconds: 30);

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

  /// Plays [audio] after any clip still playing or waiting.
  Future<void> play(Uint8List audio) => _clips.add(audio);

  Future<void> _playToEnd(Uint8List audio, Future<void> stopped) async {
    final finished = _active.onPlayerComplete.first;
    await _start(audio);
    final length = wavDuration(audio);
    await Future.any<void>([
      finished,
      stopped,
      Future<void>.delayed(
        length == null
            ? _unknownClipLimit
            : length + const Duration(seconds: 2),
      ),
    ]);
  }

  /// Starts [audio]. On failure the audio session is reconfigured and the
  /// player recreated once before giving up.
  Future<void> _start(Uint8List audio) async {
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

  /// Stops any in-progress playback and drops queued clips. Safe when
  /// nothing is playing.
  Future<void> stop() async {
    _clips.stop();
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
    final player = _player;
    _player = null;
    if (player == null) return;
    try {
      await player.dispose();
    } catch (_) {}
  }
}
