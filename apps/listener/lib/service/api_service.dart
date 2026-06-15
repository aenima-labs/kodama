import 'dart:convert';
import 'package:http/http.dart' as http;
import '../generated/config.dart';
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
  static const String _baseUrl = KodamaConfig.apiUrl;

  /// Creates a new session and returns LiveKit join credentials.
  /// Role is determined server-side by the bearer token — no mode field on the wire.
  static Future<SessionResponse> createSession({
    String presenceSlug = 'donor-elias',
  }) async {
    final identity = await getListenerIdentity();

    final resp = await http.post(
      Uri.parse('$_baseUrl/v1/sessions'),
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer ${KodamaConfig.bearerToken}',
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
