import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';

import 'onboarding_service.dart';

/// Donor-only live session data riding the shared [sessionProvider]: the
/// onboarding step the agent is on, and the self-portrait / media focus the
/// donor's panes report back so the agent does not talk over them.
///
/// Watched by `GlobalSessionOverlay` so it exists before the first session
/// and never misses an `onboarding.progress` message.
class DonorLiveNotifier extends Notifier<OnboardingProgress?> {
  /// Last self-portrait item the form reported, replayed when the room or
  /// agent appears so idle nudges stay suppressed after a race or reconnect.
  final _questionnaireFocus = QuestionnaireFocusCache();

  /// Last media-staging overlay payload, flushed on connect like the form.
  final _mediaFocus = MediaFocusCache();

  SessionNotifier get _session => ref.read(sessionProvider.notifier);

  @override
  OnboardingProgress? build() {
    final session = ref.read(sessionProvider.notifier);
    final subs = <StreamSubscription<Object?>>[
      session.messages.listen(_onMessage),
      session.roomReady.listen((_) {
        unawaited(_flushQuestionnaireFocus());
        unawaited(_flushMediaFocus());
      }),
    ];
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      prev,
      next,
    ) {
      if (next == AgentState.idle && prev != AgentState.idle) state = null;
    });
    ref.onDispose(() {
      for (final sub in subs) {
        unawaited(sub.cancel());
      }
    });
    return null;
  }

  void _onMessage(SessionMessage message) {
    if (message.type != 'onboarding.progress') {
      _session.log('Unhandled data message type: ${message.type}');
      return;
    }
    _session.log(formatOnboardingProgressLog(message.json));
    state = OnboardingProgress.fromJson(message.json);
  }

  /// Tells the backend which self-portrait questionnaire item (if any) is
  /// currently on screen, so the live voice agent — which stays connected
  /// underneath the self-portrait flow — doesn't compete with the donor's
  /// own on-screen progress by proactively raising a new topic, and has
  /// the right context if the donor does speak. See
  /// `docs/api/datachannel.md`'s `questionnaire.focus` entry.
  Future<void> publishQuestionnaireFocus({
    required String ref,
    required String itemId,
    required String text,
  }) async {
    _questionnaireFocus.set(ref: ref, itemId: itemId, text: text);
    await _flushQuestionnaireFocus();
  }

  /// Sent when the donor leaves the self-portrait form (or it has nothing
  /// left to show), so the agent resumes its normal proactive behavior.
  Future<void> clearQuestionnaireFocus() async {
    _questionnaireFocus.clear();
    await _session.publishData('questionnaire', {
      'type': 'questionnaire.clear',
    });
  }

  Future<void> _flushQuestionnaireFocus() async {
    final payload = _questionnaireFocus.payload();
    if (payload == null) return;
    await _session.publishData('questionnaire', payload);
  }

  Future<void> publishMediaFocus({
    required List<String> filenames,
    String text = '',
    String analysis = '',
    bool nudge = false,
  }) async {
    _mediaFocus.set(
      filenames: filenames,
      text: text,
      analysis: analysis,
      nudge: nudge,
    );
    await _flushMediaFocus();
  }

  Future<void> clearMediaFocus() async {
    _mediaFocus.clear();
    await _session.publishData('media', {'type': 'media.clear'});
  }

  Future<void> _flushMediaFocus() async {
    final payload = _mediaFocus.payload();
    if (payload == null) return;
    await _session.publishData('media', payload);
  }
}

final donorLiveProvider =
    NotifierProvider<DonorLiveNotifier, OnboardingProgress?>(
      DonorLiveNotifier.new,
    );

/// Last self-portrait item the donor form reported. Cached even when the
/// LiveKit room is not yet up, then flushed on connect / agent join so idle
/// nudges stay suppressed.
class QuestionnaireFocusCache {
  String? _ref;
  String? _itemId;
  String? _text;

  bool get hasFocus => _ref != null;

  void set({
    required String ref,
    required String itemId,
    required String text,
  }) {
    _ref = ref;
    _itemId = itemId;
    _text = text;
  }

  void clear() {
    _ref = null;
    _itemId = null;
    _text = null;
  }

  Map<String, dynamic>? payload() {
    final ref = _ref;
    if (ref == null) return null;
    return {
      'type': 'questionnaire.focus',
      'ref': ref,
      'item_id': _itemId ?? '',
      'text': _text ?? '',
    };
  }
}

class MediaFocusCache {
  List<String>? _filenames;
  String _text = '';
  String _analysis = '';
  bool _nudge = false;

  bool get hasFocus => _filenames != null;

  void set({
    required List<String> filenames,
    String text = '',
    String analysis = '',
    bool nudge = false,
  }) {
    _filenames = List<String>.from(filenames);
    _text = text;
    _analysis = analysis;
    _nudge = nudge;
  }

  void clear() {
    _filenames = null;
    _text = '';
    _analysis = '';
    _nudge = false;
  }

  Map<String, dynamic>? payload() {
    final names = _filenames;
    if (names == null) return null;
    return {
      'type': 'media.focus',
      'filenames': names,
      'text': _text,
      'analysis': _analysis,
      'nudge': _nudge,
    };
  }
}

/// Formats an `onboarding.progress` data-channel payload for the activity
/// log. Extracted so the wire shape can be unit-tested without a LiveKit
/// connection (see `test/state_model_test.dart`).
String formatOnboardingProgressLog(Map<String, dynamic> json) {
  final complete = json['complete'] == true;
  if (complete) return 'Onboarding — complete';
  final section = json['section'] as String? ?? '';
  final nodeId = json['node_id'] as String? ?? '';
  final ref = json['ref'] as String? ?? '';
  final answered = json['answered'];
  final total = json['total'];
  if (section.isEmpty && nodeId.isEmpty) {
    return 'Onboarding — in progress';
  }
  final loc = [
    if (section.isNotEmpty) section,
    if (nodeId.isNotEmpty) nodeId,
  ].join(' / ');
  final bits = <String>[if (loc.isNotEmpty) loc];
  if (ref.isNotEmpty) bits.add(ref);
  if (answered != null && total != null) bits.add('$answered/$total');
  return 'Onboarding — ${bits.join(' · ')}';
}

