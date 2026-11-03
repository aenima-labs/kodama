import 'dart:convert';

import 'package:flutter/foundation.dart' show debugPrint;
import 'package:http/http.dart' as http;

import 'kodama_client.dart';

/// PresenceProfile mirrors the Go backend Presence type.
class PresenceProfile {
  final String id;
  final String slug;
  final String displayName;
  final DateTime createdAt;

  const PresenceProfile({
    required this.id,
    required this.slug,
    required this.displayName,
    required this.createdAt,
  });

  factory PresenceProfile.fromJson(Map<String, dynamic> j) => PresenceProfile(
    id: j['ID'] as String? ?? j['id'] as String? ?? '',
    slug: j['Slug'] as String? ?? j['slug'] as String? ?? '',
    displayName:
        j['DisplayName'] as String? ?? j['display_name'] as String? ?? '',
    createdAt:
        DateTime.tryParse(
          j['CreatedAt'] as String? ?? j['created_at'] as String? ?? '',
        ) ??
        DateTime.now(),
  );
}

/// A passkey's device token may see only the presence it was minted for.
/// A static listener or donor token ([deviceToken] empty) still sees [people].
List<PresenceProfile> presencesVisibleToToken({
  required List<PresenceProfile> people,
  required String? deviceToken,
  required String? boundSlug,
}) {
  if (deviceToken == null || deviceToken.isEmpty) return people;
  if (boundSlug == null || boundSlug.isEmpty) return const [];
  return [for (final person in people) if (person.slug == boundSlug) person];
}

/// PresenceService communicates with the backend presence REST API.
class PresenceService {
  final String baseUrl;
  final String bearerToken;

  const PresenceService({required this.baseUrl, required this.bearerToken});

  Map<String, String> get _headers =>
      KodamaClient.headers(bearerToken, json: true);

  /// Fetch all presence profiles.
  Future<List<PresenceProfile>> list() async {
    final uri = Uri.parse('$baseUrl/v1/presences');
    debugPrint('[presence] GET $uri');
    try {
      final resp = await http.get(uri, headers: _headers);
      debugPrint('[presence] GET $uri -> ${resp.statusCode}');
      if (resp.statusCode != 200) {
        throw Exception(
          'Presence list failed: ${resp.statusCode} ${resp.body}',
        );
      }
      final list = jsonDecode(resp.body) as List<dynamic>;
      return list
          .cast<Map<String, dynamic>>()
          .map(PresenceProfile.fromJson)
          .toList();
    } catch (e) {
      debugPrint('[presence] GET $uri failed: $e');
      rethrow;
    }
  }

  /// Create a new presence profile.
  Future<PresenceProfile> create({
    required String slug,
    required String displayName,
  }) async {
    final uri = Uri.parse('$baseUrl/v1/presences');
    debugPrint('[presence] POST $uri (slug=$slug, display_name=$displayName)');
    try {
      final resp = await http.post(
        uri,
        headers: _headers,
        body: jsonEncode({'slug': slug, 'display_name': displayName}),
      );
      debugPrint('[presence] POST $uri -> ${resp.statusCode}');
      if (resp.statusCode != 201) {
        throw Exception(
          'Presence create failed: ${resp.statusCode} ${resp.body}',
        );
      }
      return PresenceProfile.fromJson(
        jsonDecode(resp.body) as Map<String, dynamic>,
      );
    } catch (e) {
      debugPrint('[presence] POST $uri failed: $e');
      rethrow;
    }
  }
}
