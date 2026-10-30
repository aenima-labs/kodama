import 'dart:convert';

import 'package:http/http.dart' as http;

import '../kodama_client.dart';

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

/// What one poll means for the login screen.
enum HandoffPollAction { waiting, signedIn, expired }

class HandoffPollDecision {
  const HandoffPollDecision(this.action, {this.token, this.error});

  final HandoffPollAction action;
  final String? token;
  final String? error;
}

/// Pure reading of a poll response. `consumed` (the token was already handed
/// out, or this browser missed it) ends the wait instead of polling forever.
HandoffPollDecision decideHandoffPoll(HandoffPoll poll) {
  if (poll.status == 'completed' &&
      poll.token != null &&
      poll.token!.isNotEmpty) {
    return HandoffPollDecision(HandoffPollAction.signedIn, token: poll.token);
  }
  if (poll.status == 'completed' ||
      poll.status == 'expired' ||
      poll.status == 'missing' ||
      poll.status == 'consumed') {
    return const HandoffPollDecision(
      HandoffPollAction.expired,
      error: 'Code expired. Start again.',
    );
  }
  return const HandoffPollDecision(HandoffPollAction.waiting);
}

class HandoffService {
  final String baseUrl;

  const HandoffService({required this.baseUrl});

  Uri _u(String path) => Uri.parse('$baseUrl$path');

  /// [role] is the browser being signed in (`donor` or `listener`). The
  /// server defaults an empty body to donor, which is what older clients send.
  Future<HandoffStart> start({required String role}) async {
    final resp = await http.post(
      _u('/v1/handoff'),
      headers: {'Content-Type': 'application/json'},
      body: jsonEncode({'role': role}),
    );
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
      headers: KodamaClient.headers(bearerToken),
    );
    if (resp.statusCode != 204 &&
        resp.statusCode != 200 &&
        resp.statusCode != 409) {
      throw Exception(
        'Failed to complete handoff: ${resp.statusCode} ${resp.body}',
      );
    }
  }
}
