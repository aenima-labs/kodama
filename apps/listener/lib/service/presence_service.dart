import 'dart:convert';

import 'package:flutter/foundation.dart' show debugPrint;
import 'package:http/http.dart' as http;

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
        createdAt: DateTime.tryParse(
                j['CreatedAt'] as String? ?? j['created_at'] as String? ?? '') ??
            DateTime.now(),
      );
}

/// PresenceService reads the backend presence REST API.
///
/// The listener only ever picks an existing profile — profiles are created on
/// the donor side, so there is no `create` here.
class PresenceService {
  final String baseUrl;
  final String bearerToken;

  const PresenceService({required this.baseUrl, required this.bearerToken});

  /// Fetch all presence profiles.
  Future<List<PresenceProfile>> list() async {
    final uri = Uri.parse('$baseUrl/v1/presences');
    debugPrint('[presence] GET $uri');
    try {
      final resp = await http.get(uri, headers: {
        'Authorization': 'Bearer $bearerToken',
        'Content-Type': 'application/json',
      });
      debugPrint('[presence] GET $uri -> ${resp.statusCode}');
      if (resp.statusCode != 200) {
        throw Exception('Presence list failed: ${resp.statusCode} ${resp.body}');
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
}
