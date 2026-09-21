import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_donor/service/memorome_frontmatter.dart';

void main() {
  test('splits yaml frontmatter from the body', () {
    const raw = '''
---
title: Meeting Aino
tags: [event, family]
status: unverified
importance: high
importance_context: "How he met Aino"
sources: [raw/transcripts/session-1.md]
links:
  - to: compiled/events/summer-cottage.md
    kind: recalled_with
    importance: high
revisions:
  - date: 2025-01-01
    from: old
    to: new
    why: looking back
updated: 2025-01-01
---

# Meeting Aino

Elias met Aino.
''';
    final parsed = parseMemoromeMarkdown(raw);
    expect(parsed.body.trimLeft(), startsWith('# Meeting Aino'));
    final fm = parsed.frontmatter!;
    expect(fm.title, 'Meeting Aino');
    expect(fm.tags, ['event', 'family']);
    expect(fm.status, 'unverified');
    expect(fm.importance, 'high');
    expect(fm.sources, ['raw/transcripts/session-1.md']);
    expect(fm.links, hasLength(1));
    expect(fm.links.first.to, 'compiled/events/summer-cottage.md');
    expect(fm.links.first.kind, 'recalled_with');
    expect(fm.revisions, hasLength(1));
    expect(fm.revisions.first.from, 'old');
    expect(fm.hasChrome, isTrue);
  });

  test('pages without a fence keep the full body', () {
    const raw = '# Log\n\nAn entry.\n';
    final parsed = parseMemoromeMarkdown(raw);
    expect(parsed.frontmatter, isNull);
    expect(parsed.body, raw);
  });

  test('yaml that cannot parse leaves the file intact', () {
    const raw = '---\nfoo: "unterminated\n---\n# Body\n';
    final parsed = parseMemoromeMarkdown(raw);
    expect(parsed.body, raw);
    expect(parsed.frontmatter, isNull);
  });
}
