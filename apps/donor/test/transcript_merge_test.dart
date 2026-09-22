import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_core/client.dart';
import 'package:kodama_donor/screen/transcript_merge.dart';

void main() {
  final t0 = DateTime.utc(2026, 9, 22, 14, 0, 0);
  final t1 = t0.add(const Duration(seconds: 5));
  final t2 = t0.add(const Duration(seconds: 10));

  StoredTranscriptLine stored(
    String text,
    DateTime time, {
    String role = 'donor',
  }) {
    return StoredTranscriptLine(
      id: text,
      sessionId: 'session-new',
      role: role,
      text: text,
      time: time,
    );
  }

  TranscriptLine live(String text, DateTime time, {String role = 'user'}) {
    return TranscriptLine(time, role, text);
  }

  test('overlap marks the stored session as current and adds nothing', () {
    final merged = mergeTranscriptHistory(
      history: [
        stored('hello', t0),
        stored('hi', t1, role: 'agent'),
      ],
      live: [
        live('hello', t0),
        live('hi', t1, role: 'agent'),
      ],
    );

    expect(merged.lines.map((l) => l.text), ['hello', 'hi']);
    expect(merged.currentSessionId, 'session-new');
  });

  test('unsaved tail joins the newest stored session', () {
    final merged = mergeTranscriptHistory(
      history: [
        stored('hello', t0),
        stored('hi', t1, role: 'agent'),
      ],
      live: [
        live('hello', t0),
        live('hi', t1, role: 'agent'),
        live('more', t2),
      ],
    );

    expect(merged.lines.map((l) => l.text), ['hello', 'hi', 'more']);
    expect(merged.lines.last.sessionId, 'session-new');
    expect(merged.currentSessionId, 'session-new');
  });

  test('no overlap opens a separate live session', () {
    final merged = mergeTranscriptHistory(
      history: [stored('earlier', t0)],
      live: [live('brand new', t2)],
    );

    expect(merged.lines.map((l) => l.sessionId), [
      'session-new',
      liveTranscriptSessionId,
    ]);
    expect(merged.lines.last.text, 'brand new');
    expect(merged.currentSessionId, liveTranscriptSessionId);
  });

  test('a later repeat of the same text stays in the tail', () {
    final merged = mergeTranscriptHistory(
      history: [stored('yes', t0)],
      live: [live('yes', t0), live('yes', t0.add(const Duration(seconds: 20)))],
    );

    expect(merged.lines.map((l) => l.text), ['yes', 'yes']);
    expect(merged.lines.last.sessionId, 'session-new');
    expect(merged.currentSessionId, 'session-new');
  });

  test('live lines older than the match are left for older pages', () {
    final merged = mergeTranscriptHistory(
      history: [stored('b', t1), stored('c', t2)],
      live: [live('a', t0), live('b', t1), live('c', t2)],
    );

    expect(merged.lines.map((l) => l.text), ['b', 'c']);
    expect(merged.currentSessionId, 'session-new');
  });
}
