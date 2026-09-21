import 'package:flutter_test/flutter_test.dart';
import 'package:kodama_donor/service/memorome_links.dart';

void main() {
  const files = [
    'compiled/index.md',
    'compiled/entities/aino-karvonen.md',
    'compiled/events/meeting-aino.md',
    'compiled/events/summer-cottage.md',
    'compiled/kodama/index.md',
    'compiled/kodama/synthesis/current.md',
    'raw/transcripts/session-1.md',
  ];

  test('relative href from index', () {
    expect(
      resolveMemoromeHref(
        'entities/aino-karvonen.md',
        'compiled/index.md',
        files,
      ),
      'compiled/entities/aino-karvonen.md',
    );
  });

  test('parent-relative href from a leaf', () {
    expect(
      resolveMemoromeHref(
        '../entities/aino-karvonen.md',
        'compiled/events/meeting-aino.md',
        files,
      ),
      'compiled/entities/aino-karvonen.md',
    );
  });

  test('presence-root compiled path (frontmatter links.to)', () {
    expect(
      resolveMemoromeHref(
        'compiled/events/summer-cottage.md',
        'compiled/events/meeting-aino.md',
        files,
      ),
      'compiled/events/summer-cottage.md',
    );
  });

  test('directory-style kodama/ becomes kodama/index.md', () {
    expect(
      resolveMemoromeHref('kodama/', 'compiled/index.md', files),
      'compiled/kodama/index.md',
    );
  });

  test('strips fragments', () {
    expect(
      resolveMemoromeHref(
        'entities/aino-karvonen.md#top',
        'compiled/index.md',
        files,
      ),
      'compiled/entities/aino-karvonen.md',
    );
  });

  test('http hrefs are ignored', () {
    expect(isExternalMemoromeHref('https://example.com/x'), isTrue);
    expect(
      resolveMemoromeHref('https://example.com/x', 'compiled/index.md', files),
      isNull,
    );
  });

  test('unknown target is null', () {
    expect(
      resolveMemoromeHref('entities/missing.md', 'compiled/index.md', files),
      isNull,
    );
  });

  test('subjectIndexPath', () {
    expect(subjectIndexPath('compiled/events/x.md'), 'compiled/index.md');
    expect(
      subjectIndexPath('compiled/kodama/entities/x.md'),
      'compiled/kodama/index.md',
    );
    expect(subjectIndexPath('raw/transcripts/s.md'), isNull);
  });
}
