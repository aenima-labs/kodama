// Engine availability is LiveKit's only way to release iOS mic input while a
// track stays published; re-check it on every livekit_client upgrade.
// ignore_for_file: experimental_member_use

import 'dart:async';
import 'dart:convert';

import 'package:livekit_client/livekit_client.dart';

/// Agent worker identity is `agent-` plus the first 8 chars of the session id.
bool isAgentParticipant(String identity) => identity.startsWith('agent-');

/// Something that happened in a [VoiceRoom] after it connected.
sealed class VoiceRoomEvent {
  const VoiceRoomEvent();
}

/// The room connection is gone for good; the session needs a new room.
class VoiceRoomDropped extends VoiceRoomEvent {
  const VoiceRoomDropped(this.reason);
  final String reason;
}

/// The transport is recovering on its own (ICE restart / resume).
class VoiceRoomReconnecting extends VoiceRoomEvent {
  const VoiceRoomReconnecting();
}

/// The transport recovered without a new room.
class VoiceRoomReconnected extends VoiceRoomEvent {
  const VoiceRoomReconnected();
}

class VoiceParticipantJoined extends VoiceRoomEvent {
  const VoiceParticipantJoined(this.identity);
  final String identity;
  bool get isAgent => isAgentParticipant(identity);
}

class VoiceParticipantLeft extends VoiceRoomEvent {
  const VoiceParticipantLeft(this.identity);
  final String identity;
  bool get isAgent => isAgentParticipant(identity);
}

class VoiceTrackSubscribed extends VoiceRoomEvent {
  const VoiceTrackSubscribed(this.identity, this.kind);
  final String identity;
  final String kind;
}

class VoiceDataReceived extends VoiceRoomEvent {
  const VoiceDataReceived(this.data, this.topic);
  final List<int> data;
  final String? topic;
}

/// 0..1 level of the agent among the active speakers, 0 when it is quiet.
class VoiceAgentLevel extends VoiceRoomEvent {
  const VoiceAgentLevel(this.level);
  final double level;
}

/// The local microphone stopped capturing without us asking (the server
/// muted or unpublished it, or the OS ended the track).
class VoiceMicLost extends VoiceRoomEvent {
  const VoiceMicLost(this.reason);
  final String reason;
}

/// The slice of a realtime room a voice session needs. Lets
/// `VoiceSessionController` be tested without WebRTC.
abstract class VoiceRoom {
  Stream<VoiceRoomEvent> get events;

  /// Whether a remote participant was already present when [connect]
  /// returned (the agent can beat our event listener).
  bool get hasRemoteParticipants;

  Future<void> connect(String url, String token);

  /// Starts or fully stops local microphone capture. Stopping must release
  /// the input device so the OS mic indicator turns off.
  Future<void> setMicCapturing(bool capturing);

  Future<void> publish(String topic, Map<String, dynamic> payload);

  Future<void> disconnect();
}

/// [VoiceRoom] over a LiveKit [Room].
class LiveKitVoiceRoom implements VoiceRoom {
  /// Per-call capture options for pause/resume. Stopping the track releases
  /// the input on web; the room default stays non-stopping so any
  /// LiveKit-internal mute stays silent.
  static const _stopOnMute = AudioCaptureOptions(stopAudioCaptureOnMute: true);

  /// On iOS a stopped audio track is only disabled and `inputMixer` keeps the
  /// engine's input running, so the orange dot stays on. Gating input
  /// availability is what actually shuts the engine's input side down.
  /// Output stays available so the room keeps playing and the process is
  /// not suspended mid-session. No-op off Apple platforms.
  static const _inputGatedOff = AudioEngineAvailability(
    isInputAvailable: false,
    isOutputAvailable: true,
  );

  final _events = StreamController<VoiceRoomEvent>.broadcast();
  Room? _room;
  EventsListener<RoomEvent>? _listener;

  /// What we last asked the mic to do, so our own mute/unpublish events are
  /// not reported back as [VoiceMicLost].
  bool _wantCapturing = false;

  @override
  Stream<VoiceRoomEvent> get events => _events.stream;

  @override
  bool get hasRemoteParticipants =>
      _room?.remoteParticipants.isNotEmpty ?? false;

  /// Mute mode is LiveKit engine-wide native state. The audio device module
  /// only exists after WebRTC initializes, so this must run after
  /// [LiveKitClient.initialize] and before [Room.connect]. `inputMixer`
  /// avoids iOS's switch-off/on clicks on mute.
  @override
  Future<void> connect(String url, String token) async {
    await LiveKitClient.initialize();
    await AudioManager.instance.setMicrophoneMuteMode(
      MicrophoneMuteMode.inputMixer,
    );
    // The gate is process-wide and outlives rooms; start every room open.
    await AudioManager.instance.setEngineAvailability(
      AudioEngineAvailability.defaultAvailability,
    );
    final room = Room(
      roomOptions: const RoomOptions(
        defaultAudioCaptureOptions: AudioCaptureOptions(
          stopAudioCaptureOnMute: false,
        ),
      ),
    );
    _room = room;
    _listener = room.createListener();
    _attach(_listener!);
    await room.connect(url, token);
  }

  void _emit(VoiceRoomEvent event) {
    if (!_events.isClosed) _events.add(event);
  }

  void _attach(EventsListener<RoomEvent> listener) {
    listener
      ..on<DataReceivedEvent>((e) => _emit(VoiceDataReceived(e.data, e.topic)))
      ..on<ParticipantConnectedEvent>(
        (e) => _emit(VoiceParticipantJoined(e.participant.identity)),
      )
      ..on<ParticipantDisconnectedEvent>(
        (e) => _emit(VoiceParticipantLeft(e.participant.identity)),
      )
      ..on<TrackSubscribedEvent>(
        (e) => _emit(
          VoiceTrackSubscribed(e.participant.identity, e.track.kind.name),
        ),
      )
      ..on<ActiveSpeakersChangedEvent>((e) {
        var level = 0.0;
        for (final speaker in e.speakers) {
          if (!isAgentParticipant(speaker.identity)) continue;
          level = speaker.audioLevel.toDouble().clamp(0.0, 1.0);
          break;
        }
        _emit(VoiceAgentLevel(level));
      })
      ..on<RoomReconnectingEvent>((_) => _emit(const VoiceRoomReconnecting()))
      ..on<RoomReconnectedEvent>((_) => _emit(const VoiceRoomReconnected()))
      ..on<RoomDisconnectedEvent>(
        (e) => _emit(VoiceRoomDropped('room disconnected (${e.reason})')),
      )
      ..on<TrackMutedEvent>((e) {
        if (!_wantCapturing || e.participant is! LocalParticipant) return;
        if (e.publication.source != TrackSource.microphone) return;
        _emit(const VoiceMicLost('microphone muted'));
      })
      ..on<LocalTrackUnpublishedEvent>((e) {
        if (!_wantCapturing) return;
        if (e.publication.source != TrackSource.microphone) return;
        _emit(const VoiceMicLost('microphone unpublished'));
      });
  }

  @override
  Future<void> setMicCapturing(bool capturing) async {
    final participant = _room?.localParticipant;
    if (participant == null) {
      if (capturing) throw StateError('No room to capture into.');
      return;
    }
    _wantCapturing = capturing;
    if (capturing) {
      await AudioManager.instance.setEngineAvailability(
        AudioEngineAvailability.defaultAvailability,
      );
      await participant.setMicrophoneEnabled(
        true,
        audioCaptureOptions: _stopOnMute,
      );
    } else {
      await AudioManager.instance.setEngineAvailability(_inputGatedOff);
      await participant.setMicrophoneEnabled(
        false,
        audioCaptureOptions: _stopOnMute,
      );
    }
  }

  @override
  Future<void> publish(String topic, Map<String, dynamic> payload) async {
    final participant = _room?.localParticipant;
    if (participant == null) return;
    await participant.publishData(
      utf8.encode(jsonEncode(payload)),
      reliable: true,
      topic: topic,
    );
  }

  @override
  Future<void> disconnect() async {
    _wantCapturing = false;
    final room = _room;
    _room = null;
    await _listener?.dispose();
    _listener = null;
    if (room != null) {
      try {
        await room.localParticipant?.setMicrophoneEnabled(
          false,
          audioCaptureOptions: _stopOnMute,
        );
      } catch (_) {}
      try {
        await room.disconnect();
      } catch (_) {}
      try {
        await room.dispose();
      } catch (_) {}
      try {
        await AudioManager.instance.setEngineAvailability(
          AudioEngineAvailability.defaultAvailability,
        );
      } catch (_) {}
    }
    await _events.close();
  }
}
