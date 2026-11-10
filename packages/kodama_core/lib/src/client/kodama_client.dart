/// Identity the family apps send as X-Kodama-Client.
///
/// Apps set [app], [version] and [platform] at startup. The platform stores the
/// value on the device token and on the session.
class KodamaClient {
  static String app = 'kodama';
  static String version = 'dev';
  static String platform = '';

  static String headerValue() {
    final id = '$app/$version';
    if (platform.isEmpty) {
      return id;
    }
    return '$id $platform';
  }

  static Map<String, String> headers(String bearerToken, {bool json = false}) {
    final headers = <String, String>{
      'Authorization': 'Bearer $bearerToken',
      'X-Kodama-Client': headerValue(),
    };
    if (json) {
      headers['Content-Type'] = 'application/json';
    }
    return headers;
  }
}
