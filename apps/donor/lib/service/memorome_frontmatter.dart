import 'package:yaml/yaml.dart';

/// Typed association from page frontmatter `links:`.
class MemoromeLink {
  const MemoromeLink({
    required this.to,
    this.kind = '',
    this.importance = '',
    this.importanceContext = '',
    this.statedBy = '',
    this.cues = const [],
    this.sources = const [],
  });

  final String to;
  final String kind;
  final String importance;
  final String importanceContext;
  final String statedBy;
  final List<String> cues;
  final List<String> sources;
}

/// Compact belief-change row from page frontmatter `revisions:`.
class MemoromeRevision {
  const MemoromeRevision({
    this.date = '',
    this.session = '',
    this.from = '',
    this.to = '',
    this.why = '',
  });

  final String date;
  final String session;
  final String from;
  final String to;
  final String why;
}

/// Structured fields from a compiled page's YAML frontmatter.
class MemoromeFrontmatter {
  const MemoromeFrontmatter({
    this.title,
    this.tags = const [],
    this.status,
    this.importance,
    this.importanceContext,
    this.asserted,
    this.validFrom,
    this.validTo,
    this.updated,
    this.sources = const [],
    this.links = const [],
    this.revisions = const [],
  });

  final String? title;
  final List<String> tags;
  final String? status;
  final String? importance;
  final String? importanceContext;
  final String? asserted;
  final String? validFrom;
  final String? validTo;
  final String? updated;
  final List<String> sources;
  final List<MemoromeLink> links;
  final List<MemoromeRevision> revisions;

  bool get hasChrome =>
      (title != null && title!.isNotEmpty) ||
      tags.isNotEmpty ||
      (status != null && status!.isNotEmpty) ||
      (importance != null && importance!.isNotEmpty) ||
      (asserted != null && asserted!.isNotEmpty) ||
      (validFrom != null && validFrom!.isNotEmpty) ||
      (validTo != null && validTo!.isNotEmpty) ||
      (updated != null && updated!.isNotEmpty) ||
      sources.isNotEmpty ||
      links.isNotEmpty ||
      revisions.isNotEmpty;
}

/// A markdown file split into optional frontmatter and the remaining body.
class ParsedMemoromeMarkdown {
  const ParsedMemoromeMarkdown({this.frontmatter, required this.body});

  final MemoromeFrontmatter? frontmatter;
  final String body;
}

final _frontmatterFence = RegExp(r'^---\r?\n(.*?)\r?\n---\r?\n?', dotAll: true);

/// Split [content] on a leading `---` YAML document. Invalid YAML is treated
/// as no frontmatter so the reader still shows the raw file.
ParsedMemoromeMarkdown parseMemoromeMarkdown(String content) {
  var text = content;
  if (text.startsWith('\uFEFF')) {
    text = text.substring(1);
  }
  final match = _frontmatterFence.firstMatch(text);
  if (match == null) {
    return ParsedMemoromeMarkdown(body: content);
  }
  try {
    final raw = loadYaml(match.group(1)!);
    if (raw is! YamlMap) {
      return ParsedMemoromeMarkdown(body: text.substring(match.end));
    }
    return ParsedMemoromeMarkdown(
      frontmatter: _frontmatterFromMap(_plainMap(raw)),
      body: text.substring(match.end),
    );
  } catch (_) {
    return ParsedMemoromeMarkdown(body: content);
  }
}

MemoromeFrontmatter _frontmatterFromMap(Map<String, dynamic> m) {
  return MemoromeFrontmatter(
    title: _string(m['title']),
    tags: _stringList(m['tags']),
    status: _string(m['status']),
    importance: _string(m['importance']),
    importanceContext: _string(m['importance_context']),
    asserted: _string(m['asserted']),
    validFrom: _string(m['valid_from']),
    validTo: _string(m['valid_to']),
    updated: _string(m['updated']),
    sources: _stringList(m['sources']),
    links: _links(m['links']),
    revisions: _revisions(m['revisions']),
  );
}

String? _string(dynamic v) {
  if (v == null) return null;
  final s = v.toString().trim();
  return s.isEmpty ? null : s;
}

List<String> _stringList(dynamic v) {
  if (v is List) {
    return v
        .map((e) => e.toString().trim())
        .where((s) => s.isNotEmpty)
        .toList();
  }
  if (v is String && v.trim().isNotEmpty) {
    return v
        .split(',')
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();
  }
  return const [];
}

List<MemoromeLink> _links(dynamic v) {
  if (v is! List) return const [];
  final out = <MemoromeLink>[];
  for (final item in v) {
    if (item is! Map) continue;
    final m = <String, dynamic>{
      for (final e in item.entries) e.key.toString(): e.value,
    };
    final to = _string(m['to']);
    if (to == null) continue;
    out.add(
      MemoromeLink(
        to: to,
        kind: _string(m['kind']) ?? '',
        importance: _string(m['importance']) ?? '',
        importanceContext: _string(m['importance_context']) ?? '',
        statedBy: _string(m['stated_by']) ?? '',
        cues: _stringList(m['cues']),
        sources: _stringList(m['sources']),
      ),
    );
  }
  return out;
}

List<MemoromeRevision> _revisions(dynamic v) {
  if (v is! List) return const [];
  final out = <MemoromeRevision>[];
  for (final item in v) {
    if (item is! Map) continue;
    final m = <String, dynamic>{
      for (final e in item.entries) e.key.toString(): e.value,
    };
    out.add(
      MemoromeRevision(
        date: _string(m['date']) ?? '',
        session: _string(m['session']) ?? '',
        from: _string(m['from']) ?? '',
        to: _string(m['to']) ?? '',
        why: _string(m['why']) ?? '',
      ),
    );
  }
  return out;
}

Map<String, dynamic> _plainMap(YamlMap raw) {
  final out = <String, dynamic>{};
  raw.forEach((key, value) {
    out[key.toString()] = _plain(value);
  });
  return out;
}

dynamic _plain(dynamic v) {
  if (v is YamlMap) return _plainMap(v);
  if (v is YamlList) return v.map((e) => _plain(e)).toList();
  return v;
}
