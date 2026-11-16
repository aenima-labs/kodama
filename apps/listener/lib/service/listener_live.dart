import 'dart:async';
import 'dart:typed_data';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/client.dart';

import 'listener_gate.dart';

/// A clip of the donor's story the agent chose to show while answering.
class RevealCard {
  const RevealCard({
    required this.path,
    required this.caption,
    this.sourceLabel = '',
  });

  factory RevealCard.fromJson(Map<String, dynamic> json) => RevealCard(
    path: json['path'] as String? ?? '',
    caption: json['caption'] as String? ?? '',
    sourceLabel: json['source_label'] as String? ?? '',
  );

  final String path;
  final String caption;
  final String sourceLabel;
}

/// Listener-only live data riding the shared [sessionProvider]: the reveal
/// cards (`reveal.transcript_clip`) the agent shows while it answers.
/// Cleared when the session ends.
class ListenerLiveNotifier extends Notifier<List<RevealCard>> {
  @override
  List<RevealCard> build() {
    final session = ref.read(sessionProvider.notifier);
    final sub = session.messages.listen((message) {
      if (message.type == 'agent.held') return; // heldSpeechProvider
      if (message.type == 'reveal.photo') return; // revealPhotoProvider
      if (message.type == 'reveal.tour') return; // revealTourProvider
      if (message.type != 'reveal.transcript_clip') {
        session.log('Unhandled data message type: ${message.type}');
        return;
      }
      final card = RevealCard.fromJson(message.json);
      session.log('Reveal card: ${card.caption}');
      state = [...state, card];
    });
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      prev,
      next,
    ) {
      if (next == AgentState.idle && prev != AgentState.idle) {
        state = const [];
      }
    });
    ref.onDispose(() => unawaited(sub.cancel()));
    return const [];
  }
}

final revealCardsProvider =
    NotifierProvider<ListenerLiveNotifier, List<RevealCard>>(
      ListenerLiveNotifier.new,
    );

/// A family photo the guide's cited page names, ready to show: the bytes and
/// the caption the donor gave it.
class RevealPhoto {
  const RevealPhoto({
    required this.file,
    required this.year,
    required this.caption,
    required this.bytes,
  });

  final String file;
  final String year;
  final String caption;
  final Uint8List bytes;
}

/// Loads the photo a `reveal.photo` message names and keeps it on screen
/// until the listener dismisses it, another photo replaces it, or the
/// presence is locked. It stays when a session ends and the next begins. A
/// photo that fails to load is logged and skipped; the conversation goes on.
class RevealPhotoNotifier extends Notifier<RevealPhoto?> {
  @override
  RevealPhoto? build() {
    final session = ref.read(sessionProvider.notifier);
    final sub = session.messages.listen((message) {
      if (message.type != 'reveal.photo') return;
      unawaited(_load(message.json));
    });
    ref.listen<ListenerGate>(listenerGateProvider.select((s) => s.gate), (
      prev,
      next,
    ) {
      if (next == ListenerGate.locked) state = null;
    });
    ref.onDispose(() => unawaited(sub.cancel()));
    return null;
  }

  /// The listener put the photo away.
  void dismiss() => state = null;

  Future<void> _load(Map<String, dynamic> json) async {
    final session = ref.read(sessionProvider.notifier);
    final file = json['file'] as String? ?? '';
    final sess = ref.read(sessionProvider);
    final backend = sess.selectedBackend;
    final baseUrl =
        sess.apiUrl ??
        (backend?.kind == BackendKind.fixed ? backend!.baseUrl : null);
    final token = resolvedBearerToken(backend, ref.read(sessionTokenProvider));
    if (file.isEmpty ||
        baseUrl == null ||
        baseUrl.isEmpty ||
        token.isEmpty ||
        sess.presenceSlug.isEmpty) {
      return;
    }
    try {
      final bytes = await ApiService.fetchPhoto(
        baseUrl: baseUrl,
        bearerToken: token,
        presenceSlug: sess.presenceSlug,
        file: file,
      );
      session.log('Photo: $file');
      state = RevealPhoto(
        file: file,
        year: json['year'] as String? ?? '',
        caption: json['caption'] as String? ?? '',
        bytes: bytes,
      );
    } catch (e) {
      session.log('Photo $file did not load: $e');
    }
  }
}

final revealPhotoProvider = NotifierProvider<RevealPhotoNotifier, RevealPhoto?>(
  RevealPhotoNotifier.new,
);

/// One beat of the "how it works" tour: the layer it shows (L3 down to L0),
/// its name, where it is in the tour and the lines to read on screen.
class RevealTour {
  const RevealTour({
    required this.layer,
    required this.name,
    required this.beat,
    required this.of,
    required this.lines,
  });

  /// Reads a `reveal.tour` message. The backend sends every field as a
  /// string; lines are separated by newlines.
  factory RevealTour.fromJson(Map<String, dynamic> json) {
    String str(String key) => '${json[key] ?? ''}'.trim();
    return RevealTour(
      layer: str('layer'),
      name: str('name'),
      beat: int.tryParse(str('beat')) ?? 0,
      of: int.tryParse(str('of')) ?? 0,
      lines: str('lines')
          .split('\n')
          .map((l) => l.trim())
          .where((l) => l.isNotEmpty)
          .toList(),
    );
  }

  final String layer;
  final String name;
  final int beat;
  final int of;
  final List<String> lines;
}

/// The tour card on screen: each `reveal.tour` beat replaces it, and
/// `{"clear": "true"}` (the listener asked something else), the end of the
/// session or the lock takes it away.
class RevealTourNotifier extends Notifier<RevealTour?> {
  @override
  RevealTour? build() {
    final session = ref.read(sessionProvider.notifier);
    final sub = session.messages.listen((message) {
      if (message.type != 'reveal.tour') return;
      final json = message.json;
      if ('${json['clear'] ?? ''}' == 'true') {
        state = null;
        return;
      }
      final tour = RevealTour.fromJson(json);
      if (tour.layer.isEmpty) return;
      session.log('Tour: ${tour.layer} ${tour.name} (${tour.beat}/${tour.of})');
      state = tour;
    });
    ref.listen<AgentState>(sessionProvider.select((s) => s.agentState), (
      prev,
      next,
    ) {
      if (next == AgentState.idle && prev != AgentState.idle) state = null;
    });
    ref.listen<ListenerGate>(listenerGateProvider.select((s) => s.gate), (
      prev,
      next,
    ) {
      if (next == ListenerGate.locked) state = null;
    });
    ref.onDispose(() => unawaited(sub.cancel()));
    return null;
  }
}

final revealTourProvider = NotifierProvider<RevealTourNotifier, RevealTour?>(
  RevealTourNotifier.new,
);
