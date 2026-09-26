import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:kodama_core/ui.dart';

import '../service/model_settings_service.dart';
import '../ui/kodama_onboarding_scaffold.dart';

/// Profile STT / Realtime reasoning / TTS / Memorizer providers, models,
/// and voices, plus VAD end-silence and per-model reasoning-effort.
///
/// Hosted on the donor pane rail (and the `/settings` route). Settings are
/// read from and saved to the backend via [ProfileSettingsService] — the
/// backend is the source of truth (versioned presence settings). Save writes
/// a draft; Deploy makes that draft the live document.
class ModelSettingsScreen extends StatefulWidget {
  final ModelOptionsService optionsService;
  final ProfileSettingsService settingsService;

  /// False when hosted inside [DonorPaneShell] — leaving is a rail switch.
  final bool showCloseButton;

  const ModelSettingsScreen({
    super.key,
    required this.optionsService,
    required this.settingsService,
    this.showCloseButton = true,
  });

  @override
  State<ModelSettingsScreen> createState() => _ModelSettingsScreenState();
}

class _ModelSettingsScreenState extends State<ModelSettingsScreen> {
  ModelOptions? _options;
  ProfileSettings _settings = const ProfileSettings();
  bool _loading = true;
  bool _saving = false;
  bool _canDeploy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final options = await widget.optionsService.fetch();
      final settings = await widget.settingsService.fetch();
      if (!mounted) return;
      setState(() {
        _options = options;
        _settings = settings;
        _loading = false;
        _canDeploy = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = 'Failed to load model settings: $e';
        _loading = false;
      });
    }
  }

  Future<void> _update(ProfileSettings Function(ProfileSettings) fn) async {
    final next = fn(_settings);
    setState(() {
      _settings = next;
      _saving = true;
    });
    try {
      await widget.settingsService.save(next);
      if (mounted) setState(() => _canDeploy = true);
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Failed to save: $e')));
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _deploy() async {
    setState(() => _saving = true);
    try {
      await widget.settingsService.deploy();
      if (!mounted) return;
      setState(() => _canDeploy = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('Settings deployed')));
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Failed to deploy: $e')));
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

	Future<void> _resetAll() async {
    await _update((_) => const ProfileSettings());
  }

  @override
  Widget build(BuildContext context) {
    return KodamaOnboardingScaffold(
      title: 'Model settings',
      showCloseButton: widget.showCloseButton,
      actions: [
        if (_saving)
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 16),
            child: Center(
              child: SizedBox(
                width: 16,
                height: 16,
                child: CircularProgressIndicator(strokeWidth: 2),
              ),
            ),
          ),
        IconButton(
          icon: const Icon(Icons.cloud_upload_outlined),
          tooltip: 'Deploy saved draft',
          onPressed: _loading || !_canDeploy ? null : _deploy,
        ),
        IconButton(
          icon: const Icon(Icons.cloud_upload_outlined),
          tooltip: 'Deploy saved draft',
          onPressed: _loading || !_canDeploy ? null : _deploy,
        ),
        IconButton(
          icon: const Icon(Icons.restart_alt),
          tooltip: 'Reset to deployment defaults',
          onPressed: _loading ? null : _resetAll,
        ),
      ],
      body: _loading
          ? const KodamaLoadingView()
          : _error != null
          ? _ErrorView(message: _error!, onRetry: _load)
          : _buildForm(context),
    );
  }

  Widget _buildForm(BuildContext context) {
    final colors = context.aColors;
    final options = _options!;

    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        if (_exhaustedProviders(options).isNotEmpty) ...[
          _CreditWarningBanner(providers: _exhaustedProviders(options)),
          const SizedBox(height: 16),
        ],
        Text(
          'These settings apply to this profile — the backend stores them, '
          'so the listener app inherits them automatically too. Changes apply '
          'to the next reply in a live call (and to any later session). '
          'Leave a field on "Default" to use the backend\'s deployment '
          'config — the dropdown shows what that resolves to.',
          style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
        ),
        const SizedBox(height: 20),
        _StageSection(
          title: 'Speech-to-text (STT)',
          icon: Icons.mic,
          stage: options.stt,
          selectedProvider: _settings.stt.provider,
          selectedModel: _settings.stt.model,
          onProviderChanged: (v) => _update(
            (s) => s.copyWith(
              stt: s.stt.copyWith(
                provider: v,
                model: '',
              ), // provider changed — model choice no longer valid
            ),
          ),
          onModelChanged: (v) =>
              _update((s) => s.copyWith(stt: s.stt.copyWith(model: v))),
          modelLabel: 'Model',
        ),
        const Divider(height: 32),
        _LlmSlotSection(
          title: 'Realtime reasoning (LiveKit voice)',
          subtitle:
              'Used live during a donor/listener session — favors low latency.',
          icon: Icons.psychology,
          stage: options.llm,
          settings: _settings.realtime,
          onChanged: (fn) =>
              _update((s) => s.copyWith(realtime: fn(s.realtime))),
        ),
        const Divider(height: 32),
        _LlmSlotSection(
          title: 'Memorizer (memorome ingest)',
          subtitle:
              'Folds a finished session into the compiled memorome. Runs in '
              'the background, so a larger model with higher reasoning '
              'effort is worth the extra latency.',
          icon: Icons.auto_awesome,
          stage: options.memorizer,
          settings: _settings.memorizer,
          onChanged: (fn) =>
              _update((s) => s.copyWith(memorizer: fn(s.memorizer))),
        ),
        const Divider(height: 32),
        _StageSection(
          title: 'Text-to-speech (TTS)',
          icon: Icons.volume_up,
          stage: options.tts,
          selectedProvider: _settings.tts.provider,
          selectedModel: _settings.tts.model,
          selectedVoice: _settings.tts.voice,
          onProviderChanged: (v) => _update(
            (s) => s.copyWith(
              tts: s.tts.copyWith(provider: v, model: '', voice: ''),
            ),
          ),
          onModelChanged: (v) =>
              _update((s) => s.copyWith(tts: s.tts.copyWith(model: v))),
          onVoiceChanged: (v) =>
              _update((s) => s.copyWith(tts: s.tts.copyWith(voice: v))),
          modelLabel: 'Model',
        ),
        const SizedBox(height: 8),
        Text(
          'If the primary TTS provider is unavailable (quota, auth, or rate '
          'limit), Kodama can switch to a fallback. Off unless you pick one.',
          style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
        ),
        const SizedBox(height: 8),
        _Dropdown<String>(
          label: 'TTS fallback',
          value: _settings.tts.fallbackProvider,
          items: [
            DropdownMenuItem(
              value: '',
              child: Text(
                'Default (${_ttsFallbackLabel(options.ttsFallbackDefault)})',
              ),
            ),
            const DropdownMenuItem(value: 'off', child: Text('Off')),
            DropdownMenuItem(
              value: 'openai',
              enabled: _openaiTtsAvailable(options),
              child: Text(
                _openaiTtsAvailable(options)
                    ? 'OpenAI'
                    : 'OpenAI (unavailable)',
              ),
            ),
          ],
          onChanged: (v) => _update(
            (s) => s.copyWith(tts: s.tts.copyWith(fallbackProvider: v ?? '')),
          ),
        ),
        const Divider(height: 32),
        Text(
          'Voice detection (cut-off tuning)',
          style: context.aText.titleSmall?.copyWith(
            color: colors.textSecondary,
          ),
        ),
        const SizedBox(height: 8),
        Text(
          'How long a silence must last before Kodama treats your turn as '
          'finished. Raise this if you\'re being cut off mid-sentence; '
          'lower it for snappier replies. Default: '
          '${(options.vadEndSilenceFramesDefault * 20 / 1000).toStringAsFixed(1)}s.',
          style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
        ),
        _EndSilenceSlider(
          frames: _settings.vad.endSilenceFrames,
          defaultFrames: options.vadEndSilenceFramesDefault,
          onChanged: (v) => _update(
            (s) => s.copyWith(vad: s.vad.copyWith(endSilenceFrames: v)),
          ),
        ),
      ],
    );
  }
}

List<ProviderOption> _exhaustedProviders(ModelOptions options) {
  final seen = <String>{};
  final out = <ProviderOption>[];
  for (final stage in [
    options.stt,
    options.llm,
    options.tts,
    options.memorizer,
  ]) {
    for (final p in stage.providers) {
      if (p.billing == 'exhausted' && seen.add(p.id)) {
        out.add(p);
      }
    }
  }
  return out;
}

String _providerMenuLabel(ProviderOption p) {
  if (!p.available) return '${p.label} (unavailable)';
  if (p.billing == 'exhausted') return '${p.label} (out of credits)';
  return p.label;
}

class _CreditWarningBanner extends StatelessWidget {
  final List<ProviderOption> providers;

  const _CreditWarningBanner({required this.providers});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final names = providers.map((p) => p.label).join(', ');
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: colors.warning.withValues(alpha: 0.15),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: colors.warning),
      ),
      child: Text(
        'Out of credits: $names. Speech or replies that use these '
        'providers will fail until billing is restored.',
        style: context.aText.bodySmall?.copyWith(color: colors.textPrimary),
      ),
    );
  }
}

String _ttsFallbackLabel(String id) {
  if (id.isEmpty || id == 'off') return 'Off';
  if (id == 'openai') return 'OpenAI';
  return id;
}

bool _openaiTtsAvailable(ModelOptions options) {
  for (final p in options.tts.providers) {
    if (p.id == 'openai') return p.available;
  }
  return false;
}

class _ErrorView extends StatelessWidget {
  final String message;
  final VoidCallback onRetry;
  const _ErrorView({required this.message, required this.onRetry});

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(message, textAlign: TextAlign.center),
            const SizedBox(height: 12),
            AButton(
              label: 'Retry',
              size: AButtonSize.medium,
              onPressed: onRetry,
            ),
          ],
        ),
      ),
    );
  }
}

/// One LLM slot's full picker: provider + model, temperature, max tokens,
/// and a capability-aware thinking control (effort dropdown for adaptive
/// models, a budget slider for extended-only models, hidden entirely for
/// models with no thinking support). Used for both the Realtime and
/// Memorizer slots — see [ModelSettingsScreen._buildForm].
class _LlmSlotSection extends StatelessWidget {
  final String title;
  final String subtitle;
  final IconData icon;
  final StageOptions stage;
  final LlmSettings settings;
  final void Function(LlmSettings Function(LlmSettings)) onChanged;

  const _LlmSlotSection({
    required this.title,
    required this.subtitle,
    required this.icon,
    required this.stage,
    required this.settings,
    required this.onChanged,
  });

  ModelChoice? _selectedModelChoice() {
    final effectiveProviderId = settings.provider.isNotEmpty
        ? settings.provider
        : stage.defaultProvider;
    final provider = _findById(
      stage.providers,
      effectiveProviderId,
      (p) => p.id,
    );
    if (provider == null || provider.models.isEmpty) return null;
    final effectiveModelId = settings.model.isNotEmpty
        ? settings.model
        : (provider.defaultModel.isNotEmpty
              ? provider.defaultModel
              : provider.models.first.id);
    return _findById(provider.models, effectiveModelId, (m) => m.id);
  }

  static T? _findById<T>(List<T> items, String id, String Function(T) idOf) {
    for (final item in items) {
      if (idOf(item) == id) return item;
    }
    return null;
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final selectedModel = _selectedModelChoice();

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _StageSection(
          title: title,
          icon: icon,
          stage: stage,
          selectedProvider: settings.provider,
          selectedModel: settings.model,
          onProviderChanged: (v) =>
              onChanged((s) => s.copyWith(provider: v, model: '')),
          onModelChanged: (v) => onChanged((s) => s.copyWith(model: v)),
          modelLabel: 'Model',
        ),
        const SizedBox(height: 4),
        Text(
          subtitle,
          style: context.aText.bodySmall?.copyWith(color: colors.textTertiary),
        ),
        const SizedBox(height: 8),
        _TemperatureSlider(
          value: settings.temperature,
          enabled: selectedModel == null || !selectedModel.fixedTemperature,
          onChanged: (v) => onChanged((s) => s.copyWith(temperature: v)),
        ),
        if (selectedModel != null && selectedModel.fixedTemperature)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              'This model fixes temperature while thinking is enabled — override ignored.',
              style: context.aText.bodySmall?.copyWith(
                color: colors.textTertiary,
              ),
            ),
          ),
        const SizedBox(height: 8),
        _MaxTokensField(
          value: settings.maxTokens,
          maxAllowed: selectedModel?.maxOutputTokens ?? 0,
          onChanged: (v) => onChanged((s) => s.copyWith(maxTokens: v)),
        ),
        if (selectedModel != null && selectedModel.thinkingMode.isNotEmpty) ...[
          const SizedBox(height: 8),
          _ThinkingControl(
            model: selectedModel,
            settings: settings,
            onChanged: onChanged,
          ),
        ],
      ],
    );
  }
}

/// Renders the reasoning-effort control matching the selected model's
/// thinking capability. Anthropic's two thinking modes are mutually
/// exclusive per model (adaptive vs. extended/manual budget) — showing the
/// wrong control would let a user pick a combination the backend rejects
/// with an HTTP 400, so this always matches [ModelChoice.thinkingMode].
class _ThinkingControl extends StatelessWidget {
  final ModelChoice model;
  final LlmSettings settings;
  final void Function(LlmSettings Function(LlmSettings)) onChanged;

  const _ThinkingControl({
    required this.model,
    required this.settings,
    required this.onChanged,
  });

  bool get _supportsAdaptive =>
      model.thinkingMode == 'adaptive' || model.thinkingMode == 'both';
  bool get _supportsExtended =>
      model.thinkingMode == 'extended' || model.thinkingMode == 'both';

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    // "both" (Claude 4.6-generation): default to the adaptive control,
    // since extended is deprecated on those models.
    final showAdaptive = _supportsAdaptive;
    final showExtended = !showAdaptive && _supportsExtended;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          model.thinkingDefault
              ? 'Thinking (always on for this model)'
              : 'Thinking',
          style: context.aText.bodySmall?.copyWith(color: colors.textSecondary),
        ),
        const SizedBox(height: 4),
        if (showAdaptive)
          _Dropdown<String>(
            label: 'Reasoning effort',
            value: settings.thinkingEffort,
            items: [
              const DropdownMenuItem(value: '', child: Text('Default')),
              ...model.effortLevels.map(
                (e) => DropdownMenuItem(value: e, child: Text(e)),
              ),
            ],
            onChanged: (v) => onChanged(
              (s) =>
                  s.copyWith(thinkingMode: 'adaptive', thinkingEffort: v ?? ''),
            ),
          )
        else if (showExtended)
          _ThinkingBudgetSlider(
            budget: settings.thinkingBudget,
            maxTokens: settings.maxTokens > 0
                ? settings.maxTokens
                : model.maxOutputTokens,
            onChanged: (v) => onChanged(
              (s) => s.copyWith(thinkingMode: 'extended', thinkingBudget: v),
            ),
          ),
      ],
    );
  }
}

class _ThinkingBudgetSlider extends StatelessWidget {
  final int budget; // 0 = default (provider picks a budget)
  final int maxTokens;
  final ValueChanged<int> onChanged;

  const _ThinkingBudgetSlider({
    required this.budget,
    required this.maxTokens,
    required this.onChanged,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final cap = maxTokens > 0 ? maxTokens - 1 : 16000;
    final effective = budget > 0 ? budget.clamp(0, cap) : (cap / 2).round();
    return Row(
      children: [
        Text(
          'Thinking budget',
          style: context.aText.bodySmall?.copyWith(color: colors.textSecondary),
        ),
        Expanded(
          child: Slider(
            value: effective.toDouble(),
            min: 0,
            max: cap.toDouble(),
            divisions: 20,
            label: budget == 0 ? 'Default' : '$effective tokens',
            onChanged: (v) => onChanged(v.round()),
          ),
        ),
        SizedBox(
          width: 72,
          child: Text(
            budget == 0 ? 'Default' : '$effective tok',
            textAlign: TextAlign.end,
            style: context.aText.bodySmall?.copyWith(
              color: colors.textTertiary,
            ),
          ),
        ),
      ],
    );
  }
}

class _MaxTokensField extends StatefulWidget {
  final int value; // 0 = default
  final int maxAllowed; // 0 = no known cap
  final ValueChanged<int> onChanged;

  const _MaxTokensField({
    required this.value,
    required this.maxAllowed,
    required this.onChanged,
  });

  @override
  State<_MaxTokensField> createState() => _MaxTokensFieldState();
}

class _MaxTokensFieldState extends State<_MaxTokensField> {
  late final TextEditingController _controller;

  @override
  void initState() {
    super.initState();
    _controller = TextEditingController(
      text: widget.value == 0 ? '' : '${widget.value}',
    );
  }

  @override
  void didUpdateWidget(covariant _MaxTokensField oldWidget) {
    super.didUpdateWidget(oldWidget);
    final text = widget.value == 0 ? '' : '${widget.value}';
    if (_controller.text != text) _controller.text = text;
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final hint = widget.maxAllowed > 0
        ? 'Default (max ${widget.maxAllowed})'
        : 'Default';
    return TextField(
      controller: _controller,
      keyboardType: TextInputType.number,
      decoration: InputDecoration(
        labelText: 'Max output tokens',
        hintText: hint,
        isDense: true,
        border: const OutlineInputBorder(),
      ),
      onChanged: (v) => widget.onChanged(int.tryParse(v) ?? 0),
    );
  }
}

/// One stage's provider + model (+ voice, for TTS) pickers.
class _StageSection extends StatelessWidget {
  final String title;
  final IconData icon;
  final StageOptions stage;
  final String selectedProvider;
  final String selectedModel;
  final String? selectedVoice;
  final String modelLabel;
  final ValueChanged<String> onProviderChanged;
  final ValueChanged<String> onModelChanged;
  final ValueChanged<String>? onVoiceChanged;

  const _StageSection({
    required this.title,
    required this.icon,
    required this.stage,
    required this.selectedProvider,
    required this.selectedModel,
    required this.modelLabel,
    required this.onProviderChanged,
    required this.onModelChanged,
    this.selectedVoice,
    this.onVoiceChanged,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final effectiveProviderId = selectedProvider.isNotEmpty
        ? selectedProvider
        : stage.defaultProvider;
    final provider = stage.providers.firstWhere(
      (p) => p.id == effectiveProviderId,
      orElse: () => stage.providers.isNotEmpty
          ? stage.providers.first
          : const ProviderOption(id: '', label: 'None'),
    );
    final defaultProviderLabel = _labelForProvider(
      stage.providers,
      stage.defaultProvider,
    );
    final modelDefaultLabel = provider.defaultModelLabel;
    final voiceDefaultLabel = provider.defaultVoiceLabel;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Icon(icon, size: 18, color: colors.accent),
            const SizedBox(width: 8),
            Text(
              title,
              style: context.aText.titleSmall?.copyWith(
                color: colors.textSecondary,
              ),
            ),
          ],
        ),
        const SizedBox(height: 8),
        _Dropdown<String>(
          label: 'Provider',
          // Bound to the raw (possibly-empty) selection, not the resolved
          // effective provider — otherwise "Default" is never shown as
          // selected once a deployment default exists, making it look like
          // the user explicitly chose that provider.
          value: selectedProvider,
          items: [
            DropdownMenuItem(
              value: '',
              child: Text(
                defaultProviderLabel != null
                    ? 'Default ($defaultProviderLabel)'
                    : 'Default',
              ),
            ),
            ...stage.providers.map(
              (p) => DropdownMenuItem(
                value: p.id,
                enabled: p.available,
                child: Text(_providerMenuLabel(p)),
              ),
            ),
          ],
          onChanged: (v) => onProviderChanged(v ?? ''),
        ),
        if (provider.models.isNotEmpty) ...[
          const SizedBox(height: 8),
          _Dropdown<String>(
            key: ValueKey('model-${provider.id}'),
            label: modelLabel,
            value: selectedModel,
            items: [
              DropdownMenuItem(
                value: '',
                child: Text(
                  modelDefaultLabel != null
                      ? 'Default ($modelDefaultLabel)'
                      : 'Default',
                ),
              ),
              ...provider.models.map(
                (m) => DropdownMenuItem(value: m.id, child: Text(m.label)),
              ),
            ],
            onChanged: (v) => onModelChanged(v ?? ''),
          ),
        ],
        if (onVoiceChanged != null && provider.voices.isNotEmpty) ...[
          const SizedBox(height: 8),
          _Dropdown<String>(
            key: ValueKey('voice-${provider.id}'),
            label: 'Voice',
            value: selectedVoice ?? '',
            items: [
              DropdownMenuItem(
                value: '',
                child: Text(
                  voiceDefaultLabel != null
                      ? 'Default ($voiceDefaultLabel)'
                      : 'Default',
                ),
              ),
              ...provider.voices.map(
                (v) => DropdownMenuItem(value: v.id, child: Text(v.label)),
              ),
            ],
            onChanged: (v) => onVoiceChanged!(v ?? ''),
          ),
        ],
        if (provider.billing == 'exhausted') ...[
          const SizedBox(height: 8),
          Text(
            provider.billingDetail.isNotEmpty
                ? '${provider.label} is out of credits. ${provider.billingDetail}'
                : '${provider.label} is out of credits.',
            style: context.aText.bodySmall?.copyWith(color: colors.warning),
          ),
        ],
      ],
    );
  }

  static String? _labelForProvider(List<ProviderOption> providers, String id) {
    for (final p in providers) {
      if (p.id == id) return p.label;
    }
    return null;
  }
}

class _Dropdown<T> extends StatelessWidget {
  final String label;
  final T value;
  final List<DropdownMenuItem<T>> items;
  final ValueChanged<T?> onChanged;

  const _Dropdown({
    super.key,
    required this.label,
    required this.value,
    required this.items,
    required this.onChanged,
  });

  @override
  Widget build(BuildContext context) {
    return DropdownButtonFormField<T>(
      initialValue: value,
      decoration: InputDecoration(
        labelText: label,
        isDense: true,
        border: const OutlineInputBorder(),
      ),
      items: items,
      onChanged: onChanged,
    );
  }
}

class _TemperatureSlider extends StatelessWidget {
  final double value;
  final bool enabled;
  final ValueChanged<double> onChanged;
  const _TemperatureSlider({
    required this.value,
    required this.onChanged,
    this.enabled = true,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Row(
      children: [
        Text(
          'Temperature',
          style: context.aText.bodySmall?.copyWith(color: colors.textSecondary),
        ),
        Expanded(
          child: Slider(
            value: value.clamp(0, 2),
            min: 0,
            max: 2,
            divisions: 20,
            label: value == 0 ? 'Default' : value.toStringAsFixed(1),
            onChanged: enabled ? onChanged : null,
          ),
        ),
        SizedBox(
          width: 56,
          child: Text(
            value == 0 ? 'Default' : value.toStringAsFixed(1),
            textAlign: TextAlign.end,
            style: context.aText.bodySmall?.copyWith(
              color: colors.textTertiary,
            ),
          ),
        ),
      ],
    );
  }
}

class _EndSilenceSlider extends StatelessWidget {
  final int frames; // 0 = default
  final int defaultFrames;
  final ValueChanged<int> onChanged;

  const _EndSilenceSlider({
    required this.frames,
    required this.defaultFrames,
    required this.onChanged,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    // 20ms per frame; allow roughly 0.3s–2.0s of trailing silence.
    final effective = frames > 0 ? frames : defaultFrames;
    return Row(
      children: [
        Text(
          'End-silence',
          style: context.aText.bodySmall?.copyWith(color: colors.textSecondary),
        ),
        Expanded(
          child: Slider(
            value: effective.clamp(15, 100).toDouble(),
            min: 15,
            max: 100,
            divisions: 17,
            label: '${(effective * 20 / 1000).toStringAsFixed(1)}s',
            onChanged: (v) => onChanged(v.round()),
          ),
        ),
        SizedBox(
          width: 56,
          child: Text(
            frames == 0
                ? 'Default'
                : '${(effective * 20 / 1000).toStringAsFixed(1)}s',
            textAlign: TextAlign.end,
            style: context.aText.bodySmall?.copyWith(
              color: colors.textTertiary,
            ),
          ),
        ),
      ],
    );
  }
}
