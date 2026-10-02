import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';

class FakeVoiceRoom implements VoiceRoom {
  FakeVoiceRoom(this.calls, {this.connectGate, this.failMicRelease = false});

  /// Shared across every room a controller creates, in call order.
  final List<String> calls;
  final Completer<void>? connectGate;
  final bool failMicRelease;

  final _events = StreamController<VoiceRoomEvent>.broadcast(sync: true);
  bool capturing = false;
  bool disconnected = false;

  @override
  Stream<VoiceRoomEvent> get events => _events.stream;

  @override
  bool get hasRemoteParticipants => false;

  void emit(VoiceRoomEvent event) => _events.add(event);

  @override
  Future<void> connect(String url, String token) async {
    calls.add('connect $token');
    await connectGate?.future;
  }

  @override
  Future<void> setMicCapturing(bool on) async {
    if (!on && failMicRelease) {
      calls.add('mic off failed');
      throw StateError('mute failed');
    }
    calls.add(on ? 'mic on' : 'mic off');
    capturing = on;
  }

  @override
  Future<void> publish(String topic, Map<String, dynamic> payload) async {
    calls.add('publish ${payload['type']}');
  }

  @override
  Future<void> disconnect() async {
    calls.add('disconnect');
    capturing = false;
    disconnected = true;
    await _events.close();
  }
}

Future<void> settle() async {
  for (var i = 0; i < 20; i++) {
    await Future<void>.delayed(Duration.zero);
  }
}

void main() {
  late List<String> calls;
  late List<FakeVoiceRoom> rooms;
  late List<bool> reconnectFlags;
  late List<VoicePhase> phases;

  VoiceSessionController controller({
    bool foreground = true,
    Completer<void>? connectGate,
    bool failMicRelease = false,
    int maxReconnectAttempts = 3,
    Duration reconnectDelay = Duration.zero,
  }) {
    late VoiceSessionController c;
    c = VoiceSessionController(
      roomFactory: () {
        final room = FakeVoiceRoom(
          calls,
          connectGate: rooms.isEmpty ? connectGate : null,
          failMicRelease: failMicRelease,
        );
        rooms.add(room);
        return room;
      },
      foreground: foreground,
      onChanged: () {
        if (phases.isEmpty || phases.last != c.phase) phases.add(c.phase);
      },
      maxReconnectAttempts: maxReconnectAttempts,
      reconnectDelay: reconnectDelay,
    );
    return c;
  }

  Future<VoiceCredentials> credentials({required bool reconnect}) async {
    reconnectFlags.add(reconnect);
    return VoiceCredentials(
      url: 'wss://test',
      token: 't${reconnectFlags.length}',
    );
  }

  setUp(() {
    calls = [];
    rooms = [];
    reconnectFlags = [];
    phases = [];
  });

  test('connects in the foreground and captures', () async {
    final c = controller();
    await c.start(credentials);
    expect(c.phase, VoicePhase.live);
    expect(c.micCapturing, isTrue);
    expect(calls, ['connect t1', 'mic on']);
  });

  test('pause releases the mic before resume re-opens it', () async {
    final c = controller();
    await c.start(credentials);
    calls.clear();

    c.setForeground(false);
    expect(c.phase, VoicePhase.paused);
    await settle();
    expect(c.micCapturing, isFalse);
    expect(rooms.single.capturing, isFalse);

    c.setForeground(true);
    await settle();
    expect(c.phase, VoicePhase.live);
    expect(c.micCapturing, isTrue);
    expect(calls, [
      'mic off',
      'publish session.pause',
      'publish session.resume',
      'mic on',
    ]);
  });

  test('backgrounding during connect never opens the mic', () async {
    final gate = Completer<void>();
    final c = controller(connectGate: gate);
    final started = c.start(credentials);
    await settle();
    expect(c.phase, VoicePhase.connecting);

    c.setForeground(false);
    gate.complete();
    await started;
    await settle();

    expect(c.phase, VoicePhase.paused);
    expect(c.micCapturing, isFalse);
    expect(calls, ['connect t1', 'publish session.pause']);

    c.setForeground(true);
    await settle();
    expect(c.phase, VoicePhase.live);
    expect(calls.last, 'mic on');
  });

  test('a drop in the background reconnects only on return', () async {
    final c = controller();
    await c.start(credentials);
    c.setForeground(false);
    await settle();
    calls.clear();

    rooms.single.emit(const VoiceRoomDropped('test'));
    await settle();
    expect(rooms, hasLength(1), reason: 'no reconnect while backgrounded');
    expect(rooms.single.disconnected, isTrue);
    expect(c.phase, VoicePhase.paused);
    expect(c.micCapturing, isFalse);

    c.setForeground(true);
    await settle();
    expect(rooms, hasLength(2));
    expect(reconnectFlags, [false, true]);
    expect(c.phase, VoicePhase.live);
    expect(c.micCapturing, isTrue);
    expect(calls, ['disconnect', 'connect t2', 'mic on']);
    expect(
      calls,
      isNot(contains('publish session.resume')),
      reason: 'a fresh backend session is not paused',
    );
  });

  test('agent leaving is handled as a drop', () async {
    final c = controller();
    await c.start(credentials);
    rooms.single.emit(const VoiceParticipantJoined('agent-1234'));
    expect(c.agentPresent, isTrue);

    rooms.single.emit(const VoiceParticipantLeft('agent-1234'));
    await settle();
    expect(rooms, hasLength(2));
    expect(c.phase, VoicePhase.live);
  });

  test('mic loss while live is reflected and re-opened', () async {
    final c = controller();
    await c.start(credentials);
    calls.clear();

    rooms.single.emit(const VoiceMicLost('unpublished'));
    expect(c.micCapturing, isFalse);
    await settle();
    expect(c.micCapturing, isTrue);
    expect(calls, ['mic on']);
  });

  test('a mic that fails to release drops the room', () async {
    final c = controller(failMicRelease: true);
    await c.start(credentials);

    c.setForeground(false);
    await settle();
    expect(rooms.first.disconnected, isTrue);
    expect(rooms, hasLength(1), reason: 'reconnect waits for foreground');
    expect(c.micCapturing, isFalse);
    expect(c.phase, VoicePhase.paused);
  });

  test('stop during a pending reconnect opens nothing', () async {
    final c = controller(reconnectDelay: const Duration(milliseconds: 50));
    await c.start(credentials);

    rooms.single.emit(const VoiceRoomDropped('test'));
    await settle();
    expect(c.phase, VoicePhase.reconnecting);

    await c.stop();
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(rooms, hasLength(1));
    expect(c.phase, VoicePhase.idle);
    expect(c.micCapturing, isFalse);
  });

  test('gives up after too many drops without the agent', () async {
    final c = controller(maxReconnectAttempts: 1);
    await c.start(credentials);

    rooms.last.emit(const VoiceRoomDropped('first'));
    await settle();
    expect(c.phase, VoicePhase.live);

    rooms.last.emit(const VoiceRoomDropped('second'));
    await settle();
    expect(c.phase, VoicePhase.error);
    expect(c.error, isA<VoiceReconnectExhausted>());
    expect(c.micCapturing, isFalse);
    expect(rooms.last.disconnected, isTrue);
  });

  test('never reports live while backgrounded', () async {
    final c = controller();
    await c.start(credentials);
    c.setForeground(false);
    await settle();
    phases.clear();

    rooms.single.emit(const VoiceRoomReconnected());
    rooms.single.emit(const VoiceRoomDropped('test'));
    await settle();
    expect(phases, isNot(contains(VoicePhase.live)));
    expect(c.micCapturing, isFalse);
  });
}
