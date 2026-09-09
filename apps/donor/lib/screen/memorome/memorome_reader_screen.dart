import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../../service/memorome_service.dart';

/// Fullscreen, content-first reader for a single compiled/raw file.
///
/// Chrome is kept minimal so the rendered markdown gets maximum space. A
/// menu button in the app bar toggles a slide-in side drawer listing every
/// file, so the donor can jump between files without navigating back to the
/// browser and back in again.
class MemoromeReaderScreen extends StatefulWidget {
  final MemoromeService memoromeService;
  final List<MemoromeFileEntry> allFiles;
  final MemoromeFileEntry initialFile;

  const MemoromeReaderScreen({
    super.key,
    required this.memoromeService,
    required this.allFiles,
    required this.initialFile,
  });

  @override
  State<MemoromeReaderScreen> createState() => _MemoromeReaderScreenState();
}

class _MemoromeReaderScreenState extends State<MemoromeReaderScreen> {
  late MemoromeFileEntry _current;
  String? _content;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _current = widget.initialFile;
    _load(_current);
  }

  Future<void> _load(MemoromeFileEntry entry) async {
    setState(() {
      _current = entry;
      _loading = true;
      _error = null;
      _content = null;
    });
    try {
      final content = await widget.memoromeService.fetchFileContent(entry.path);
      if (!mounted) return;
      setState(() {
        _content = content;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  void _select(MemoromeFileEntry entry) {
    Navigator.of(context).pop(); // close the drawer
    if (entry.path != _current.path) _load(entry);
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final name = _current.path.split('/').last;

    return Scaffold(
      backgroundColor: colors.background,
      appBar: AppBar(
        title: Text(
          name,
          style: context.aText.titleMedium?.copyWith(color: colors.textPrimary),
          overflow: TextOverflow.ellipsis,
        ),
        actions: [
          Builder(
            builder: (ctx) => IconButton(
              icon: const Icon(Icons.menu),
              tooltip: 'Switch file',
              onPressed: () => Scaffold.of(ctx).openEndDrawer(),
            ),
          ),
        ],
      ),
      endDrawer: Drawer(
        width: 300,
        child: _FileDrawer(
          files: widget.allFiles,
          current: _current,
          onSelect: _select,
        ),
      ),
      body: _buildBody(colors),
    );
  }

  Widget _buildBody(AenimaColors colors) {
    if (_loading) {
      return const ALoadingView(label: 'Loading file…');
    }
    if (_error != null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: () => _load(_current),
      );
    }

    final content = _content ?? '';
    final isMarkdown = _current.path.endsWith('.md');

    return SingleChildScrollView(
      padding: const EdgeInsets.all(ASpacing.xl),
      child: isMarkdown
          ? AMarkdown(data: content)
          : SelectableText(
              content,
              style: context.aText.bodySmall?.copyWith(
                color: colors.textPrimary,
                fontFamily: 'monospace',
                height: 1.5,
              ),
            ),
    );
  }
}

class _FileDrawer extends StatelessWidget {
  final List<MemoromeFileEntry> files;
  final MemoromeFileEntry current;
  final ValueChanged<MemoromeFileEntry> onSelect;

  const _FileDrawer({
    required this.files,
    required this.current,
    required this.onSelect,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final compiledFiles = files.where((e) => e.section == 'compiled').toList();
    final rawFiles = files.where((e) => e.section == 'raw').toList();

    return SafeArea(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.all(ASpacing.lg),
            child: Text(
              'All files',
              style: context.aText.titleMedium?.copyWith(color: colors.textPrimary),
            ),
          ),
          Divider(height: 1, color: colors.separator),
          Expanded(
            child: ListView(
              children: [
                if (compiledFiles.isNotEmpty) ..._section('Compiled', compiledFiles, colors),
                if (rawFiles.isNotEmpty) ..._section('Raw / Transcripts', rawFiles, colors),
              ],
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> _section(String title, List<MemoromeFileEntry> entries, AenimaColors colors) {
    return [
      Padding(
        padding: const EdgeInsets.fromLTRB(ASpacing.lg, ASpacing.md, ASpacing.lg, ASpacing.xs),
        child: Text(
          title.toUpperCase(),
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w600,
            color: colors.textTertiary,
            letterSpacing: 0.8,
          ),
        ),
      ),
      for (final e in entries) _tile(e, colors),
    ];
  }

  Widget _tile(MemoromeFileEntry entry, AenimaColors colors) {
    final selected = entry.path == current.path;
    return ListTile(
      dense: true,
      selected: selected,
      selectedTileColor: colors.accent.withValues(alpha: 0.08),
      leading: Icon(
        entry.path.endsWith('.md') ? Icons.article_outlined : Icons.insert_drive_file_outlined,
        size: 18,
        color: selected ? colors.accent : colors.textTertiary,
      ),
      title: Text(
        entry.path,
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          fontSize: 13,
          color: selected ? colors.accent : colors.textPrimary,
          fontWeight: selected ? FontWeight.w600 : FontWeight.normal,
        ),
      ),
      onTap: () => onSelect(entry),
    );
  }
}
