import 'memorome_service.dart';

/// A node in a hierarchical memorome file tree, built by folding the flat
/// [MemoromeFileEntry] list (paths like `entities/mother.md`) returned by the
/// backend into real folders and files.
class MemoromeTreeNode {
  const MemoromeTreeNode({
    required this.name,
    required this.path,
    this.entry,
    this.children = const [],
  });

  /// Leaf/segment name (e.g. `mother.md` or `entities`).
  final String name;

  /// Full path relative to the presence root (e.g. `entities/mother.md`).
  final String path;

  /// Set only for file nodes — the underlying entry metadata.
  final MemoromeFileEntry? entry;

  /// Child nodes — empty for files, populated for folders.
  final List<MemoromeTreeNode> children;

  bool get isFolder => entry == null;
  bool get isFile => entry != null;

  /// Total number of file leaves under this node (or 1 if this is a file).
  int get fileCount =>
      isFile ? 1 : children.fold(0, (sum, c) => sum + c.fileCount);
}

/// Folds a flat list of [MemoromeFileEntry] into a nested folder/file tree.
/// Folders sort before files; both sort alphabetically (case-insensitive).
///
/// When [skipPrefix] is set (e.g. `compiled` or `raw`), that first path
/// segment is omitted from the displayed folders so a synthetic section
/// root does not nest `compiled/compiled/...`.
List<MemoromeTreeNode> buildMemoromeTree(
  List<MemoromeFileEntry> entries, {
  String skipPrefix = '',
}) {
  final root = _MutableNode('', '');
  for (final e in entries) {
    var segments = e.path.split('/').where((s) => s.isNotEmpty).toList();
    if (skipPrefix.isNotEmpty &&
        segments.isNotEmpty &&
        segments.first == skipPrefix) {
      segments = segments.sublist(1);
    }
    if (segments.isEmpty) continue;
    var current = root;
    for (var i = 0; i < segments.length; i++) {
      final seg = segments[i];
      final path = [
        if (skipPrefix.isNotEmpty) skipPrefix,
        ...segments.sublist(0, i + 1),
      ].join('/');
      current = current.children.putIfAbsent(
        seg,
        () => _MutableNode(seg, path),
      );
      if (i == segments.length - 1) current.entry = e;
    }
  }
  return _sortedChildren(root);
}

/// Depth-first list of every file leaf in [nodes], in display order — used
/// by the reader's side drawer and next/previous file navigation.
List<MemoromeTreeNode> flattenMemoromeFiles(List<MemoromeTreeNode> nodes) {
  final out = <MemoromeTreeNode>[];
  for (final node in nodes) {
    if (node.isFile) {
      out.add(node);
    } else {
      out.addAll(flattenMemoromeFiles(node.children));
    }
  }
  return out;
}

class _MutableNode {
  _MutableNode(this.name, this.path);
  final String name;
  final String path;
  MemoromeFileEntry? entry;
  final Map<String, _MutableNode> children = {};
}

List<MemoromeTreeNode> _sortedChildren(_MutableNode node) {
  final list =
      node.children.values
          .map(
            (c) => MemoromeTreeNode(
              name: c.name,
              path: c.path,
              entry: c.entry,
              children: _sortedChildren(c),
            ),
          )
          .toList()
        ..sort((a, b) {
          if (a.isFolder != b.isFolder) return a.isFolder ? -1 : 1;
          return a.name.toLowerCase().compareTo(b.name.toLowerCase());
        });
  return list;
}
