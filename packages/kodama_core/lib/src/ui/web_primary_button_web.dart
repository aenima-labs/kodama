import 'dart:js_interop';
import 'dart:js_interop_unsafe';

typedef _Release = void Function(int pointerId, String pointerType);

bool _down = false;
bool _installed = false;
final List<_Release> _listeners = <_Release>[];

bool get webPrimaryButtonDown => _down;

void markWebPrimaryButtonDown() {
  _down = true;
}

void ensureWebPrimaryButtonTracker() {
  if (_installed) return;
  _installed = true;
  final window = globalContext['window'] as JSObject;
  for (final type in ['pointerdown', 'pointermove', 'pointerup', 'pointercancel']) {
    window.callMethod<JSAny?>(
      'addEventListener'.toJS,
      type.toJS,
      ((JSObject event) => _onPointer(type, event)).toJS,
      true.toJS,
    );
  }
}

void addWebPrimaryReleaseListener(
  void Function(int pointerId, String pointerType) listener,
) {
  if (!_listeners.contains(listener)) _listeners.add(listener);
}

void removeWebPrimaryReleaseListener(
  void Function(int pointerId, String pointerType) listener,
) {
  _listeners.remove(listener);
}

void _onPointer(String type, JSObject event) {
  final buttons = _int(event, 'buttons');
  final primary = (buttons & 1) != 0;
  if (type == 'pointerdown' || type == 'pointermove') {
    // A move with buttons == 0 is how the browser lies during a hold
    // (coalesced events, a Mac trackpad). Only a real up or cancel ends it.
    if (primary) _down = true;
    return;
  }
  if (type != 'pointerup' && type != 'pointercancel') return;
  _down = primary;
  if (_down) return;
  final pointerId = _int(event, 'pointerId');
  final pointerType = _string(event, 'pointerType');
  for (final listener in List<_Release>.of(_listeners)) {
    listener(pointerId, pointerType);
  }
}

int _int(JSObject object, String name) {
  final value = object[name];
  if (value == null || value.isUndefinedOrNull) return 0;
  return (value as JSNumber).toDartInt;
}

String _string(JSObject object, String name) {
  final value = object[name];
  if (value == null || value.isUndefinedOrNull) return '';
  return (value as JSString).toDart;
}
