import 'dart:async';
import 'dart:typed_data';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter_markdown/flutter_markdown.dart';
import 'package:image_picker/image_picker.dart';

import '../service/wiki_service.dart';

// ---------------------------------------------------------------------------
// Main Screen
// ---------------------------------------------------------------------------

/// WikiScreen shows a two-panel layout:
/// - Left: file tree (wiki/ and raw/) with section headers.
/// - Right: markdown viewer for the selected file OR media gallery.
class WikiScreen extends StatefulWidget {
  final WikiService wikiService;

  const WikiScreen({super.key, required this.wikiService});

  @override
  State<WikiScreen> createState() => _WikiScreenState();
}

class _WikiScreenState extends State<WikiScreen>
    with SingleTickerProviderStateMixin {
  late final TabController _tabs;

  List<WikiFileEntry> _tree = [];
  List<MediaItem> _media = [];
  bool _loadingTree = true;
  bool _loadingMedia = false;
  String? _error;

  WikiFileEntry? _selectedFile;
  String? _fileContent;
  bool _loadingFile = false;

  Timer? _syncTimer;

  @override
  void initState() {
    super.initState();
    _tabs = TabController(length: 2, vsync: this);
    _refresh();
    // Poll every 30 s so files synced by the maintainer agent appear automatically.
    _syncTimer = Timer.periodic(const Duration(seconds: 30), (_) => _refresh());
  }

  @override
  void dispose() {
    _syncTimer?.cancel();
    _tabs.dispose();
    super.dispose();
  }

  Future<void> _refresh() async {
    try {
      final tree = await widget.wikiService.fetchTree();
      final media = await widget.wikiService.fetchMedia();
      if (mounted) {
        setState(() {
          _tree = tree;
          _media = media;
          _loadingTree = false;
          _error = null;
        });
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          _loadingTree = false;
          _error = e.toString();
        });
      }
    }
  }

  Future<void> _selectFile(WikiFileEntry entry) async {
    setState(() {
      _selectedFile = entry;
      _loadingFile = true;
      _fileContent = null;
    });
    try {
      final content = await widget.wikiService.fetchFileContent(entry.path);
      if (mounted) {
        setState(() {
          _fileContent = content;
          _loadingFile = false;
        });
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          _fileContent = 'Error loading file: $e';
          _loadingFile = false;
        });
      }
    }
  }

  Future<void> _uploadFile() async {
    final result = await FilePicker.pickFiles(
      type: FileType.any,
      allowMultiple: false,
      withData: true,
    );
    if (result == null || result.files.isEmpty) return;
    final picked = result.files.first;
    final bytes = picked.bytes;
    if (bytes == null) return;
    await _doUpload(
      bytes: bytes,
      filename: picked.name,
      mimeType: 'application/octet-stream',
    );
  }

  Future<void> _uploadImage() async {
    final picker = ImagePicker();
    final image = await picker.pickImage(source: ImageSource.gallery);
    if (image == null) return;
    final bytes = await image.readAsBytes();
    final filename = image.name.isEmpty ? 'photo.jpg' : image.name;
    await _doUpload(
      bytes: bytes,
      filename: filename,
      mimeType: 'image/jpeg',
    );
  }

  Future<void> _doUpload({
    required Uint8List bytes,
    required String filename,
    required String mimeType,
  }) async {
    setState(() => _loadingMedia = true);
    try {
      await widget.wikiService.uploadMedia(
        filename: filename,
        mimeType: mimeType,
        bytes: bytes,
      );
      await _refresh();
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Uploaded $filename')),
        );
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Upload failed: $e')),
        );
      }
    } finally {
      if (mounted) setState(() => _loadingMedia = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;

    return Scaffold(
      appBar: AppBar(
        title: const Text('Knowledge Base'),
        actions: [
          IconButton(
            icon: const Icon(Icons.refresh),
            tooltip: 'Refresh',
            onPressed: _refresh,
          ),
        ],
        bottom: TabBar(
          controller: _tabs,
          tabs: const [
            Tab(icon: Icon(Icons.folder_open), text: 'Wiki'),
            Tab(icon: Icon(Icons.photo_library), text: 'Media'),
          ],
        ),
      ),
      body: TabBarView(
        controller: _tabs,
        children: [
          _buildWikiTab(colors),
          _buildMediaTab(colors),
        ],
      ),
    );
  }

  Widget _buildWikiTab(AenimaColors colors) {
    if (_loadingTree) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.error_outline, color: colors.error, size: 48),
            const SizedBox(height: 8),
            Text(_error!, style: TextStyle(color: colors.error)),
            const SizedBox(height: 16),
            ElevatedButton.icon(
              onPressed: _refresh,
              icon: const Icon(Icons.refresh),
              label: const Text('Retry'),
            ),
          ],
        ),
      );
    }

    if (_tree.isEmpty) {
      return const Center(child: Text('No wiki files yet.'));
    }

    // Group by section.
    final wikiFiles = _tree.where((e) => e.section == 'wiki').toList();
    final rawFiles = _tree.where((e) => e.section == 'raw').toList();

    return Row(
      children: [
        // File tree sidebar.
        SizedBox(
          width: 220,
          child: Material(
            elevation: 2,
            child: ListView(
              children: [
                if (wikiFiles.isNotEmpty) ...[
                  _sectionHeader('Wiki', colors),
                  ...wikiFiles.map((e) => _fileListTile(e, colors)),
                ],
                if (rawFiles.isNotEmpty) ...[
                  _sectionHeader('Raw / Transcripts', colors),
                  ...rawFiles.map((e) => _fileListTile(e, colors)),
                ],
              ],
            ),
          ),
        ),
        // Content viewer.
        Expanded(
          child: _buildFileViewer(colors),
        ),
      ],
    );
  }

  Widget _sectionHeader(String title, AenimaColors colors) => Container(
        padding: const EdgeInsets.fromLTRB(12, 16, 12, 4),
        child: Text(
          title.toUpperCase(),
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w600,
            color: colors.textTertiary,
            letterSpacing: 0.8,
          ),
        ),
      );

  Widget _fileListTile(WikiFileEntry entry, AenimaColors colors) {
    final selected = _selectedFile?.path == entry.path;
    final name = entry.path.split('/').last;
    return ListTile(
      dense: true,
      selected: selected,
      selectedTileColor: colors.accent.withValues(alpha: 0.08),
        leading: Icon(
        name.endsWith('.md') ? Icons.article_outlined : Icons.insert_drive_file,
        size: 18,
        color: selected ? colors.accent : colors.textTertiary,
      ),
      title: Text(
        name,
        style: TextStyle(
          fontSize: 13,
          color: selected ? colors.accent : colors.textPrimary,
          fontWeight: selected ? FontWeight.w600 : FontWeight.normal,
        ),
      ),
      onTap: () => _selectFile(entry),
    );
  }

  Widget _buildFileViewer(AenimaColors colors) {
    if (_selectedFile == null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.article_outlined, size: 64, color: colors.textTertiary),
            const SizedBox(height: 12),
            Text(
              'Select a file to view',
              style: TextStyle(color: colors.textTertiary),
            ),
          ],
        ),
      );
    }
    if (_loadingFile) {
      return const Center(child: CircularProgressIndicator());
    }
    final content = _fileContent ?? '';
    final isMarkdown = _selectedFile!.path.endsWith('.md');

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.all(12),
          child: Text(
            _selectedFile!.path,
            style: const TextStyle(fontSize: 11, fontFamily: 'monospace'),
          ),
        ),
        const Divider(height: 1),
        Expanded(
          child: isMarkdown
              ? Markdown(
                  data: content,
                  padding: const EdgeInsets.all(16),
                )
              : SingleChildScrollView(
                  padding: const EdgeInsets.all(16),
                  child: Text(
                    content,
                    style: const TextStyle(fontFamily: 'monospace', fontSize: 13),
                  ),
                ),
        ),
      ],
    );
  }

  Widget _buildMediaTab(AenimaColors colors) {
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.all(12),
          child: Row(
            children: [
              ElevatedButton.icon(
                onPressed: _loadingMedia ? null : _uploadImage,
                icon: const Icon(Icons.add_photo_alternate),
                label: const Text('Photo'),
              ),
              const SizedBox(width: 8),
              OutlinedButton.icon(
                onPressed: _loadingMedia ? null : _uploadFile,
                icon: const Icon(Icons.upload_file),
                label: const Text('File'),
              ),
              if (_loadingMedia) ...[
                const SizedBox(width: 12),
                const SizedBox(
                    width: 20, height: 20, child: CircularProgressIndicator()),
              ],
            ],
          ),
        ),
        const Divider(height: 1),
        Expanded(
          child: _media.isEmpty
              ? Center(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(Icons.photo_library_outlined,
                          size: 64, color: colors.textTertiary),
                      const SizedBox(height: 12),
                      Text('No media uploaded yet.',
                          style: TextStyle(color: colors.textTertiary)),
                    ],
                  ),
                )
              : GridView.builder(
                  padding: const EdgeInsets.all(12),
                  gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
                    maxCrossAxisExtent: 160,
                    mainAxisSpacing: 8,
                    crossAxisSpacing: 8,
                  ),
                  itemCount: _media.length,
                  itemBuilder: (ctx, i) => _buildMediaCard(_media[i], colors),
                ),
        ),
      ],
    );
  }

  Widget _buildMediaCard(MediaItem item, AenimaColors colors) {
    final isImage = item.mimeType.startsWith('image/');
    return Card(
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: [
          Expanded(
            child: Container(
              color: colors.surface,
              child: Center(
                child: Icon(
                  isImage ? Icons.image : Icons.insert_drive_file,
                  size: 40,
                  color: colors.accent,
                ),
              ),
            ),
          ),
          Padding(
            padding: const EdgeInsets.all(6),
            child: Text(
              item.filename.isEmpty ? item.id.substring(0, 8) : item.filename,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontSize: 11),
            ),
          ),
        ],
      ),
    );
  }
}
