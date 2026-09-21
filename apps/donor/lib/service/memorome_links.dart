/// Resolve and classify in-memorome markdown hrefs for the donor reader.
library;

/// True when [href] should not be treated as a memorome file hop.
bool isExternalMemoromeHref(String href) {
  final u = href.trim().toLowerCase();
  return u.startsWith('http://') ||
      u.startsWith('https://') ||
      u.startsWith('mailto:') ||
      u.startsWith('tel:');
}

/// Presence-root path of the subject catalog for [currentPath].
///
/// Kodama compiled pages hang off `compiled/kodama/index.md`; everything
/// else under `compiled/` uses `compiled/index.md`.
String? subjectIndexPath(String currentPath) {
  final p = _slash(currentPath);
  if (p.startsWith('compiled/kodama/')) {
    return 'compiled/kodama/index.md';
  }
  if (p.startsWith('compiled/')) {
    return 'compiled/index.md';
  }
  return null;
}

/// Join [href] against [currentPath] (presence-root, e.g. `compiled/index.md`)
/// and return the matching entry in [filePaths], or null.
///
/// Handles relative hrefs, `../`, presence-root `compiled/…` / `raw/…`
/// paths (as used in frontmatter `links[].to`), fragments, query strings,
/// and directory-style `kodama/` → `kodama/index.md`.
String? resolveMemoromeHref(
  String href,
  String currentPath,
  Iterable<String> filePaths,
) {
  if (isExternalMemoromeHref(href)) return null;

  var raw = href.trim();
  final hash = raw.indexOf('#');
  if (hash >= 0) raw = raw.substring(0, hash);
  final q = raw.indexOf('?');
  if (q >= 0) raw = raw.substring(0, q);
  raw = _slash(raw);
  if (raw.isEmpty) return null;

  if (raw.endsWith('/')) {
    raw = '${raw}index.md';
  }

  final String candidate;
  if (raw.startsWith('compiled/') || raw.startsWith('raw/')) {
    candidate = _normalize(raw);
  } else {
    final slash = currentPath.lastIndexOf('/');
    final dir = slash >= 0 ? currentPath.substring(0, slash) : '';
    candidate = _normalize(dir.isEmpty ? raw : '$dir/$raw');
  }
  if (candidate.isEmpty) return null;

  for (final p in filePaths) {
    if (p == candidate) return p;
  }
  return null;
}

String _slash(String path) => path.replaceAll('\\', '/');

/// POSIX-style `.` / `..` collapse. Empty or escaping above root yields `''`.
String _normalize(String path) {
  final parts = <String>[];
  for (final seg in _slash(path).split('/')) {
    if (seg.isEmpty || seg == '.') continue;
    if (seg == '..') {
      if (parts.isEmpty) return '';
      parts.removeLast();
      continue;
    }
    parts.add(seg);
  }
  return parts.join('/');
}
