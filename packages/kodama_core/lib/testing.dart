// Fakes for testing code built on the shared session: a LiveKit room that
// needs no WebRTC, a TTS output that needs no audio plugin, and the provider
// overrides that install them. Import from tests only.
import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:kodama_permissions/kodama_permissions.dart';

import 'client.dart';

/// A [VoiceRoom] that records what the app publishes and lets a test push
/// room events and data-channel messages in.
class FakeVoiceRoom implements VoiceRoom {
  /// Every publish as `topic:type:state`, in order.
  final published = <String>[];
  final _events = StreamController<VoiceRoomEvent>.broadcast(sync: true);

  bool connected = false;

  @override
  Stream<VoiceRoomEvent> get events => _events.stream;

  @override
  bool get hasRemoteParticipants => false;

  void emit(VoiceRoomEvent event) => _events.add(event);

  /// Delivers a JSON data-channel message from the agent.
  void emitJson(Map<String, dynamic> json, {String? topic}) =>
      emit(VoiceDataReceived(utf8.encode(jsonEncode(json)), topic));

  @override
  Future<void> connect(String url, String token) async => connected = true;

  @override
  Future<void> setMicCapturing(bool capturing) async {}

  @override
  Future<void> publish(String topic, Map<String, dynamic> payload) async {
    published.add('$topic:${payload['type']}:${payload['state'] ?? ''}');
  }

  @override
  Future<void> disconnect() async {
    connected = false;
    await _events.close();
  }
}

/// A [TtsPlayer] that counts instead of playing.
class FakeTtsPlayer extends TtsPlayer {
  /// Byte length of each reply handed to [play].
  final played = <int>[];
  int stops = 0;

  @override
  Future<void> configureAudioSession({bool force = false}) async {}

  @override
  Future<void> play(Uint8List audio) async => played.add(audio.length);

  @override
  Future<void> playToEnd(Uint8List audio) => play(audio);

  @override
  Future<void> stop() async => stops++;
}

/// Provider overrides that run a [SessionNotifier] against fakes.
List<Override> sessionTestOverrides({
  required FakeVoiceRoom room,
  FakeTtsPlayer? tts,
  MicrophonePermissionStatus microphone = MicrophonePermissionStatus.granted,
}) {
  final player = tts ?? FakeTtsPlayer();
  return [
    voiceRoomFactoryProvider.overrideWithValue(() => room),
    ttsPlayerFactoryProvider.overrideWithValue((onLog) => player),
    microphonePermissionProvider.overrideWithValue(
      MicrophonePermission.fixed(microphone),
    ),
  ];
}

/// Lets queued microtasks and zero-duration timers run, so room events and
/// notifier state changes settle.
Future<void> settleAsync() async {
  for (var i = 0; i < 30; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}
