import 'dart:async';

import 'session_lifecycle.dart';
import 'voice_room.dart';

/// Where a voice session is, as far as the microphone is concerned.
enum VoicePhase {
  /// No session.
  idle,

  /// First connect of a session in progress.
  connecting,

  /// Room connected, app in the foreground, microphone capturing.
  live,

  /// App in the background: microphone released, room connected or
  /// waiting to reconnect on the next foreground.
  paused,

  /// Replacing a dropped room while in the foreground.
  reconnecting,

  /// Gave up; needs a fresh [VoiceSessionController.start].
  error,
}

class VoiceCredentials {
  const VoiceCredentials({required this.url, required this.token});
  final String url;
  final String token;
}

/// Creates a backend session and returns where to join it. Called for the
/// first connect and again for each reconnect after a drop.
typedef VoiceCredentialsFactory =
    Future<VoiceCredentials> Function({required bool reconnect});

/// [VoiceSessionController.error] after too many drops in a row.
class VoiceReconnectExhausted implements Exception {
  const VoiceReconnectExhausted(this.attempts);
  final int attempts;

  @override
  String toString() => 'Session dropped $attempts times in a row.';
}

/// Owns a voice session's room and microphone for both apps.
///
/// Every input (lifecycle change, connect finishing, drop, mic loss, stop)
/// funnels into one serialized reconcile loop that moves the real room
/// toward a single rule: the microphone captures only while the session is
/// connected and the app is in the foreground. Nothing else opens the mic.
class VoiceSessionController {
  VoiceSessionController({
    required VoiceRoom Function() roomFactory,
    bool foreground = true,
    void Function(String message)? onLog,
    void Function()? onChanged,
    void Function(VoiceRoomEvent event)? onRoomEvent,
    this.maxReconnectAttempts = 3,
    this.reconnectDelay = const Duration(milliseconds: 500),
    this.rejoinTimeout = const Duration(seconds: 60),
  }) : _roomFactory = roomFactory,
       _foreground = foreground,
       _onLog = onLog,
       _onChanged = onChanged,
       _onRoomEvent = onRoomEvent;

  final VoiceRoom Function() _roomFactory;
  final void Function(String message)? _onLog;
  final void Function()? _onChanged;
  final void Function(VoiceRoomEvent event)? _onRoomEvent;
  final int maxReconnectAttempts;
  final Duration reconnectDelay;

  /// How long a full reconnect may take before the room is replaced.
  final Duration rejoinTimeout;

  VoiceCredentialsFactory? _credentials;
  VoiceRoom? _room;
  StreamSubscription<VoiceRoomEvent>? _roomSub;

  VoicePhase _phase = VoicePhase.idle;
  Object? _error;
  bool _foreground;
  bool _wanted = false;
  bool _micOn = false;
  bool _agentPresent = false;
  bool _hasConnected = false;
  bool _dropped = false;
  int _dropAttempts = 0;

  /// Runs while a capturing room replaces its connection (a full reconnect,
  /// after a network change for example). Until it has rejoined, the room
  /// reports every participant as gone, so the agent "leaving" then is not a
  /// drop: leaving the room would end the session the rejoin restores.
  Timer? _rejoin;

  /// Bumped by [start]/[stop] so work from a superseded session is dropped.
  int _epoch = 0;

  Future<void>? _loop;
  bool _dirty = false;

  VoicePhase get phase => _phase;

  /// Whether the microphone is actually capturing right now.
  bool get micCapturing => _micOn;

  bool get foreground => _foreground;

  /// Whether the agent participant is in the current room.
  bool get agentPresent => _agentPresent;

  /// Whether a connected room exists to publish into.
  bool get hasRoom => _room != null;

  /// Why the session is in [VoicePhase.error].
  Object? get error => _error;

  /// Starts a new session, ending any current one first.
  Future<void> start(VoiceCredentialsFactory credentials) async {
    if (_wanted || _room != null) await stop();
    _credentials = credentials;
    _wanted = true;
    _epoch++;
    _hasConnected = false;
    _dropped = false;
    _dropAttempts = 0;
    _error = null;
    _setPhase(VoicePhase.connecting);
    await _reconcile();
  }

  /// Ends the session and releases the room and microphone.
  Future<void> stop() async {
    _wanted = false;
    _epoch++;
    _setPhase(VoicePhase.idle);
    await _reconcile();
  }

  void setForeground(bool foreground) {
    if (_foreground == foreground) return;
    _foreground = foreground;
    _log(foreground ? 'App in foreground.' : 'App in background.');
    _changed();
    if (_wanted) unawaited(_reconcile());
  }

  /// Publishes on the connected room; a no-op while there is none.
  Future<void> publish(String topic, Map<String, dynamic> payload) async {
    final room = _room;
    if (room == null) return;
    await room.publish(topic, payload);
  }

  void _log(String message) => _onLog?.call(message);

  void _changed() => _onChanged?.call();

  void _setPhase(VoicePhase next) {
    if (_phase == next) return;
    _phase = next;
    _changed();
  }

  Future<void> _reconcile() {
    _dirty = true;
    return _loop ??= _runLoop();
  }

  Future<void> _runLoop() async {
    try {
      while (_dirty) {
        _dirty = false;
        try {
          await _step();
        } catch (e) {
          _log('Voice session error: $e');
        }
      }
    } finally {
      _loop = null;
    }
  }

  Future<void> _step() async {
    final epoch = _epoch;

    if (!_wanted) {
      await _teardownRoom();
      _dropped = false;
      _setPhase(VoicePhase.idle);
      return;
    }
    if (_phase == VoicePhase.error) {
      await _teardownRoom();
      return;
    }

    // Left the app during a full reconnect: take a new room on return rather
    // than rely on the SDK republishing a released mic.
    if (_rejoin != null && !_foreground) _dropped = true;

    if (_dropped) {
      _dropped = false;
      await _teardownRoom();
    }

    if (_room == null) {
      if (_hasConnected) {
        if (!_foreground) {
          _log('Room gone while in background — reconnecting on return.');
          _setPhase(VoicePhase.paused);
          return;
        }
        if (_dropAttempts >= maxReconnectAttempts) {
          await _fail(VoiceReconnectExhausted(_dropAttempts));
          return;
        }
        _dropAttempts++;
        _setPhase(VoicePhase.reconnecting);
        _log('Reconnecting (attempt $_dropAttempts)…');
        await Future<void>.delayed(reconnectDelay);
        if (epoch != _epoch) return;
      } else {
        _setPhase(VoicePhase.connecting);
      }
      if (!await _connect(epoch, reconnect: _hasConnected)) return;
    }

    await _applyMic(epoch);
  }

  Future<bool> _connect(int epoch, {required bool reconnect}) async {
    VoiceRoom? room;
    try {
      final credentials = await _credentials!(reconnect: reconnect);
      if (epoch != _epoch) return false;
      room = _roomFactory();
      _roomSub = room.events.listen(_handleRoomEvent);
      await room.connect(credentials.url, credentials.token);
      if (epoch != _epoch) {
        await _disposeRoom(room);
        return false;
      }
      _room = room;
      _hasConnected = true;
      _micOn = false;
      _agentPresent = room.hasRemoteParticipants;
      _log('Connected to room.');
      _changed();
      return true;
    } catch (e) {
      if (room != null) await _disposeRoom(room);
      if (epoch != _epoch) return false;
      _log('Connection error: $e');
      await _fail(e);
      return false;
    }
  }

  /// Moves the connected room's microphone to match [_foreground].
  Future<void> _applyMic(int epoch) async {
    final room = _room!;
    if (shouldPublishMicAfterConnect(foreground: _foreground)) {
      if (_micOn) {
        _setPhase(VoicePhase.live);
        return;
      }
      try {
        if (_phase == VoicePhase.paused) {
          await room.publish('session', {'type': 'session.resume'});
        }
        await room.setMicCapturing(true);
      } catch (e) {
        _log('Failed to open microphone: $e');
        _dropped = true;
        _dirty = true;
        return;
      }
      _micOn = true;
      _changed();
      if (epoch != _epoch) return;
      _log('Microphone capturing.');
      _setPhase(VoicePhase.live);
      return;
    }

    final announcePause = _phase != VoicePhase.paused;
    _setPhase(VoicePhase.paused);
    if (_micOn) {
      _micOn = false;
      _changed();
      try {
        await room.setMicCapturing(false);
        _log('Microphone released.');
      } catch (e) {
        // A mic we could not stop must not outlive the foreground.
        _log('Failed to release microphone: $e — dropping the room.');
        _dropped = true;
        _dirty = true;
        return;
      }
    }
    if (announcePause) {
      try {
        await room.publish('session', {'type': 'session.pause'});
      } catch (e) {
        _log('Failed to publish session.pause: $e');
      }
    }
  }

  Future<void> _fail(Object error) async {
    _error = error;
    _setPhase(VoicePhase.error);
    await _teardownRoom();
  }

  void _handleRoomEvent(VoiceRoomEvent event) {
    switch (event) {
      case VoiceRoomDropped(:final reason):
        _log('Session dropped ($reason).');
        _dropped = true;
        unawaited(_reconcile());
      case VoiceParticipantJoined(:final isAgent):
        if (isAgent) {
          _agentPresent = true;
          _dropAttempts = 0;
          _changed();
        }
      case VoiceRoomReconnecting():
        // A paused room is not kept: it is replaced like any other drop.
        if (_micOn) {
          // Sent again for each attempt; the timeout covers them all.
          _rejoin ??= Timer(rejoinTimeout, () {
            _log('Room did not rejoin in time.');
            _dropped = true;
            unawaited(_reconcile());
          });
          _setPhase(VoicePhase.reconnecting);
        }
      case VoiceParticipantLeft(:final isAgent):
        if (isAgent && _rejoin == null) {
          _agentPresent = false;
          _log('Agent left the room.');
          _dropped = true;
          _changed();
          unawaited(_reconcile());
        }
      case VoiceRoomReconnected():
        final room = _room;
        if (room == null) break;
        if (_rejoin != null) {
          _endRejoin();
          _agentPresent = room.hasRemoteParticipants;
          _changed();
          if (!_agentPresent) {
            _log('Agent gone after reconnecting.');
            _dropped = true;
            unawaited(_reconcile());
            break;
          }
          unawaited(_reconcile());
        }
        final type = _phase == VoicePhase.paused
            ? 'session.pause'
            : 'session.resume';
        unawaited(
          room.publish('session', {'type': type}).catchError((Object e) {
            _log('Failed to publish $type: $e');
          }),
        );
      case VoiceMicLost(:final reason):
        if (_micOn) {
          _log('Microphone lost ($reason).');
          _micOn = false;
          _changed();
          unawaited(_reconcile());
        }
      case VoiceTrackSubscribed() ||
          VoiceDataReceived() ||
          VoiceAgentLevel() ||
          VoiceUserSpeaking():
        break;
    }
    _onRoomEvent?.call(event);
  }

  void _endRejoin() {
    _rejoin?.cancel();
    _rejoin = null;
  }

  Future<void> _teardownRoom() async {
    _endRejoin();
    final room = _room;
    final hadMic = _micOn;
    _room = null;
    _micOn = false;
    _agentPresent = false;
    if (room != null) await _disposeRoom(room);
    if (room != null || hadMic) _changed();
  }

  Future<void> _disposeRoom(VoiceRoom room) async {
    await _roomSub?.cancel();
    _roomSub = null;
    try {
      await room.disconnect();
    } catch (_) {}
  }
}
