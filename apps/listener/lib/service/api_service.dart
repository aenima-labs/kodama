import 'dart:convert';
import 'package:http/http.dart' as http;
import 'identity.dart';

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
  /// [baseUrl] and [bearerToken] come from the selected backend profile rather
  /// than straight from the build-time `KodamaConfig`, so the in-app backend
  /// selector can retarget a shipped build (see `backend_profile_service.dart`).
  ///
  /// Role is determined server-side by the bearer token — no mode field on the wire.
  static Future<SessionResponse> createSession({
    required String baseUrl,
    required String bearerToken,
    String presenceSlug = 'donor-elias',
  }) async {
    final identity = await getListenerIdentity();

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
