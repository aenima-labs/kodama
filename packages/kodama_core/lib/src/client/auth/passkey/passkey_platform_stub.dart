/// Native builds sign in through the presence chooser until the iOS apps
/// carry the kodama.house associated domain; passkeys are web-only for now.
bool get passkeysSupported => false;

Future<Map<String, dynamic>> createPasskey(Map<String, dynamic> options) =>
    throw UnsupportedError('Passkeys work in the web app for now.');

Future<Map<String, dynamic>> getPasskey(Map<String, dynamic> options) =>
    throw UnsupportedError('Passkeys work in the web app for now.');
