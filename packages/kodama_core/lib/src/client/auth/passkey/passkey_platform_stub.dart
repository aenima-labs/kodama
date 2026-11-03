/// Neither web nor dart:io: no passkeys.
bool get passkeysSupported => false;

Future<Map<String, dynamic>> createPasskey(Map<String, dynamic> options) =>
    throw UnsupportedError('Passkeys are not supported on this platform.');

Future<Map<String, dynamic>> getPasskey(Map<String, dynamic> options) =>
    throw UnsupportedError('Passkeys are not supported on this platform.');
