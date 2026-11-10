import 'dart:convert';

import 'package:http/http.dart' as http;

class OnboardingTask {
  final String id;
  final String section;
  final String type;
  final String goal;
  final String state;
  final bool skippable;
  final bool onRequest;
  final String bank;
  final String ref;
  final int answered;
  final int total;

  const OnboardingTask({
    required this.id,
    required this.section,
    required this.type,
    required this.goal,
    required this.state,
    this.skippable = false,
    this.onRequest = false,
    this.bank = '',
    this.ref = '',
    this.answered = 0,
    this.total = 0,
  });

  factory OnboardingTask.fromJson(Map<String, dynamic> j) => OnboardingTask(
    id: j['id'] as String? ?? '',
    section: j['section'] as String? ?? '',
    type: j['type'] as String? ?? '',
    goal: j['goal'] as String? ?? '',
    state: j['state'] as String? ?? 'locked',
    skippable: j['skippable'] == true,
    onRequest: j['on_request'] == true,
    bank: j['bank'] as String? ?? '',
    ref: j['ref'] as String? ?? '',
    answered: (j['answered'] as num?)?.toInt() ?? 0,
    total: (j['total'] as num?)?.toInt() ?? 0,
  );

  bool get isForm => type == 'form';
  bool get isAsk => type == 'ask';
}

class OnboardingFormProgress {
  final String bank;
  final String ref;
  final String nodeId;
  final int answered;
  final int total;
  final String needsSkip;

  const OnboardingFormProgress({
    required this.bank,
    required this.ref,
    required this.nodeId,
    required this.answered,
    required this.total,
    this.needsSkip = '',
  });

  factory OnboardingFormProgress.fromJson(Map<String, dynamic> j) =>
      OnboardingFormProgress(
        bank: j['bank'] as String? ?? 'instrument',
        ref: j['ref'] as String? ?? '',
        nodeId: j['node_id'] as String? ?? '',
        answered: (j['answered'] as num?)?.toInt() ?? 0,
        total: (j['total'] as num?)?.toInt() ?? 0,
        needsSkip: j['needs_skip'] as String? ?? '',
      );
}

class OnboardingStatus {
  final bool complete;
  final String section;
  final String nodeId;
  final String goal;
  final int graphVersion;
  final List<OnboardingTask> tasks;
  final OnboardingFormProgress? form;

  const OnboardingStatus({
    required this.complete,
    required this.section,
    required this.nodeId,
    required this.goal,
    required this.graphVersion,
    required this.tasks,
    this.form,
  });

  factory OnboardingStatus.fromJson(Map<String, dynamic> j) => OnboardingStatus(
    complete: j['complete'] == true,
    section: j['section'] as String? ?? '',
    nodeId: j['node_id'] as String? ?? '',
    goal: j['goal'] as String? ?? '',
    graphVersion: (j['graph_version'] as num?)?.toInt() ?? 0,
    tasks: (j['tasks'] as List<dynamic>? ?? [])
        .map((e) => OnboardingTask.fromJson(e as Map<String, dynamic>))
        .toList(),
    form: j['form'] is Map<String, dynamic>
        ? OnboardingFormProgress.fromJson(j['form'] as Map<String, dynamic>)
        : null,
  );
}

class FormScale {
  final int min;
  final int max;
  final List<String> labels;
  final String format;

  const FormScale({
    required this.min,
    required this.max,
    this.labels = const [],
    this.format = '',
  });

  factory FormScale.fromJson(Map<String, dynamic> j) => FormScale(
    min: (j['min'] as num?)?.toInt() ?? 1,
    max: (j['max'] as num?)?.toInt() ?? 5,
    labels: (j['labels'] as List<dynamic>? ?? []).map((e) => '$e').toList(),
    format: j['format'] as String? ?? '',
  );
}

class FormItem {
  final String id;
  final String text;
  final String response;

  const FormItem({required this.id, required this.text, this.response = ''});

  factory FormItem.fromJson(Map<String, dynamic> j) => FormItem(
    id: j['id'] as String? ?? '',
    text: j['text'] as String? ?? '',
    response: j['response'] as String? ?? '',
  );

  bool get answered => response.isNotEmpty;
}

class FormPart {
  final String id;
  final String instruction;
  final FormScale? scale;
  final List<FormItem> items;

  const FormPart({
    required this.id,
    required this.instruction,
    required this.items,
    this.scale,
  });

  factory FormPart.fromJson(Map<String, dynamic> j) => FormPart(
    id: j['id'] as String? ?? '',
    instruction: j['instruction'] as String? ?? '',
    scale: j['scale'] is Map<String, dynamic>
        ? FormScale.fromJson(j['scale'] as Map<String, dynamic>)
        : null,
    items: (j['items'] as List<dynamic>? ?? [])
        .map((e) => FormItem.fromJson(e as Map<String, dynamic>))
        .toList(),
  );
}

class OnboardingForm {
  final String bank;
  final String ref;
  final String name;
  final String responseType;
  final FormScale? scale;
  final List<FormItem> items;
  final List<FormPart> parts;
  final int answered;
  final int total;
  final String needsSkip;
  final String nodeId;

  const OnboardingForm({
    required this.bank,
    required this.ref,
    required this.name,
    required this.responseType,
    required this.items,
    required this.parts,
    required this.answered,
    required this.total,
    this.scale,
    this.needsSkip = '',
    this.nodeId = '',
  });

  factory OnboardingForm.fromJson(Map<String, dynamic> j) => OnboardingForm(
    bank: j['bank'] as String? ?? 'instrument',
    ref: j['ref'] as String? ?? '',
    name: j['name'] as String? ?? '',
    responseType: j['response_type'] as String? ?? '',
    scale: j['scale'] is Map<String, dynamic>
        ? FormScale.fromJson(j['scale'] as Map<String, dynamic>)
        : null,
    items: (j['items'] as List<dynamic>? ?? [])
        .map((e) => FormItem.fromJson(e as Map<String, dynamic>))
        .toList(),
    parts: (j['parts'] as List<dynamic>? ?? [])
        .map((e) => FormPart.fromJson(e as Map<String, dynamic>))
        .toList(),
    answered: (j['answered'] as num?)?.toInt() ?? 0,
    total: (j['total'] as num?)?.toInt() ?? 0,
    needsSkip: j['needs_skip'] as String? ?? '',
    nodeId: j['node_id'] as String? ?? '',
  );

  bool get isOpen => responseType == 'open';

  /// Flattened items in administration order, with the scale/instruction
  /// that applies to each (parts inherit their own scale).
  List<({FormItem item, FormScale? scale, String instruction})> get sequence {
    if (parts.isNotEmpty) {
      return [
        for (final part in parts)
          for (final item in part.items)
            (
              item: item,
              scale: part.scale ?? scale,
              instruction: part.instruction,
            ),
      ];
    }
    return [
      for (final item in items) (item: item, scale: scale, instruction: ''),
    ];
  }

  int get firstUnansweredIndex {
    final seq = sequence;
    for (var i = 0; i < seq.length; i++) {
      if (!seq[i].item.answered) return i;
    }
    return seq.isEmpty ? 0 : seq.length - 1;
  }
}

class AnswerResult {
  final bool recorded;
  final bool complete;
  final String? nextItemId;
  final OnboardingStatus? status;

  const AnswerResult({
    required this.recorded,
    required this.complete,
    this.nextItemId,
    this.status,
  });

  factory AnswerResult.fromJson(Map<String, dynamic> j) => AnswerResult(
    recorded: j['recorded'] == true,
    complete: j['complete'] == true,
    nextItemId: j['next_item_id'] as String?,
    status: j['status'] is Map<String, dynamic>
        ? OnboardingStatus.fromJson(j['status'] as Map<String, dynamic>)
        : null,
  );
}

class AskField {
  final String key;
  final String type;
  final bool required;
  final String value;
  final String label;

  const AskField({
    required this.key,
    required this.type,
    required this.required,
    this.value = '',
    this.label = '',
  });

  factory AskField.fromJson(Map<String, dynamic> j) => AskField(
    key: j['key'] as String? ?? '',
    type: j['type'] as String? ?? 'string',
    required: j['required'] == true,
    value: j['value'] as String? ?? '',
    label: j['label'] as String? ?? '',
  );
}

class OnboardingAsk {
  final String nodeId;
  final String goal;
  final List<AskField> fields;

  const OnboardingAsk({
    required this.nodeId,
    required this.goal,
    required this.fields,
  });

  factory OnboardingAsk.fromJson(Map<String, dynamic> j) => OnboardingAsk(
    nodeId: j['node_id'] as String? ?? '',
    goal: j['goal'] as String? ?? '',
    fields: (j['fields'] as List<dynamic>? ?? [])
        .map((e) => AskField.fromJson(e as Map<String, dynamic>))
        .toList(),
  );
}

/// Live data-channel snapshot stored on [DonorLiveNotifier].
class OnboardingProgress {
  final bool complete;
  final String section;
  final String nodeId;
  final String nodeType;
  final String goal;
  final String ref;
  final int? answered;
  final int? total;

  const OnboardingProgress({
    required this.complete,
    this.section = '',
    this.nodeId = '',
    this.nodeType = '',
    this.goal = '',
    this.ref = '',
    this.answered,
    this.total,
  });

  factory OnboardingProgress.fromJson(Map<String, dynamic> j) =>
      OnboardingProgress(
        complete: j['complete'] == true,
        section: j['section'] as String? ?? '',
        nodeId: j['node_id'] as String? ?? '',
        nodeType: j['node_type'] as String? ?? '',
        goal: j['goal'] as String? ?? '',
        ref: j['ref'] as String? ?? '',
        answered: (j['answered'] as num?)?.toInt(),
        total: (j['total'] as num?)?.toInt(),
      );

  bool get isAsk => nodeType == 'ask';
  bool get isForm => nodeType == 'form';

  /// True when an instrument can be filled right now. A skippable say-intro
  /// that leads into a form is not itself [isForm], but the progress payload
  /// still carries [ref].
  bool get opensQuestionnaire => isForm || ref.isNotEmpty;
}

class OnboardingService {
  final String baseUrl;
  final String bearerToken;
  final String presenceSlug;
  final http.Client _http;

  OnboardingService({
    required this.baseUrl,
    required this.bearerToken,
    required this.presenceSlug,
    http.Client? httpClient,
  }) : _http = httpClient ?? http.Client();

  Map<String, String> get _headers => {
    'Authorization': 'Bearer $bearerToken',
    'Content-Type': 'application/json',
  };

  Uri _uri(String path, [Map<String, String>? query]) =>
      Uri.parse('$baseUrl$path').replace(queryParameters: query);

  Future<OnboardingStatus> fetchStatus() async {
    final resp = await _http.get(
      _uri('/v1/presences/$presenceSlug/onboarding'),
      headers: _headers,
    );
    if (resp.statusCode != 200) {
      throw Exception('onboarding status: ${resp.statusCode} ${resp.body}');
    }
    return OnboardingStatus.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<OnboardingForm> fetchForm({String? ref}) async {
    final query = (ref != null && ref.isNotEmpty) ? {'ref': ref} : null;
    final resp = await _http.get(
      _uri('/v1/presences/$presenceSlug/onboarding/form', query),
      headers: _headers,
    );
    if (resp.statusCode != 200) {
      throw Exception('onboarding form: ${resp.statusCode} ${resp.body}');
    }
    return OnboardingForm.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<AnswerResult> submitAnswer({
    required String bank,
    required String ref,
    required String itemId,
    required String response,
  }) async {
    final resp = await _http.post(
      _uri('/v1/presences/$presenceSlug/onboarding/answer'),
      headers: _headers,
      body: jsonEncode({
        'bank': bank,
        'ref': ref,
        'item_id': itemId,
        'response': response,
      }),
    );
    if (resp.statusCode != 200) {
      throw Exception('onboarding answer: ${resp.statusCode} ${resp.body}');
    }
    return AnswerResult.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }

  Future<OnboardingStatus> skip(String nodeId) async {
    final resp = await _http.post(
      _uri('/v1/presences/$presenceSlug/onboarding/skip'),
      headers: _headers,
      body: jsonEncode({'node_id': nodeId}),
    );
    if (resp.statusCode != 200) {
      throw Exception('onboarding skip: ${resp.statusCode} ${resp.body}');
    }
    final decoded = jsonDecode(resp.body) as Map<String, dynamic>;
    return OnboardingStatus.fromJson(decoded['status'] as Map<String, dynamic>);
  }

  /// The current ask step, or — with [nodeId] — a step already answered,
  /// with its saved values, so the donor can change them.
  Future<OnboardingAsk> fetchAsk({String? nodeId}) async {
    final query = (nodeId != null && nodeId.isNotEmpty)
        ? {'node_id': nodeId}
        : null;
    final resp = await _http.get(
      _uri('/v1/presences/$presenceSlug/onboarding/ask', query),
      headers: _headers,
    );
    if (resp.statusCode != 200) {
      throw Exception('onboarding ask: ${resp.statusCode} ${resp.body}');
    }
    return OnboardingAsk.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  /// Saves answers to the current ask step, or — with [nodeId] — changes
  /// the answers to a step already answered. A changed step does not move
  /// onboarding along; an empty optional value clears it.
  Future<OnboardingStatus> submitFacts(
    Map<String, String> facts, {
    String? nodeId,
  }) async {
    final resp = await _http.post(
      _uri('/v1/presences/$presenceSlug/onboarding/facts'),
      headers: _headers,
      body: jsonEncode({
        'facts': facts,
        if (nodeId != null && nodeId.isNotEmpty) 'node_id': nodeId,
      }),
    );
    if (resp.statusCode != 200) {
      throw Exception('onboarding facts: ${resp.statusCode} ${resp.body}');
    }
    final decoded = jsonDecode(resp.body) as Map<String, dynamic>;
    return OnboardingStatus.fromJson(decoded['status'] as Map<String, dynamic>);
  }
}
