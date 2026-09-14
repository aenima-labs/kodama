import 'dart:convert';

import 'package:http/http.dart' as http;

import 'http_client.dart';

/// Thrown for non-2xx platform responses. [status] 401 means "sign in".
class PlatformApiException implements Exception {
  PlatformApiException(this.status, this.message);
  final int status;
  final String message;
  @override
  String toString() => message;
}

class Operator {
  const Operator({required this.id, required this.email, required this.name, required this.picture});
  final String id;
  final String email;
  final String name;
  final String picture;

  factory Operator.fromJson(Map<String, dynamic> j) => Operator(
        id: j['id'] as String? ?? '',
        email: j['email'] as String? ?? '',
        name: j['name'] as String? ?? '',
        picture: j['picture'] as String? ?? '',
      );
}

class Presence {
  const Presence({
    required this.id,
    required this.slug,
    required this.displayName,
    required this.kind,
    required this.status,
    required this.notes,
    required this.createdAt,
  });
  final String id;
  final String slug;
  final String displayName;
  final String kind;
  final String status;
  final String notes;
  final DateTime? createdAt;

  factory Presence.fromJson(Map<String, dynamic> j) => Presence(
        id: j['id'] as String? ?? '',
        slug: j['slug'] as String? ?? '',
        displayName: j['display_name'] as String? ?? '',
        kind: j['kind'] as String? ?? 'real',
        status: j['status'] as String? ?? '',
        notes: j['notes'] as String? ?? '',
        createdAt: _time(j['created_at']),
      );
}

class Invite {
  const Invite({
    required this.id,
    required this.code,
    required this.role,
    required this.status,
    required this.createdBy,
    required this.expiresAt,
    required this.consumedAt,
  });
  final String id;
  final String code;
  final String role;
  final String status;
  final String createdBy;
  final DateTime? expiresAt;
  final DateTime? consumedAt;

  factory Invite.fromJson(Map<String, dynamic> j) => Invite(
        id: j['id'] as String? ?? '',
        code: j['code'] as String? ?? '',
        role: j['role'] as String? ?? '',
        status: j['status'] as String? ?? '',
        createdBy: j['created_by'] as String? ?? '',
        expiresAt: _time(j['expires_at']),
        consumedAt: _time(j['consumed_at']),
      );
}

class NfcKey {
  const NfcKey({
    required this.id,
    required this.uid,
    required this.publicId,
    required this.label,
    required this.revokedAt,
    required this.lastSeenAt,
  });
  final String id;
  final String uid;
  final String publicId;
  final String label;
  final DateTime? revokedAt;
  final DateTime? lastSeenAt;

  String get uidLast4 => uid.length <= 4 ? uid : uid.substring(uid.length - 4);

  factory NfcKey.fromJson(Map<String, dynamic> j) => NfcKey(
        id: j['id'] as String? ?? '',
        uid: j['uid'] as String? ?? '',
        publicId: j['public_id'] as String? ?? '',
        label: j['label'] as String? ?? '',
        revokedAt: _time(j['revoked_at']),
        lastSeenAt: _time(j['last_seen_at']),
      );
}

class EvalRun {
  const EvalRun({
    required this.id,
    required this.presenceId,
    required this.packId,
    required this.packVersion,
    required this.caseIds,
    required this.notes,
    required this.status,
    required this.requestedBy,
    required this.nPass,
    required this.nCases,
    required this.error,
    required this.createdAt,
    required this.finishedAt,
  });
  final String id;
  final String presenceId;
  final String packId;
  final String packVersion;
  final List<String> caseIds;
  final String notes;
  final String status;
  final String requestedBy;
  final int nPass;
  final int nCases;
  final String error;
  final DateTime? createdAt;
  final DateTime? finishedAt;

  bool get isDone => status == 'passed' || status == 'failed' || status == 'error';

  factory EvalRun.fromJson(Map<String, dynamic> j) => EvalRun(
        id: j['id'] as String? ?? '',
        presenceId: j['presence_id'] as String? ?? '',
        packId: j['pack_id'] as String? ?? '',
        packVersion: j['pack_version'] as String? ?? '',
        caseIds: (j['case_ids'] as List<dynamic>? ?? const []).cast<String>(),
        notes: j['notes'] as String? ?? '',
        status: j['status'] as String? ?? '',
        requestedBy: j['requested_by'] as String? ?? '',
        nPass: (j['n_pass'] as num?)?.toInt() ?? 0,
        nCases: (j['n_cases'] as num?)?.toInt() ?? 0,
        error: j['error'] as String? ?? '',
        createdAt: _time(j['created_at']),
        finishedAt: _time(j['finished_at']),
      );
}

class EvalRunCase {
  const EvalRunCase({
    required this.caseId,
    required this.passed,
    required this.failedChecks,
    required this.error,
    required this.elapsedSec,
    this.transcript,
    this.grades,
  });
  final String caseId;
  final bool passed;
  final List<String> failedChecks;
  final String error;
  final double elapsedSec;
  final Map<String, dynamic>? transcript;
  final Map<String, dynamic>? grades;

  factory EvalRunCase.fromJson(Map<String, dynamic> j) => EvalRunCase(
        caseId: j['case_id'] as String? ?? '',
        passed: j['passed'] as bool? ?? false,
        failedChecks: (j['failed_checks'] as List<dynamic>? ?? const []).cast<String>(),
        error: j['error'] as String? ?? '',
        elapsedSec: (j['elapsed_sec'] as num?)?.toDouble() ?? 0,
        transcript: j['transcript'] as Map<String, dynamic>?,
        grades: j['grades'] as Map<String, dynamic>?,
      );
}

class CaseDiff {
  const CaseDiff({
    required this.caseId,
    required this.change,
    required this.passedA,
    required this.passedB,
    required this.newFailures,
    required this.resolvedFailures,
  });
  final String caseId;
  final String change;
  final bool? passedA;
  final bool? passedB;
  final List<String> newFailures;
  final List<String> resolvedFailures;

  factory CaseDiff.fromJson(Map<String, dynamic> j) => CaseDiff(
        caseId: j['case_id'] as String? ?? '',
        change: j['change'] as String? ?? '',
        passedA: j['passed_a'] as bool?,
        passedB: j['passed_b'] as bool?,
        newFailures: (j['new_failures'] as List<dynamic>? ?? const []).cast<String>(),
        resolvedFailures: (j['resolved_failures'] as List<dynamic>? ?? const []).cast<String>(),
      );
}

class RunComparison {
  const RunComparison({required this.a, required this.b, required this.cases, required this.summary});
  final EvalRun a;
  final EvalRun b;
  final List<CaseDiff> cases;
  final Map<String, int> summary;

  factory RunComparison.fromJson(Map<String, dynamic> j) => RunComparison(
        a: EvalRun.fromJson(j['a'] as Map<String, dynamic>),
        b: EvalRun.fromJson(j['b'] as Map<String, dynamic>),
        cases: (j['cases'] as List<dynamic>).cast<Map<String, dynamic>>().map(CaseDiff.fromJson).toList(),
        summary: (j['summary'] as Map<String, dynamic>).map((k, v) => MapEntry(k, (v as num).toInt())),
      );
}

class PresenceDetail {
  const PresenceDetail({required this.presence, required this.invites, required this.keys, required this.runs});
  final Presence presence;
  final List<Invite> invites;
  final List<NfcKey> keys;
  final List<EvalRun> runs;
}

DateTime? _time(dynamic v) {
  if (v is String && v.isNotEmpty) return DateTime.tryParse(v)?.toLocal();
  return null;
}

/// HTTP client for kodama-platform. On the web it rides the session cookie
/// (same origin, `withCredentials`); everywhere else it can fall back to a
/// static admin bearer for local development.
class PlatformApi {
  PlatformApi({required this.baseUrl, this.bearerToken = ''}) : _client = createHttpClient();

  /// Empty means same origin as the web build.
  final String baseUrl;
  final String bearerToken;
  final http.Client _client;

  Uri _uri(String path, [Map<String, String>? query]) {
    if (baseUrl.isEmpty) {
      return Uri.base.replace(path: path, queryParameters: query, fragment: null);
    }
    return Uri.parse('$baseUrl$path').replace(queryParameters: query);
  }

  Map<String, String> get _headers => {
        'Content-Type': 'application/json',
        if (bearerToken.isNotEmpty) 'Authorization': 'Bearer $bearerToken',
      };

  Future<dynamic> _send(String method, String path, {Object? body, Map<String, String>? query}) async {
    final req = http.Request(method, _uri(path, query));
    req.headers.addAll(_headers);
    if (body != null) req.body = jsonEncode(body);
    final resp = await http.Response.fromStream(await _client.send(req));
    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      var msg = resp.body;
      try {
        final j = jsonDecode(resp.body);
        if (j is Map && j['error'] is String) msg = j['error'] as String;
      } catch (_) {}
      throw PlatformApiException(resp.statusCode, '$method $path → ${resp.statusCode}: $msg');
    }
    if (resp.body.isEmpty) return null;
    return jsonDecode(resp.body);
  }

  String signInUrl(String next) => _uri('/auth/google', {'next': next}).toString();

  Future<Operator> me() async => Operator.fromJson(await _send('GET', '/v1/me') as Map<String, dynamic>);

  Future<void> logout() => _send('POST', '/auth/logout');

  Future<List<Presence>> listPresences() async {
    final list = await _send('GET', '/v1/admin/presences') as List<dynamic>;
    return list.cast<Map<String, dynamic>>().map(Presence.fromJson).toList();
  }

  Future<Presence> createPresence({required String slug, required String displayName, String notes = ''}) async {
    final j = await _send('POST', '/v1/admin/presences',
        body: {'slug': slug, 'display_name': displayName, 'notes': notes});
    return Presence.fromJson(j as Map<String, dynamic>);
  }

  Future<PresenceDetail> presence(String id) async {
    final j = await _send('GET', '/v1/admin/presences/$id') as Map<String, dynamic>;
    return PresenceDetail(
      presence: Presence.fromJson(j['presence'] as Map<String, dynamic>),
      invites: (j['invites'] as List<dynamic>).cast<Map<String, dynamic>>().map(Invite.fromJson).toList(),
      keys: (j['keys'] as List<dynamic>).cast<Map<String, dynamic>>().map(NfcKey.fromJson).toList(),
      runs: (j['eval_runs'] as List<dynamic>).cast<Map<String, dynamic>>().map(EvalRun.fromJson).toList(),
    );
  }

  Future<Presence> updatePresence(String id, {String? displayName, String? status, String? notes}) async {
    final j = await _send('PATCH', '/v1/admin/presences/$id', body: {
      if (displayName != null) 'display_name': displayName,
      if (status != null) 'status': status,
      if (notes != null) 'notes': notes,
    });
    return Presence.fromJson(j as Map<String, dynamic>);
  }

  Future<void> activate(String id) => _send('POST', '/v1/admin/presences/$id/activate');

  Future<void> deletePresence(String id) => _send('DELETE', '/v1/admin/presences/$id');

  Future<Invite> mintInvite(String presenceId, String role) async {
    final j = await _send('POST', '/v1/admin/presences/$presenceId/invites', body: {'role': role});
    return Invite.fromJson(j as Map<String, dynamic>);
  }

  Future<NfcKey> bindKey({required String presenceId, required String uid, required String publicId, String label = ''}) async {
    final j = await _send('POST', '/v1/admin/presences/$presenceId/keys',
        body: {'uid': uid, 'public_id': publicId, 'label': label});
    return NfcKey.fromJson(j as Map<String, dynamic>);
  }

  Future<void> revokeKey(String keyId) => _send('POST', '/v1/admin/keys/$keyId/revoke');

  Future<List<String>> packs() async {
    final j = await _send('GET', '/v1/admin/packs') as Map<String, dynamic>;
    return (j['packs'] as List<dynamic>).cast<String>();
  }

  Future<String> runnerName() async {
    final j = await _send('GET', '/v1/admin/packs') as Map<String, dynamic>;
    return j['runner'] as String? ?? 'none';
  }

  Future<EvalRun> startRun(String presenceId, {required String packId, List<String> caseIds = const [], String notes = ''}) async {
    final j = await _send('POST', '/v1/admin/presences/$presenceId/eval-runs',
        body: {'pack_id': packId, 'case_ids': caseIds, 'notes': notes});
    return EvalRun.fromJson(j as Map<String, dynamic>);
  }

  Future<List<EvalRun>> listRuns(String presenceId) async {
    final list = await _send('GET', '/v1/admin/presences/$presenceId/eval-runs') as List<dynamic>;
    return list.cast<Map<String, dynamic>>().map(EvalRun.fromJson).toList();
  }

  Future<(EvalRun, List<EvalRunCase>)> run(String runId) async {
    final j = await _send('GET', '/v1/admin/eval-runs/$runId') as Map<String, dynamic>;
    return (
      EvalRun.fromJson(j['run'] as Map<String, dynamic>),
      (j['cases'] as List<dynamic>).cast<Map<String, dynamic>>().map(EvalRunCase.fromJson).toList(),
    );
  }

  Future<EvalRunCase> runCase(String runId, String caseId) async {
    final j = await _send('GET', '/v1/admin/eval-runs/$runId/cases/$caseId');
    return EvalRunCase.fromJson(j as Map<String, dynamic>);
  }

  Future<RunComparison> compare(String a, String b) async {
    final j = await _send('GET', '/v1/admin/eval-runs/compare', query: {'a': a, 'b': b});
    return RunComparison.fromJson(j as Map<String, dynamic>);
  }
}
