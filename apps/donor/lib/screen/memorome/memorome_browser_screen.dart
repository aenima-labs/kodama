import 'dart:async';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/memorome_service.dart';
import '../../service/memorome_tree.dart';
import 'memorome_reader_screen.dart';

/// Fullscreen folder/file browser for the memorome.
///
/// Presents "Compiled" and "Raw / Transcripts" as top-level folders, then lets
/// the donor drill down through nested folders with breadcrumbs to jump back
/// up, mirroring a typical mobile "Files" browsing experience rather than a
/// cramped sidebar tree.
class MemoromeBrowserScreen extends StatefulWidget {
  final MemoromeService memoromeService;

  const MemoromeBrowserScreen({super.key, required this.memoromeService});

  @override
  State<MemoromeBrowserScreen> createState() => _MemoromeBrowserScreenState();
}

class _MemoromeBrowserScreenState extends State<MemoromeBrowserScreen> {
  List<MemoromeTreeNode> _root = [];
  List<MemoromeFileEntry> _flatFiles = [];
  final List<MemoromeTreeNode> _stack = []; // breadcrumb path from root.
  bool _loading = true;
  String? _error;
  Timer? _pollTimer;

  @override
  void initState() {
    super.initState();
    _refresh();
    _pollTimer = Timer.periodic(const Duration(seconds: 30), (_) => _refresh(silent: true));
  }

  @override
  void dispose() {
    _pollTimer?.cancel();
    super.dispose();
  }

  Future<void> _refresh({bool silent = false}) async {
    if (!silent) setState(() => _loading = true);
    try {
      final entries = await widget.memoromeService.fetchTree();
      final compiledFiles = entries.where((e) => e.section == 'compiled').toList();
      final rawFiles = entries.where((e) => e.section == 'raw').toList();
      final tree = [
        MemoromeTreeNode(name: 'Compiled', path: 'compiled', children: buildMemoromeTree(compiledFiles)),
        MemoromeTreeNode(
            name: 'Raw / Transcripts', path: 'raw', children: buildMemoromeTree(rawFiles)),
      ];
      if (!mounted) return;
      setState(() {
        _root = tree;
        _flatFiles = entries;
        _loading = false;
        _error = null;
        _resyncStack();
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        if (!silent) _error = e.toString();
      });
    }
  }

  /// After a refresh, keep the current drill-down position if the same
  /// folder path still exists; otherwise fall back to the deepest still-valid
  /// ancestor (e.g. if a folder was deleted upstream).
  void _resyncStack() {
    if (_stack.isEmpty) return;
    final names = _stack.map((n) => n.name).toList();
    _stack.clear();
    var level = _root;
    for (final name in names) {
      MemoromeTreeNode? match;
      for (final n in level) {
        if (n.isFolder && n.name == name) {
          match = n;
          break;
        }
      }
      if (match == null) break;
      _stack.add(match);
      level = match.children;
    }
  }

  List<MemoromeTreeNode> get _currentChildren =>
      _stack.isEmpty ? _root : _stack.last.children;

  void _openFolder(MemoromeTreeNode node) => setState(() => _stack.add(node));

  void _openFile(MemoromeTreeNode node) {
    Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => MemoromeReaderScreen(
        memoromeService: widget.memoromeService,
        allFiles: _flatFiles,
        initialFile: node.entry!,
      ),
    ));
  }

  void _jumpTo(int index) {
    // index == -1 means root.
    setState(() {
      _stack.removeRange(index + 1, _stack.length);
    });
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        title: const Text('Files'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            tooltip: 'Refresh',
            onPressed: () => _refresh(),
          ),
        ],
        bottom: PreferredSize(
          preferredSize: const Size.fromHeight(40),
          child: _Breadcrumbs(stack: _stack, onJump: _jumpTo),
        ),
      ),
      body: _buildBody(colors),
    );
  }

  Widget _buildBody(AenimaColors colors) {
    if (_loading) {
      return ListView.builder(
        itemCount: 6,
        itemBuilder: (_, __) => const ASkeletonListTile(),
      );
    }
    if (_error != null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: () => _refresh(),
      );
    }

    final children = _currentChildren;
    if (children.isEmpty) {
      return RefreshIndicator(
        onRefresh: _refresh,
        child: ListView(
          children: [
            const SizedBox(height: 120),
            AEmptyState(
              icon: Icons.folder_off_outlined,
              message: _stack.isEmpty ? 'No compiled pages yet.' : 'This folder is empty.',
            ),
          ],
        ),
      );
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: ListView.separated(
        padding: const EdgeInsets.symmetric(vertical: ASpacing.sm),
        itemCount: children.length,
        separatorBuilder: (_, __) => Divider(height: 1, color: colors.separator),
        itemBuilder: (ctx, i) => _NodeTile(
          node: children[i],
          onTap: () {
            final node = children[i];
            if (node.isFolder) {
              _openFolder(node);
            } else {
              _openFile(node);
            }
          },
        ),
      ),
    );
  }
}

class _Breadcrumbs extends StatelessWidget {
  final List<MemoromeTreeNode> stack;
  final ValueChanged<int> onJump;

  const _Breadcrumbs({required this.stack, required this.onJump});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Container(
      height: 40,
      alignment: Alignment.centerLeft,
      padding: const EdgeInsets.symmetric(horizontal: ASpacing.md),
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: Row(
          children: [
            _crumb(context, 'Root', -1, active: stack.isEmpty, colors: colors),
            for (var i = 0; i < stack.length; i++) ...[
              Icon(Icons.chevron_right, size: 16, color: colors.textTertiary),
              _crumb(context, stack[i].name, i,
                  active: i == stack.length - 1, colors: colors),
            ],
          ],
        ),
      ),
    );
  }

  Widget _crumb(BuildContext context, String label, int index,
      {required bool active, required AenimaColors colors}) {
    return APressable(
      onTap: active ? null : () => onJump(index),
      pressedScale: 0.95,
      semanticLabel: label,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: ASpacing.xs, vertical: ASpacing.xs),
        child: Text(
          label,
          style: context.aText.labelMedium?.copyWith(
            color: active ? colors.textPrimary : colors.accent,
            fontWeight: active ? FontWeight.w600 : FontWeight.normal,
          ),
        ),
      ),
    );
  }
}

class _NodeTile extends StatelessWidget {
  final MemoromeTreeNode node;
  final VoidCallback onTap;

  const _NodeTile({required this.node, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final isMarkdown = node.isFile && node.name.endsWith('.md');

    final icon = node.isFolder
        ? Icons.folder
        : isMarkdown
            ? Icons.article_outlined
            : Icons.insert_drive_file_outlined;

    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: ASpacing.lg, vertical: ASpacing.sm),
          child: Row(
            children: [
              Icon(icon, color: node.isFolder ? colors.accent : colors.textTertiary),
              const SizedBox(width: ASpacing.md),
              Expanded(
                child: Text(
                  node.name,
                  style: context.aText.bodyMedium?.copyWith(color: colors.textPrimary),
                ),
              ),
              if (node.isFolder)
                Text(
                  '${node.fileCount}',
                  style: context.aText.labelSmall?.copyWith(color: colors.textTertiary),
                ),
              const SizedBox(width: ASpacing.sm),
              Icon(Icons.chevron_right, size: 18, color: colors.textTertiary),
            ],
          ),
        ),
      ),
    );
  }
}
