import 'package:kodama_core/client.dart';

/// Session id for a live tail that has not been saved under a real session yet.
const liveTranscriptSessionId = 'live';

/// How far a live line may land after the newest stored turn and still be
/// treated as that turn's echo. A later repeat of the same text is a new line.
const transcriptEchoSkew = Duration(seconds: 3);

/// One line in the transcript pane, stored or live.
class StoredTranscriptLine {
  final String id;
  final String sessionId;
  final String role;
  final String text;
  final DateTime time;

  const StoredTranscriptLine({
    required this.id,
    required this.sessionId,
    required this.role,
    required this.text,
    required this.time,
  });
}

/// History plus the unsaved live tail, and which session is the open one.
class TranscriptMerge {
  final List<StoredTranscriptLine> lines;
  final String? currentSessionId;

  const TranscriptMerge({required this.lines, required this.currentSessionId});
}

/// Aligns the in-memory live transcript to the newest stored page.
///
/// Comparison walks backward by role and text. Only an unmatched suffix of
/// the live list is appended — older live lines are left for older pages.
/// The suffix joins the newest stored session when it overlapped that page;
/// otherwise it opens its own session ([liveTranscriptSessionId]).
TranscriptMerge mergeTranscriptHistory({
  required List<StoredTranscriptLine> history,
  required List<TranscriptLine> live,
}) {
  var i = live.length - 1;
  var j = history.length - 1;
  var unmatched = 0;
  while (i >= 0 && (j < 0 || !_same(history[j], live[i]))) {
    unmatched++;
    i--;
  }
  var matched = 0;
  while (i >= 0 && j >= 0 && _same(history[j], live[i])) {
    matched++;
    i--;
    j--;
  }
  final overlapped = matched > 0;

  if (history.isNotEmpty && matched > 0) {
    final newest = history.last.time.add(transcriptEchoSkew);
    while (matched > 0) {
      final line = live[live.length - unmatched - 1];
      if (!line.time.isAfter(newest)) break;
      matched--;
      unmatched++;
    }
  }

  final tail = live.sublist(live.length - unmatched);
  if (tail.isEmpty) {
    return TranscriptMerge(
      lines: List<StoredTranscriptLine>.of(history),
      currentSessionId: overlapped && history.isNotEmpty
          ? history.last.sessionId
          : null,
    );
  }

  final sessionId = overlapped && history.isNotEmpty
      ? history.last.sessionId
      : liveTranscriptSessionId;
  return TranscriptMerge(
    lines: [
      ...history,
      for (final line in tail)
        StoredTranscriptLine(
          id: '',
          sessionId: sessionId,
          role: transcriptRoleKey(line.role),
          text: line.text,
          time: line.time,
        ),
    ],
    currentSessionId: sessionId,
  );
}

/// Donor and listener utterances both render as the human side.
String transcriptRoleKey(String role) => role == 'agent' ? 'agent' : 'user';

bool _same(StoredTranscriptLine stored, TranscriptLine live) {
  return transcriptRoleKey(stored.role) == transcriptRoleKey(live.role) &&
      stored.text == live.text;
}
