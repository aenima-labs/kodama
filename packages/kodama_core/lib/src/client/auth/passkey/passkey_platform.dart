export 'passkey_platform_stub.dart'
    if (dart.library.js_interop) 'passkey_platform_web.dart'
    if (dart.library.io) 'passkey_platform_io.dart';
