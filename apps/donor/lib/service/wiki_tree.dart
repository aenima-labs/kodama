import 'wiki_service.dart';

/// A node in a hierarchical wiki file tree, built by folding the flat
/// [WikiFileEntry] list (paths like `entities/mother.md`) returned by the
/// backend into real folders and files.
class WikiTreeNode {
  const WikiTreeNode({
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
  final WikiFileEntry? entry;

  /// Child nodes — empty for files, populated for folders.
  final List<WikiTreeNode> children;

  bool get isFolder => entry == null;
  bool get isFile => entry != null;

  /// Total number of file leaves under this node (or 1 if this is a file).
  int get fileCount => isFile
      ? 1
      : children.fold(0, (sum, c) => sum + c.fileCount);
}

/// Folds a flat list of [WikiFileEntry] into a nested folder/file tree.
/// Folders sort before files; both sort alphabetically (case-insensitive).
List<WikiTreeNode> buildWikiTree(List<WikiFileEntry> entries) {
  final root = _MutableNode('', '');
  for (final e in entries) {
    final segments = e.path.split('/').where((s) => s.isNotEmpty).toList();
    if (segments.isEmpty) continue;
    var current = root;
    for (var i = 0; i < segments.length; i++) {
      final seg = segments[i];
      final path = segments.sublist(0, i + 1).join('/');
      current = current.children.putIfAbsent(seg, () => _MutableNode(seg, path));
      if (i == segments.length - 1) current.entry = e;
    }
  }
  return _sortedChildren(root);
}

/// Depth-first list of every file leaf in [nodes], in display order — used
/// by the reader's side drawer and next/previous file navigation.
List<WikiTreeNode> flattenWikiFiles(List<WikiTreeNode> nodes) {
  final out = <WikiTreeNode>[];
  for (final node in nodes) {
    if (node.isFile) {
      out.add(node);
    } else {
      out.addAll(flattenWikiFiles(node.children));
    }
  }
  return out;
}

class _MutableNode {
  _MutableNode(this.name, this.path);
  final String name;
  final String path;
  WikiFileEntry? entry;
  final Map<String, _MutableNode> children = {};
}

List<WikiTreeNode> _sortedChildren(_MutableNode node) {
  final list = node.children.values
      .map((c) => WikiTreeNode(
            name: c.name,
            path: c.path,
            entry: c.entry,
            children: _sortedChildren(c),
          ))
      .toList()
    ..sort((a, b) {
      if (a.isFolder != b.isFolder) return a.isFolder ? -1 : 1;
      return a.name.toLowerCase().compareTo(b.name.toLowerCase());
    });
  return list;
}
