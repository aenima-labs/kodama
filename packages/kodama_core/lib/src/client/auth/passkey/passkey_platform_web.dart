import 'dart:convert';
import 'dart:js_interop';
import 'dart:js_interop_unsafe';

/// WebAuthn Level 3 JSON helpers: the server's options go in as JSON and the
/// credential comes back as JSON, in the shapes go-webauthn reads.
JSObject? get _pkc => globalContext['PublicKeyCredential'] as JSObject?;

bool get passkeysSupported {
  final pkc = _pkc;
  return pkc != null &&
      pkc.has('parseCreationOptionsFromJSON') &&
      pkc.has('parseRequestOptionsFromJSON');
}

JSObject get _credentials =>
    (globalContext['navigator'] as JSObject)['credentials'] as JSObject;

Map<String, dynamic> _toJson(JSObject credential) {
  final json = credential.callMethod<JSAny?>('toJSON'.toJS);
  final text = (globalContext['JSON'] as JSObject)
      .callMethod<JSString>('stringify'.toJS, json)
      .toDart;
  return (jsonDecode(text) as Map).cast<String, dynamic>();
}

JSAny _parse(String method, Map<String, dynamic> options) {
  final pkc = _pkc;
  if (pkc == null || !pkc.has(method)) {
    throw UnsupportedError('This browser has no passkey support.');
  }
  final js = (globalContext['JSON'] as JSObject).callMethod<JSAny>(
    'parse'.toJS,
    jsonEncode(options).toJS,
  );
  return pkc.callMethod<JSAny>(method.toJS, js);
}

Future<Map<String, dynamic>> createPasskey(Map<String, dynamic> options) async {
  final arg = JSObject()
    ..['publicKey'] = _parse('parseCreationOptionsFromJSON', options);
  final cred = await _credentials
      .callMethod<JSPromise<JSObject?>>('create'.toJS, arg)
      .toDart;
  if (cred == null) throw StateError('No passkey was created.');
  return _toJson(cred);
}

Future<Map<String, dynamic>> getPasskey(Map<String, dynamic> options) async {
  final arg = JSObject()
    ..['publicKey'] = _parse('parseRequestOptionsFromJSON', options);
  final cred = await _credentials
      .callMethod<JSPromise<JSObject?>>('get'.toJS, arg)
      .toDart;
  if (cred == null) throw StateError('No passkey was chosen.');
  return _toJson(cred);
}
