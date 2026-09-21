import 'dart:convert';

import 'package:http/http.dart' as http;

class HandoffStart {
  final String id;
  final String code;
  final DateTime expiresAt;

  const HandoffStart({
    required this.id,
    required this.code,
    required this.expiresAt,
  });

  factory HandoffStart.fromJson(Map<String, dynamic> j) => HandoffStart(
    id: j['id'] as String,
    code: j['code'] as String,
    expiresAt: DateTime.fromMillisecondsSinceEpoch(
      (j['expires_at'] as num).toInt() * 1000,
      isUtc: true,
    ),
  );
}

class HandoffPoll {
  final String status;
  final String? token;
  final String? role;

  const HandoffPoll({required this.status, this.token, this.role});

  factory HandoffPoll.fromJson(Map<String, dynamic> j) => HandoffPoll(
    status: j['status'] as String? ?? 'pending',
    token: j['token'] as String?,
    role: j['role'] as String?,
  );
}

class HandoffService {
  final String baseUrl;

  const HandoffService({required this.baseUrl});

  Uri _u(String path) => Uri.parse('$baseUrl$path');

  Future<HandoffStart> start() async {
    final resp = await http.post(_u('/v1/handoff'));
    if (resp.statusCode != 200 && resp.statusCode != 201) {
      throw Exception(
        'Failed to start handoff: ${resp.statusCode} ${resp.body}',
      );
    }
    return HandoffStart.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }

  Future<HandoffPoll> poll(String id) async {
    final resp = await http.get(_u('/v1/handoff/$id'));
    if (resp.statusCode == 404) {
      return const HandoffPoll(status: 'missing');
    }
    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to poll handoff: ${resp.statusCode} ${resp.body}',
      );
    }
    return HandoffPoll.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }

  Future<void> complete({
    required String code,
    required String bearerToken,
  }) async {
    final resp = await http.post(
      _u('/v1/handoff/${code.toUpperCase()}/complete'),
      headers: {'Authorization': 'Bearer $bearerToken'},
    );
    // 409: this device (or a duplicate deep-link delivery) already completed
    // the pair — treat as success so Universal Links + app_links don't error.
    if (resp.statusCode != 204 &&
        resp.statusCode != 200 &&
        resp.statusCode != 409) {
      throw Exception(
        'Failed to complete handoff: ${resp.statusCode} ${resp.body}',
      );
    }
  }
}
