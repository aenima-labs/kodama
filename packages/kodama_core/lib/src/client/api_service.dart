import 'dart:convert';
import 'package:http/http.dart' as http;

class SessionResponse {
  final String sessionId;
  final String livekitToken;
  final String livekitUrl;

  SessionResponse({
    required this.sessionId,
    required this.livekitToken,
    required this.livekitUrl,
  });

  factory SessionResponse.fromJson(Map<String, dynamic> json) {
    return SessionResponse(
      sessionId: json['session_id'] as String,
      livekitToken: json['livekit_token'] as String,
      livekitUrl: json['livekit_url'] as String,
    );
  }
}

class ApiService {
  /// Creates a new session and returns LiveKit join credentials.
  ///
  /// [baseUrl] is the resolved API base URL. [bearerToken] is the per-role
  /// token; the server infers role from it — no mode field on the wire.
  /// [identity] is this device's stable UUID (see [getListenerIdentity]).
  ///
  /// Model settings are resolved entirely server-side from the profile's
  /// persisted settings document — this call never sends a model_settings
  /// override.
  static Future<SessionResponse> createSession({
    required String baseUrl,
    required String bearerToken,
    required String identity,
    String presenceSlug = 'donor-elias',
  }) async {
    final resp = await http.post(
      Uri.parse('$baseUrl/v1/sessions'),
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer $bearerToken',
      },
      body: jsonEncode({
        'presence_slug': presenceSlug,
        'identity': identity,
      }),
    );

    if (resp.statusCode != 200) {
      throw Exception('Failed to create session: ${resp.statusCode} ${resp.body}');
    }

    return SessionResponse.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }
}
