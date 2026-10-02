import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:kodama_core/ui.dart';

import '../../service/memorome_frontmatter.dart';
import '../../service/memorome_links.dart';
import '../../service/memorome_service.dart';

/// Fullscreen, content-first reader for a single compiled/raw file.
///
/// Chrome is kept minimal so the rendered markdown gets maximum space. A
/// menu button in the app bar toggles a slide-in side drawer listing every
/// file. In-document markdown links and frontmatter `links:` hop between
/// files without leaving the reader; AppBar back walks that trail first.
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
  final List<MemoromeFileEntry> _history = [];
  String? _content;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _current = widget.initialFile;
    _load(_current);
  }

  Iterable<String> get _paths => widget.allFiles.map((e) => e.path);

  MemoromeFileEntry? _entryFor(String path) {
    for (final e in widget.allFiles) {
      if (e.path == path) return e;
    }
    return null;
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

  void _open(MemoromeFileEntry entry, {bool pushHistory = true}) {
    if (entry.path == _current.path) return;
    if (pushHistory) _history.add(_current);
    _load(entry);
  }

  bool _goBack() {
    if (_history.isEmpty) return false;
    final prev = _history.removeLast();
    _load(prev);
    return true;
  }

  void _selectFromDrawer(MemoromeFileEntry entry) {
    Navigator.of(context).pop();
    _open(entry);
  }

  void _onMarkdownLink(String url, String title) {
    _followHref(url);
  }

  void _followHref(String href) {
    if (isExternalMemoromeHref(href)) return;
    final resolved = resolveMemoromeHref(href, _current.path, _paths);
    if (resolved == null) {
      if (!mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('No memorome page for $href')));
      return;
    }
    final entry = _entryFor(resolved);
    if (entry == null) return;
    _open(entry);
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final name = _current.path.split('/').last;

    return PopScope(
      canPop: _history.isEmpty,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        _goBack();
      },
      child: Scaffold(
        backgroundColor: Colors.transparent,
        appBar: AppBar(
          title: Text(
            name,
            style: context.aText.titleMedium?.copyWith(
              color: colors.textPrimary,
            ),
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
            onSelect: _selectFromDrawer,
          ),
        ),
        body: _buildBody(colors),
      ),
    );
  }

  Widget _buildBody(AenimaColors colors) {
    if (_loading) {
      return const KodamaLoadingView();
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
    if (!isMarkdown) {
      return SingleChildScrollView(
        padding: const EdgeInsets.all(ASpacing.xl),
        child: SelectableText(
          content,
          style: context.aText.bodySmall?.copyWith(
            color: colors.textPrimary,
            fontFamily: 'monospace',
            height: 1.5,
          ),
        ),
      );
    }

    final parsed = parseMemoromeMarkdown(content);
    final base = _current.path.split('/').last;
    final skipChrome = base == 'index.md' || base == 'log.md';
    final fm = skipChrome ? null : parsed.frontmatter;
    final indexPath = subjectIndexPath(_current.path);
    final showIndexChip =
        indexPath != null &&
        indexPath != _current.path &&
        _entryFor(indexPath) != null;

    return SingleChildScrollView(
      padding: const EdgeInsets.all(ASpacing.xl),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (showIndexChip) ...[
            Align(
              alignment: Alignment.centerLeft,
              child: ActionChip(
                avatar: Icon(Icons.list_alt, size: 16, color: colors.accent),
                label: const Text('Index'),
                onPressed: () {
                  final entry = _entryFor(indexPath);
                  if (entry != null) _open(entry);
                },
              ),
            ),
            const SizedBox(height: ASpacing.md),
          ],
          if (fm != null && fm.hasChrome) ...[
            _FrontmatterPanel(frontmatter: fm, onHref: _followHref),
            const SizedBox(height: ASpacing.lg),
          ],
          AMarkdown(data: parsed.body, onLinkTap: _onMarkdownLink),
        ],
      ),
    );
  }
}

class _FrontmatterPanel extends StatelessWidget {
  final MemoromeFrontmatter frontmatter;
  final ValueChanged<String> onHref;

  const _FrontmatterPanel({required this.frontmatter, required this.onHref});

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final text = context.aText;
    final fm = frontmatter;

    final meta = <String>[];
    if (fm.status != null) meta.add(fm.status!);
    if (fm.importance != null) {
      final extra = fm.importanceContext;
      meta.add(
        extra != null && extra.isNotEmpty
            ? '${fm.importance} — $extra'
            : fm.importance!,
      );
    }
    if (fm.asserted != null) meta.add('asserted ${fm.asserted}');
    if (fm.validFrom != null || fm.validTo != null) {
      meta.add('valid ${fm.validFrom ?? '…'} → ${fm.validTo ?? 'now'}');
    }
    if (fm.updated != null) meta.add('updated ${fm.updated}');

    return ACard(
      padding: const EdgeInsets.all(ASpacing.lg),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (fm.title != null && fm.title!.isNotEmpty)
            Text(
              fm.title!,
              style: text.titleSmall?.copyWith(color: colors.textPrimary),
            ),
          if (fm.tags.isNotEmpty) ...[
            const SizedBox(height: ASpacing.sm),
            Wrap(
              spacing: ASpacing.sm,
              runSpacing: ASpacing.xs,
              children: [
                for (final tag in fm.tags)
                  Chip(
                    label: Text(tag),
                    visualDensity: VisualDensity.compact,
                    materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    padding: EdgeInsets.zero,
                    labelPadding: const EdgeInsets.symmetric(
                      horizontal: ASpacing.sm,
                    ),
                  ),
              ],
            ),
          ],
          if (meta.isNotEmpty) ...[
            const SizedBox(height: ASpacing.sm),
            Text(
              meta.join(' · '),
              style: text.bodySmall?.copyWith(
                color: colors.textSecondary,
                height: 1.4,
              ),
            ),
          ],
          if (fm.sources.isNotEmpty) ...[
            const SizedBox(height: ASpacing.md),
            Text(
              'Sources',
              style: text.labelMedium?.copyWith(color: colors.textSecondary),
            ),
            const SizedBox(height: ASpacing.xs),
            for (final src in fm.sources)
              _LinkRow(label: src, href: src, onHref: onHref),
          ],
          if (fm.links.isNotEmpty) ...[
            const SizedBox(height: ASpacing.md),
            Text(
              'See also',
              style: text.labelMedium?.copyWith(color: colors.textSecondary),
            ),
            const SizedBox(height: ASpacing.xs),
            for (final link in fm.links)
              _LinkRow(label: _linkLabel(link), href: link.to, onHref: onHref),
          ],
          if (fm.revisions.isNotEmpty) ...[
            const SizedBox(height: ASpacing.md),
            Text(
              'Revisions',
              style: text.labelMedium?.copyWith(color: colors.textSecondary),
            ),
            const SizedBox(height: ASpacing.xs),
            for (final rev in fm.revisions)
              Padding(
                padding: const EdgeInsets.only(bottom: ASpacing.xs),
                child: Text(
                  _revisionLine(rev),
                  style: text.bodySmall?.copyWith(
                    color: colors.textSecondary,
                    height: 1.4,
                  ),
                ),
              ),
          ],
        ],
      ),
    );
  }

  static String _linkLabel(MemoromeLink link) {
    final name = link.to.split('/').last.replaceAll('.md', '');
    if (link.kind.isEmpty) return name;
    return '$name (${link.kind})';
  }

  static String _revisionLine(MemoromeRevision rev) {
    final bits = <String>[];
    if (rev.date.isNotEmpty) bits.add(rev.date);
    if (rev.from.isNotEmpty || rev.to.isNotEmpty) {
      bits.add('"${rev.from}" → "${rev.to}"');
    }
    if (rev.why.isNotEmpty) bits.add(rev.why);
    return bits.join(' · ');
  }
}

class _LinkRow extends StatelessWidget {
  final String label;
  final String href;
  final ValueChanged<String> onHref;

  const _LinkRow({
    required this.label,
    required this.href,
    required this.onHref,
  });

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return InkWell(
      onTap: () => onHref(href),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: ASpacing.xs),
        child: Text(
          label,
          style: context.aText.bodyMedium?.copyWith(
            color: colors.accent,
            height: 1.4,
          ),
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
              style: context.aText.titleMedium?.copyWith(
                color: colors.textPrimary,
              ),
            ),
          ),
          Divider(height: 1, color: colors.separator),
          Expanded(
            child: ListView(
              children: [
                if (compiledFiles.isNotEmpty)
                  ..._section('Compiled', compiledFiles, colors),
                if (rawFiles.isNotEmpty)
                  ..._section('Raw / Transcripts', rawFiles, colors),
              ],
            ),
          ),
        ],
      ),
    );
  }

  List<Widget> _section(
    String title,
    List<MemoromeFileEntry> entries,
    AenimaColors colors,
  ) {
    return [
      Padding(
        padding: const EdgeInsets.fromLTRB(
          ASpacing.lg,
          ASpacing.md,
          ASpacing.lg,
          ASpacing.xs,
        ),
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
        entry.path.endsWith('.md')
            ? Icons.article_outlined
            : Icons.insert_drive_file_outlined,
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
