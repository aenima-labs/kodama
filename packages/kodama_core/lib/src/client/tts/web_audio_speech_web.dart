import 'dart:async';
import 'dart:js_interop';
import 'dart:js_interop_unsafe';
import 'dart:typed_data';

import 'package:flutter/foundation.dart' show ValueNotifier;

JSObject? _context;
JSObject? _source;
Uint8List? _waiting;

/// Callbacks of the clip waiting or playing; [_finish] runs onEnded once.
void Function()? _started;
void Function()? _ended;
int _generation = 0;
bool _installed = false;
bool? _preferred;
void Function(String message)? _log;

/// True while a clip is held until the next tap, so the app can say so.
final ValueNotifier<bool> speechWaitingForTap = ValueNotifier(false);

void _setWaiting(Uint8List? audio) {
  _waiting = audio;
  _showCue();
}

/// True while the agent's voice track waits for a tap to start.
bool _voiceTrackBlocked = false;
bool _voiceTrackListening = false;

void _showCue() {
  speechWaitingForTap.value = _waiting != null || _voiceTrackBlocked;
}

void setVoiceTrackBlocked(bool blocked) {
  if (blocked == _voiceTrackBlocked) return;
  _voiceTrackBlocked = blocked;
  _showCue();
  if (!blocked) return;
  _log?.call('Agent voice track waits for a tap.');
  if (_voiceTrackListening) return;
  _voiceTrackListening = true;
  // Capture phase, as for the Web Audio unlock. LiveKit's own
  // room.startAudio() reports success only once its separate AudioContext
  // runs, which WebKit may keep suspended, so the track's elements are
  // played here.
  for (final type in ['click', 'touchend', 'keydown']) {
    globalContext.callMethod<JSAny?>(
      'addEventListener'.toJS,
      type.toJS,
      ((JSAny? _) => _playVoiceTrack(type)).toJS,
      true.toJS,
    );
  }
}

/// Runs inside the browser's event dispatch, which is what lets play()
/// count as started by the user.
void _playVoiceTrack(String event) {
  if (!_voiceTrackBlocked) return;
  final document = globalContext['document'];
  if (document == null || document.isUndefinedOrNull) return;
  final elements = (document as JSObject).callMethod<JSObject>(
    'querySelectorAll'.toJS,
    'audio[id^="livekit_audio_"]'.toJS,
  );
  final count = (elements['length'] as JSNumber).toDartInt;
  for (var i = 0; i < count; i++) {
    final element = elements.callMethod<JSObject>('item'.toJS, i.toJS);
    try {
      element.callMethod<JSPromise<JSAny?>>('play'.toJS).toDart.then((_) {
        if (!_voiceTrackBlocked) return;
        _voiceTrackBlocked = false;
        _showCue();
        _log?.call('Agent voice track started by $event.');
      }, onError: (_) {});
    } catch (_) {}
  }
}

bool get webAudioSpeechPreferred => _preferred ??= _isWebKit();

/// Safari and every iOS browser report Apple as the vendor; Chrome, Edge and
/// the automated Chromium "phone" (which only borrows Safari's user agent)
/// report Google.
bool _isWebKit() {
  final navigator = globalContext['navigator'];
  if (navigator == null || navigator.isUndefinedOrNull) return false;
  final vendor = (navigator as JSObject)['vendor'];
  if (vendor == null || vendor.isUndefinedOrNull) return false;
  return (vendor as JSString).toDart == 'Apple Computer, Inc.' &&
      _constructor() != null;
}

JSFunction? _constructor() {
  for (final name in ['AudioContext', 'webkitAudioContext']) {
    final ctor = globalContext[name];
    if (ctor != null && !ctor.isUndefinedOrNull) return ctor as JSFunction;
  }
  return null;
}

JSObject? _ensureContext() {
  final existing = _context;
  if (existing != null) return existing;
  final ctor = _constructor();
  if (ctor == null) return null;
  try {
    return _context = ctor.callAsConstructor<JSObject>();
  } catch (_) {
    return null;
  }
}

String _state(JSObject context) {
  final state = context['state'];
  if (state == null || state.isUndefinedOrNull) return '';
  return (state as JSString).toDart;
}

void installWebAudioUnlock({void Function(String message)? onLog}) {
  if (onLog != null) _log = onLog;
  if (_installed || !webAudioSpeechPreferred) return;
  _installed = true;
  // Capture phase, so Flutter's own handlers cannot stop it. Only a tap
  // (click / touchend of a short touch) or a key unlocks on WebKit; the
  // others are tried because they cost nothing.
  for (final type in ['click', 'touchend', 'pointerup', 'keydown']) {
    globalContext.callMethod<JSAny?>(
      'addEventListener'.toJS,
      type.toJS,
      ((JSAny? _) => _unlock(type)).toJS,
      true.toJS,
    );
  }
}

/// Runs inside the browser's event dispatch, which is what lets resume()
/// count as started by the user.
void _unlock(String event) {
  final context = _ensureContext();
  if (context == null) return;
  if (_state(context) == 'running') {
    _playWaiting();
    return;
  }
  try {
    final resumed = context.callMethod<JSPromise<JSAny?>>('resume'.toJS);
    _playSilence(context);
    resumed.toDart.then((_) {
      if (_state(context) != 'running') return;
      _log?.call('Speech audio unlocked by $event.');
      _playWaiting();
    }, onError: (_) {});
  } catch (_) {}
}

void _playSilence(JSObject context) {
  final buffer = context.callMethod<JSObject>(
    'createBuffer'.toJS,
    1.toJS,
    1.toJS,
    22050.toJS,
  );
  final source = context.callMethod<JSObject>('createBufferSource'.toJS);
  source['buffer'] = buffer;
  source.callMethod<JSAny?>('connect'.toJS, context['destination']);
  source.callMethod<JSAny?>('start'.toJS, 0.toJS);
}

void _playWaiting() {
  final audio = _waiting;
  if (audio == null) return;
  _setWaiting(null);
  // Hand the waiting clip's callbacks to its replay instead of finishing it.
  final started = _started;
  final ended = _ended;
  _started = null;
  _ended = null;
  unawaited(playWebAudioSpeech(audio, onStarted: started, onEnded: ended));
}

void _finish() {
  final ended = _ended;
  _started = null;
  _ended = null;
  ended?.call();
}

Future<bool> playWebAudioSpeech(
  Uint8List audio, {
  void Function()? onStarted,
  void Function()? onEnded,
}) async {
  if (!webAudioSpeechPreferred) return false;
  final context = _ensureContext();
  if (context == null) return false;
  stopWebAudioSpeech();
  _started = onStarted;
  _ended = onEnded;
  final generation = _generation;
  if (_state(context) != 'running') {
    // A context a tap has started once resumes without another tap.
    try {
      await context
          .callMethod<JSPromise<JSAny?>>('resume'.toJS)
          .toDart
          .timeout(const Duration(milliseconds: 600));
    } catch (_) {}
  }
  if (generation != _generation) return true;
  if (_state(context) != 'running') {
    _setWaiting(audio);
    _log?.call(
      'Speech is waiting for a tap: Safari plays sound only after one.',
    );
    return true;
  }
  final JSObject buffer;
  try {
    buffer = await context
        .callMethod<JSPromise<JSObject>>(
          'decodeAudioData'.toJS,
          Uint8List.fromList(audio).buffer.toJS,
        )
        .toDart;
  } catch (e) {
    _log?.call('Could not decode speech audio: $e');
    if (generation == _generation) _finish();
    return true;
  }
  if (generation != _generation) return true;
  final source = context.callMethod<JSObject>('createBufferSource'.toJS);
  source['buffer'] = buffer;
  source.callMethod<JSAny?>('connect'.toJS, context['destination']);
  source['onended'] = ((JSAny? _) {
    if (identical(_source, source)) {
      _source = null;
      _finish();
    }
  }).toJS;
  source.callMethod<JSAny?>('start'.toJS, 0.toJS);
  _source = source;
  final started = _started;
  _started = null;
  started?.call();
  return true;
}

void stopWebAudioSpeech() {
  _generation++;
  _setWaiting(null);
  _finish();
  final source = _source;
  _source = null;
  if (source == null) return;
  try {
    source.callMethod<JSAny?>('stop'.toJS);
  } catch (_) {}
}
