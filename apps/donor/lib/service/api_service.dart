import 'dart:convert';
import 'package:http/http.dart' as http;
import 'identity.dart';
import 'model_settings_service.dart';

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
  /// [baseUrl] is the resolved API base URL (e.g. http://192.168.1.5:8080),
  /// produced by backend discovery so the app works on physical devices that
  /// cannot reach localhost.
  /// [bearerToken] is the per-role bearer token from KodamaConfig.
  /// Role is determined server-side by the bearer token — no mode field on the wire.
  /// [modelSettings], when non-empty, overrides the backend's deployment
  /// default STT/Reasoning/TTS providers/models/voices for this session only
  /// (debug builds — see model_settings_screen.dart).
  static Future<SessionResponse> createSession({
    required String baseUrl,
    required String bearerToken,
    String presenceSlug = 'donor-elias',
    ModelSettings? modelSettings,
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
        if (modelSettings != null && !modelSettings.isEmpty)
          'model_settings': modelSettings.toJson(),
      }),
    );

    if (resp.statusCode != 200) {
      throw Exception('Failed to create session: ${resp.statusCode} ${resp.body}');
    }

    return SessionResponse.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }
}
