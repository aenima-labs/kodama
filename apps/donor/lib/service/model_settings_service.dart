import 'dart:convert';

import 'package:http/http.dart' as http;

/// STT overrides for one profile. Mirrors `provider.STTSettings` on the
/// backend (kodama/backend/internal/model/provider/settings.go).
class SttSettings {
  final String provider;
  final String model;
  final String language;

  const SttSettings({this.provider = '', this.model = '', this.language = ''});

  bool get isEmpty => provider.isEmpty && model.isEmpty && language.isEmpty;

  SttSettings copyWith({String? provider, String? model, String? language}) =>
      SttSettings(
        provider: provider ?? this.provider,
        model: model ?? this.model,
        language: language ?? this.language,
      );

  Map<String, dynamic> toJson() => {
    if (provider.isNotEmpty) 'provider': provider,
    if (model.isNotEmpty) 'model': model,
    if (language.isNotEmpty) 'language': language,
  };

  factory SttSettings.fromJson(Map<String, dynamic>? j) => SttSettings(
    provider: j?['provider'] as String? ?? '',
    model: j?['model'] as String? ?? '',
    language: j?['language'] as String? ?? '',
  );
}

/// TTS overrides for one profile. Mirrors `provider.TTSSettings`.
class TtsSettings {
  final String provider;
  final String model;
  final String voice;

  /// Secondary TTS used only when the primary fails with quota/auth/rate-limit.
  /// Empty inherits the deployment default (off unless yaml sets one).
  /// `"off"` disables fallback even if the deployment default is set.
  final String fallbackProvider;

  const TtsSettings({
    this.provider = '',
    this.model = '',
    this.voice = '',
    this.fallbackProvider = '',
  });

  bool get isEmpty =>
      provider.isEmpty &&
      model.isEmpty &&
      voice.isEmpty &&
      fallbackProvider.isEmpty;

  TtsSettings copyWith({
    String? provider,
    String? model,
    String? voice,
    String? fallbackProvider,
  }) => TtsSettings(
    provider: provider ?? this.provider,
    model: model ?? this.model,
    voice: voice ?? this.voice,
    fallbackProvider: fallbackProvider ?? this.fallbackProvider,
  );

  Map<String, dynamic> toJson() => {
    if (provider.isNotEmpty) 'provider': provider,
    if (model.isNotEmpty) 'model': model,
    if (voice.isNotEmpty) 'voice': voice,
    if (fallbackProvider.isNotEmpty) 'fallback_provider': fallbackProvider,
  };

  factory TtsSettings.fromJson(Map<String, dynamic>? j) => TtsSettings(
    provider: j?['provider'] as String? ?? '',
    model: j?['model'] as String? ?? '',
    voice: j?['voice'] as String? ?? '',
    fallbackProvider: j?['fallback_provider'] as String? ?? '',
  );
}

/// VAD tuning overrides. Mirrors `provider.VADSettings`.
class VadSettings {
  final int endSilenceFrames;
  final double speechThreshold;

  const VadSettings({this.endSilenceFrames = 0, this.speechThreshold = 0});

  VadSettings copyWith({int? endSilenceFrames, double? speechThreshold}) =>
      VadSettings(
        endSilenceFrames: endSilenceFrames ?? this.endSilenceFrames,
        speechThreshold: speechThreshold ?? this.speechThreshold,
      );

  Map<String, dynamic> toJson() => {
    if (endSilenceFrames != 0) 'end_silence_frames': endSilenceFrames,
    if (speechThreshold != 0) 'speech_threshold': speechThreshold,
  };

  factory VadSettings.fromJson(Map<String, dynamic>? j) => VadSettings(
    endSilenceFrames: (j?['end_silence_frames'] as num?)?.toInt() ?? 0,
    speechThreshold: (j?['speech_threshold'] as num?)?.toDouble() ?? 0,
  );
}

/// One independently-selectable LLM slot's settings. `ProfileSettings` has
/// two of these — [ProfileSettings.realtime] (the LiveKit voice agent) and
/// [ProfileSettings.memorizer] (the background memorome-ingest pass) — because
/// they have very different latency/quality tradeoffs.
/// Mirrors `provider.LLMSettings` on the backend.
class LlmSettings {
  final String provider;
  final String model;
  final double temperature;
  final int maxTokens;
  final double topP;

  /// "" (unset — model/provider default), "adaptive", or "extended". Only
  /// meaningful for providers that support a reasoning-effort control
  /// (currently Anthropic) — see [ModelChoice.thinkingMode] for which
  /// control a given model actually accepts.
  final String thinkingMode;

  /// Used when [thinkingMode] == "adaptive": one of
  /// [ModelChoice.effortLevels] (e.g. "low", "medium", "high", "xhigh", "max").
  final String thinkingEffort;

  /// Used when [thinkingMode] == "extended": the token budget for internal
  /// reasoning (must stay below [maxTokens]).
  final int thinkingBudget;

  const LlmSettings({
    this.provider = '',
    this.model = '',
    this.temperature = 0,
    this.maxTokens = 0,
    this.topP = 0,
    this.thinkingMode = '',
    this.thinkingEffort = '',
    this.thinkingBudget = 0,
  });

  bool get isEmpty =>
      provider.isEmpty &&
      model.isEmpty &&
      temperature == 0 &&
      maxTokens == 0 &&
      topP == 0 &&
      thinkingMode.isEmpty &&
      thinkingEffort.isEmpty &&
      thinkingBudget == 0;

  LlmSettings copyWith({
    String? provider,
    String? model,
    double? temperature,
    int? maxTokens,
    double? topP,
    String? thinkingMode,
    String? thinkingEffort,
    int? thinkingBudget,
  }) => LlmSettings(
    provider: provider ?? this.provider,
    model: model ?? this.model,
    temperature: temperature ?? this.temperature,
    maxTokens: maxTokens ?? this.maxTokens,
    topP: topP ?? this.topP,
    thinkingMode: thinkingMode ?? this.thinkingMode,
    thinkingEffort: thinkingEffort ?? this.thinkingEffort,
    thinkingBudget: thinkingBudget ?? this.thinkingBudget,
  );

  Map<String, dynamic> toJson() => {
    if (provider.isNotEmpty) 'provider': provider,
    if (model.isNotEmpty) 'model': model,
    if (temperature != 0) 'temperature': temperature,
    if (maxTokens != 0) 'max_tokens': maxTokens,
    if (topP != 0) 'top_p': topP,
    if (thinkingMode.isNotEmpty) 'thinking_mode': thinkingMode,
    if (thinkingEffort.isNotEmpty) 'thinking_effort': thinkingEffort,
    if (thinkingBudget != 0) 'thinking_budget': thinkingBudget,
  };

  factory LlmSettings.fromJson(Map<String, dynamic>? j) => LlmSettings(
    provider: j?['provider'] as String? ?? '',
    model: j?['model'] as String? ?? '',
    temperature: (j?['temperature'] as num?)?.toDouble() ?? 0,
    maxTokens: (j?['max_tokens'] as num?)?.toInt() ?? 0,
    topP: (j?['top_p'] as num?)?.toDouble() ?? 0,
    thinkingMode: j?['thinking_mode'] as String? ?? '',
    thinkingEffort: j?['thinking_effort'] as String? ?? '',
    thinkingBudget: (j?['thinking_budget'] as num?)?.toInt() ?? 0,
  );
}

/// The full per-profile model configuration: four independently-selectable
/// slots (STT, Realtime reasoning, TTS, and the background Memorizer), plus
/// VAD tuning. Mirrors `provider.ProfileSettings` on the backend — this is
/// the `models` object inside a versioned presence settings document.
/// Every field is optional on the donor PUT overlay; the backend fills
/// empty slots from deployment defaults before storing the draft.
class ProfileSettings {
  final SttSettings stt;
  final LlmSettings realtime;
  final TtsSettings tts;
  final LlmSettings memorizer;
  final VadSettings vad;

  const ProfileSettings({
    this.stt = const SttSettings(),
    this.realtime = const LlmSettings(),
    this.tts = const TtsSettings(),
    this.memorizer = const LlmSettings(),
    this.vad = const VadSettings(),
  });

  bool get isEmpty =>
      stt.isEmpty && realtime.isEmpty && tts.isEmpty && memorizer.isEmpty;

  ProfileSettings copyWith({
    SttSettings? stt,
    LlmSettings? realtime,
    TtsSettings? tts,
    LlmSettings? memorizer,
    VadSettings? vad,
  }) => ProfileSettings(
    stt: stt ?? this.stt,
    realtime: realtime ?? this.realtime,
    tts: tts ?? this.tts,
    memorizer: memorizer ?? this.memorizer,
    vad: vad ?? this.vad,
  );

  Map<String, dynamic> toJson() => {
    'stt': stt.toJson(),
    'realtime': realtime.toJson(),
    'tts': tts.toJson(),
    'memorizer': memorizer.toJson(),
    'vad': vad.toJson(),
  };

  factory ProfileSettings.fromJson(Map<String, dynamic> j) => ProfileSettings(
    stt: SttSettings.fromJson(j['stt'] as Map<String, dynamic>?),
    realtime: LlmSettings.fromJson(j['realtime'] as Map<String, dynamic>?),
    tts: TtsSettings.fromJson(j['tts'] as Map<String, dynamic>?),
    memorizer: LlmSettings.fromJson(
      (j['memorizer'] as Map<String, dynamic>?) ??
          (j['thinker'] as Map<String, dynamic>?),
    ),
    vad: VadSettings.fromJson(j['vad'] as Map<String, dynamic>?),
  );
}

/// One selectable model or voice, as returned by GET /v1/model-options.
///
/// The `thinking*`/`maxOutputTokens`/`fixedTemperature` fields are
/// capability metadata for LLM choices only — they exist because Anthropic's
/// two reasoning-effort controls are mutually exclusive and the correct one
/// is a property of the specific model, not the provider (sending the wrong
/// shape is rejected by the API). The settings screen uses these to decide
/// which control (if any) to render for the selected model.
class ModelChoice {
  final String id;
  final String label;
  final String thinkingMode; // "", "adaptive", "extended", or "both"
  final bool thinkingDefault;
  final List<String> effortLevels;
  final int maxOutputTokens;
  final bool fixedTemperature;

  const ModelChoice({
    required this.id,
    required this.label,
    this.thinkingMode = '',
    this.thinkingDefault = false,
    this.effortLevels = const [],
    this.maxOutputTokens = 0,
    this.fixedTemperature = false,
  });

  factory ModelChoice.fromJson(Map<String, dynamic> j) => ModelChoice(
    id: j['id'] as String,
    label: j['label'] as String,
    thinkingMode: j['thinking_mode'] as String? ?? '',
    thinkingDefault: j['thinking_default'] as bool? ?? false,
    effortLevels: ((j['effort_levels'] as List<dynamic>?) ?? [])
        .map((e) => e as String)
        .toList(),
    maxOutputTokens: (j['max_output_tokens'] as num?)?.toInt() ?? 0,
    fixedTemperature: j['fixed_temperature'] as bool? ?? false,
  );
}

/// One selectable provider for a stage, with its curated model/voice list.
class ProviderOption {
  final String id;
  final String label;
  final List<ModelChoice> models;
  final List<ModelChoice> voices;
  final bool available;

  /// "ok", "exhausted", or "unknown" from the backend credit probe.
  /// Empty when the provider was not probed (local sidecars).
  final String billing;

  /// Short provider message when [billing] is not ok.
  final String billingDetail;

  /// The model ID this provider resolves to when a profile's settings leave
  /// the model field unset (the deployment config value, or the same
  /// hardcoded fallback the backend's client constructor would apply).
  /// Empty when the provider has no fixed fallback (e.g. local Ollama).
  /// Used to render "Default (<label>)" instead of a bare "Default".
  final String defaultModel;

  /// The voice ID this provider resolves to when a profile's settings leave
  /// the voice field unset. See [defaultModel].
  final String defaultVoice;

  const ProviderOption({
    required this.id,
    required this.label,
    this.models = const [],
    this.voices = const [],
    this.available = true,
    this.billing = '',
    this.billingDetail = '',
    this.defaultModel = '',
    this.defaultVoice = '',
  });

  /// Looks up [defaultModel]'s label in [models], falling back to the bare
  /// ID if the default isn't itself one of the curated choices.
  String? get defaultModelLabel => _labelFor(models, defaultModel);

  /// Looks up [defaultVoice]'s label in [voices]. See [defaultModelLabel].
  String? get defaultVoiceLabel => _labelFor(voices, defaultVoice);

  static String? _labelFor(List<ModelChoice> choices, String id) {
    if (id.isEmpty) return null;
    for (final c in choices) {
      if (c.id == id) return c.label;
    }
    return id;
  }

  factory ProviderOption.fromJson(Map<String, dynamic> j) => ProviderOption(
    id: j['id'] as String,
    label: j['label'] as String,
    models: ((j['models'] as List<dynamic>?) ?? [])
        .map((e) => ModelChoice.fromJson(e as Map<String, dynamic>))
        .toList(),
    voices: ((j['voices'] as List<dynamic>?) ?? [])
        .map((e) => ModelChoice.fromJson(e as Map<String, dynamic>))
        .toList(),
    available: j['available'] as bool? ?? true,
    billing: j['billing'] as String? ?? '',
    billingDetail: j['billing_detail'] as String? ?? '',
    defaultModel: j['default_model'] as String? ?? '',
    defaultVoice: j['default_voice'] as String? ?? '',
  );
}

/// The set of selectable providers for one pipeline stage (STT, LLM, or TTS).
class StageOptions {
  final List<ProviderOption> providers;
  final String defaultProvider;

  const StageOptions({this.providers = const [], this.defaultProvider = ''});

  factory StageOptions.fromJson(Map<String, dynamic> j) => StageOptions(
    providers: ((j['providers'] as List<dynamic>?) ?? [])
        .map((e) => ProviderOption.fromJson(e as Map<String, dynamic>))
        .toList(),
    defaultProvider: j['default'] as String? ?? '',
  );
}

/// The full catalog returned by GET /v1/model-options.
class ModelOptions {
  final StageOptions stt;
  final StageOptions llm;
  final StageOptions tts;

  /// Deployment `tts_fallback_provider`. Empty means fallback is off.
  final String ttsFallbackDefault;

  /// The background memorizer catalog (see
  /// `provider.ProfileSettings.memorizer`). Currently offers the same
  /// providers/models as [llm], but is kept separate since a slot being
  /// independently selectable doesn't mean the two catalogs must be
  /// identical forever.
  final StageOptions memorizer;
  final int vadEndSilenceFramesDefault;
  final double vadSpeechThresholdDefault;

  const ModelOptions({
    this.stt = const StageOptions(),
    this.llm = const StageOptions(),
    this.tts = const StageOptions(),
    this.ttsFallbackDefault = '',
    this.memorizer = const StageOptions(),
    this.vadEndSilenceFramesDefault = 0,
    this.vadSpeechThresholdDefault = 0,
  });

  factory ModelOptions.fromJson(Map<String, dynamic> j) => ModelOptions(
    stt: StageOptions.fromJson(j['stt'] as Map<String, dynamic>? ?? {}),
    llm: StageOptions.fromJson(j['llm'] as Map<String, dynamic>? ?? {}),
    tts: StageOptions.fromJson(j['tts'] as Map<String, dynamic>? ?? {}),
    ttsFallbackDefault: j['tts_fallback_default'] as String? ?? '',
    memorizer: StageOptions.fromJson(
      j['memorizer'] as Map<String, dynamic>? ??
          j['thinker'] as Map<String, dynamic>? ??
          {},
    ),
    vadEndSilenceFramesDefault:
        (j['vad']?['end_silence_frames_default'] as num?)?.toInt() ?? 0,
    vadSpeechThresholdDefault:
        (j['vad']?['speech_threshold_default'] as num?)?.toDouble() ?? 0,
  );

  /// Drops Whisper, Ollama, and Piper. Hosted houses never offer those
  /// sidecars; an older API may still return them marked unavailable.
  ModelOptions withoutLocalProviders() {
    StageOptions strip(StageOptions stage) {
      return StageOptions(
        providers: [
          for (final p in stage.providers)
            if (p.id != 'local') p,
        ],
        defaultProvider: stage.defaultProvider == 'local'
            ? ''
            : stage.defaultProvider,
      );
    }

    return ModelOptions(
      stt: strip(stt),
      llm: strip(llm),
      tts: strip(tts),
      ttsFallbackDefault: ttsFallbackDefault,
      memorizer: strip(memorizer),
      vadEndSilenceFramesDefault: vadEndSilenceFramesDefault,
      vadSpeechThresholdDefault: vadSpeechThresholdDefault,
    );
  }
}

/// Fetches the model-options catalog from the backend.
class ModelOptionsService {
  final String baseUrl;
  final String bearerToken;

  /// Optional client so tests can serve a fixture catalog. Production uses
  /// the default [http] client.
  final http.Client? httpClient;

  const ModelOptionsService({
    required this.baseUrl,
    required this.bearerToken,
    this.httpClient,
  });

  Future<ModelOptions> fetch() async {
    final uri = Uri.parse('$baseUrl/v1/model-options');
    final headers = {'Authorization': 'Bearer $bearerToken'};
    final resp = httpClient == null
        ? await http.get(uri, headers: headers)
        : await httpClient!.get(uri, headers: headers);
    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to fetch model options: ${resp.statusCode} ${resp.body}',
      );
    }
    return ModelOptions.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }
}

/// Reads and writes a profile's [ProfileSettings] against the backend — the
/// backend is the source of truth (versioned `presence_settings` rows), not
/// device-local storage. GET returns the deployed document. PUT writes an
/// inactive draft. Deploy is a separate POST.
class ProfileSettingsService {
  final String baseUrl;
  final String bearerToken;
  final String presenceSlug;

  /// Optional client so tests can serve fixture settings. Production uses
  /// the default [http] client.
  final http.Client? httpClient;

  String? lastSettingsId;

  ProfileSettingsService({
    required this.baseUrl,
    required this.bearerToken,
    required this.presenceSlug,
    this.httpClient,
  });

  Map<String, String> get _headers => {
    'Authorization': 'Bearer $bearerToken',
    'Content-Type': 'application/json',
  };

  Future<http.Response> _get(Uri uri) => httpClient == null
      ? http.get(uri, headers: _headers)
      : httpClient!.get(uri, headers: _headers);

  Future<http.Response> _put(Uri uri, String body) => httpClient == null
      ? http.put(uri, headers: _headers, body: body)
      : httpClient!.put(uri, headers: _headers, body: body);

  Future<http.Response> _post(Uri uri) => httpClient == null
      ? http.post(uri, headers: _headers)
      : httpClient!.post(uri, headers: _headers);

  ProfileSettings _modelsFromBody(Map<String, dynamic> map) {
    final document = map['document'];
    if (document is Map<String, dynamic>) {
      final models = document['models'];
      if (models is Map<String, dynamic>) {
        return ProfileSettings.fromJson(models);
      }
    }
    return ProfileSettings.fromJson(map);
  }

  Future<ProfileSettings> fetch() async {
    final uri = Uri.parse('$baseUrl/v1/presences/$presenceSlug/settings');
    final resp = await _get(uri);
    if (resp.statusCode == 404) {
      lastSettingsId = null;
      return const ProfileSettings();
    }
    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to fetch profile settings: ${resp.statusCode} ${resp.body}',
      );
    }
    final map = jsonDecode(resp.body) as Map<String, dynamic>;
    lastSettingsId = map['id'] as String?;
    return _modelsFromBody(map);
  }

  Future<ProfileSettings> save(ProfileSettings settings) async {
    final uri = Uri.parse('$baseUrl/v1/presences/$presenceSlug/settings');
    final body = jsonEncode(settings.toJson());
    final resp = await _put(uri, body);
    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to save profile settings: ${resp.statusCode} ${resp.body}',
      );
    }
    final map = jsonDecode(resp.body) as Map<String, dynamic>;
    lastSettingsId = map['id'] as String?;
    return _modelsFromBody(map);
  }

  Future<void> deploy() async {
    final id = lastSettingsId;
    if (id == null || id.isEmpty) {
      throw Exception('No settings draft to deploy');
    }
    final uri = Uri.parse(
      '$baseUrl/v1/presences/$presenceSlug/settings/$id/deploy',
    );
    final resp = await _post(uri);
    if (resp.statusCode != 200) {
      throw Exception(
        'Failed to deploy profile settings: ${resp.statusCode} ${resp.body}',
      );
    }
  }
}
