import 'dart:convert';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import 'kodama_client.dart';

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
  ///
  /// [quiet] skips the agent's opening greeting. Donor in-app drop
  /// reconnects set this so Kodama does not re-greet mid-form.
  static Future<SessionResponse> createSession({
    required String baseUrl,
    required String bearerToken,
    required String identity,
    String presenceSlug = 'donor-elias',
    bool quiet = false,
  }) async {
    final body = <String, dynamic>{
      'presence_slug': presenceSlug,
      'identity': identity,
    };
    if (quiet) {
      body['quiet'] = true;
    }
    final resp = await http.post(
      Uri.parse('$baseUrl/v1/sessions'),
      headers: KodamaClient.headers(bearerToken, json: true),
      body: jsonEncode(body),
    );

    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to create session: ${resp.statusCode} ${resp.body}',
      );
    }

    return SessionResponse.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  /// A family photo from the presence's memorome
  /// (`raw/media/photos/<file>`), as the guide's `reveal.photo` names it.
  static Future<Uint8List> fetchPhoto({
    required String baseUrl,
    required String bearerToken,
    required String presenceSlug,
    required String file,
  }) async {
    final uri = Uri.parse(
      '$baseUrl/v1/presences/${Uri.encodeComponent(presenceSlug)}'
      '/photos/${Uri.encodeComponent(file)}',
    );
    final resp = await http.get(
      uri,
      headers: KodamaClient.headers(bearerToken),
    );
    if (resp.statusCode != 200) {
      throw Exception('Failed to load photo $file: ${resp.statusCode}');
    }
    return resp.bodyBytes;
  }

  /// One page of a presence's donation-mode transcript, oldest turn first.
  ///
  /// [before] is the `next_before` cursor from the previous page. The server
  /// omits it on the last page.
  static Future<TranscriptHistoryPage> fetchTranscript({
    required String baseUrl,
    required String bearerToken,
    required String presenceSlug,
    int limit = 50,
    String? before,
  }) async {
    final query = <String, String>{'limit': '$limit'};
    if (before != null && before.isNotEmpty) {
      query['before'] = before;
    }
    final uri = Uri.parse(
      '$baseUrl/v1/presences/${Uri.encodeComponent(presenceSlug)}/transcript',
    ).replace(queryParameters: query);
    final resp = await http.get(
      uri,
      headers: KodamaClient.headers(bearerToken),
    );
    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to load transcript: ${resp.statusCode} ${resp.body}',
      );
    }
    return TranscriptHistoryPage.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }
}

/// One stored utterance from `GET /v1/presences/{slug}/transcript`.
class TranscriptHistoryTurn {
  final String id;
  final String sessionId;
  final String role;
  final String text;
  final DateTime createdAt;

  const TranscriptHistoryTurn({
    required this.id,
    required this.sessionId,
    required this.role,
    required this.text,
    required this.createdAt,
  });

  factory TranscriptHistoryTurn.fromJson(Map<String, dynamic> json) {
    return TranscriptHistoryTurn(
      id: json['id'] as String? ?? '',
      sessionId: json['session_id'] as String? ?? '',
      role: json['role'] as String? ?? '',
      text: json['text'] as String? ?? '',
      createdAt:
          DateTime.tryParse(json['created_at'] as String? ?? '') ??
          DateTime.fromMillisecondsSinceEpoch(0, isUtc: true),
    );
  }
}

/// A page of [TranscriptHistoryTurn]s plus the cursor for the next older page.
class TranscriptHistoryPage {
  final List<TranscriptHistoryTurn> turns;
  final String? nextBefore;

  const TranscriptHistoryPage({required this.turns, this.nextBefore});

  factory TranscriptHistoryPage.fromJson(Map<String, dynamic> json) {
    final raw = json['turns'] as List<dynamic>? ?? const [];
    final next = json['next_before'] as String?;
    return TranscriptHistoryPage(
      turns: [
        for (final item in raw)
          TranscriptHistoryTurn.fromJson(item as Map<String, dynamic>),
      ],
      nextBefore: next == null || next.isEmpty ? null : next,
    );
  }
}
