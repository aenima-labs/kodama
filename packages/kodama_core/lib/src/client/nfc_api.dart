import 'dart:convert';

import 'package:http/http.dart' as http;

class NfcResolveResult {
  final String presenceId;
  final String presenceSlug;
  final String displayName;
  final String tagId;

  const NfcResolveResult({
    required this.presenceId,
    required this.presenceSlug,
    required this.displayName,
    required this.tagId,
  });

  factory NfcResolveResult.fromJson(Map<String, dynamic> j) => NfcResolveResult(
        presenceId: j['presence_id'] as String? ?? '',
        presenceSlug: j['presence_slug'] as String? ?? '',
        displayName: j['display_name'] as String? ?? '',
        tagId: j['tag_id'] as String? ?? '',
      );
}

class NfcApi {
  static Future<NfcResolveResult> resolve({
    required String baseUrl,
    required String bearerToken,
    String uid = '',
    String publicId = '',
  }) async {
    final resp = await http.post(
      Uri.parse('$baseUrl/v1/nfc/resolve'),
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer $bearerToken',
      },
      body: jsonEncode({
        if (uid.isNotEmpty) 'uid': uid,
        if (publicId.isNotEmpty) 'public_id': publicId,
      }),
    );
    if (resp.statusCode != 200) {
      throw Exception('NFC resolve failed: ${resp.statusCode} ${resp.body}');
    }
    return NfcResolveResult.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }
}

class InviteConsume {
  final String token;
  final String role;
  final String presenceId;

  const InviteConsume({
    required this.token,
    required this.role,
    required this.presenceId,
  });
}

class InviteApi {
  static Future<InviteConsume> consume({
    required String baseUrl,
    required String code,
  }) async {
    final resp = await http.post(
      Uri.parse('$baseUrl/v1/invites/${Uri.encodeComponent(code)}/consume'),
    );
    if (resp.statusCode != 200) {
      throw Exception('Invite consume failed: ${resp.statusCode} ${resp.body}');
    }
    final j = jsonDecode(resp.body) as Map<String, dynamic>;
    return InviteConsume(
      token: j['token'] as String? ?? '',
      role: j['role'] as String? ?? '',
      presenceId: j['presence_id'] as String? ?? '',
    );
  }
}
