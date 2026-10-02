import 'dart:async';
import 'dart:typed_data';

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:image_picker/image_picker.dart';

import '../../service/memorome_service.dart';
import '../donor_screen.dart' show DonorNotifier, donorProvider;

/// Review picked photos/videos, optionally describe them, then confirm ingest.
class MediaStagingScreen extends ConsumerStatefulWidget {
  final MemoromeService memoromeService;
  final List<XFile> initialFiles;

  const MediaStagingScreen({
    super.key,
    required this.memoromeService,
    required this.initialFiles,
  });

  @override
  ConsumerState<MediaStagingScreen> createState() => _MediaStagingScreenState();
}

class _PendingFile {
  _PendingFile({required this.file, required this.bytes});

  final XFile file;
  final Uint8List bytes;
  String? itemId;

  String get name =>
      file.name.isNotEmpty ? file.name : file.path.split('/').last;
  bool get isVideo => isVideoPath(name);
}

class _MediaStagingScreenState extends ConsumerState<MediaStagingScreen> {
  final _description = TextEditingController();
  final List<_PendingFile> _files = [];
  MediaStagingBatch? _batch;
  bool _uploading = true;
  bool _committing = false;
  bool _donorEditedDescription = false;
  String? _error;
  Timer? _poll;
  late final DonorNotifier _voice;
  bool _didPrefill = false;
  bool _committed = false;

  @override
  void initState() {
    super.initState();
    _voice = ref.read(donorProvider.notifier);
    _description.addListener(() {
      if (_description.text.isNotEmpty) _donorEditedDescription = true;
    });
    Future.microtask(_bootstrap);
  }

  @override
  void dispose() {
    _poll?.cancel();
    _description.dispose();
    if (!_committed) {
      final id = _batch?.id;
      if (id != null) {
        unawaited(widget.memoromeService.deleteStaging(id));
      }
    }
    unawaited(_voice.clearMediaFocus());
    super.dispose();
  }

  Future<void> _bootstrap() async {
    try {
      for (final f in widget.initialFiles) {
        _files.add(_PendingFile(file: f, bytes: await f.readAsBytes()));
      }
      if (!mounted) return;
      await _createBatch();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _uploading = false;
        _error = e.toString();
      });
    }
  }

  Future<void> _createBatch() async {
    setState(() {
      _uploading = true;
      _error = null;
    });
    final batch = await widget.memoromeService.createStaging(
      files: [
        for (final f in _files)
          (
            filename: f.name,
            mimeType: f.file.mimeType ?? _guessMime(f.name),
            bytes: f.bytes,
          ),
      ],
      description: _description.text.trim(),
    );
    for (var i = 0; i < _files.length && i < batch.items.length; i++) {
      _files[i].itemId = batch.items[i].id;
    }
    if (!mounted) return;
    setState(() {
      _batch = batch;
      _uploading = false;
    });
    _publishFocus(nudge: false);
    _startPoll();
  }

  void _startPoll() {
    _poll?.cancel();
    _poll = Timer.periodic(const Duration(seconds: 2), (_) => _refreshBatch());
    _refreshBatch();
  }

  Future<void> _refreshBatch() async {
    final id = _batch?.id;
    if (id == null) return;
    try {
      final batch = await widget.memoromeService.fetchStaging(id);
      if (!mounted) return;
      final becameReady =
          !(_batch?.analysisReady ?? false) && batch.analysisReady;
      setState(() => _batch = batch);
      if (!_donorEditedDescription &&
          _description.text.isEmpty &&
          (batch.analysis?.summary ?? '').isNotEmpty) {
        _description.text = batch.analysis!.summary;
        _didPrefill = true;
      }
      if (becameReady) {
        _poll?.cancel();
        _publishFocus(nudge: batch.analysis?.nudge ?? false);
      }
    } catch (_) {
      // Keep polling; a transient error should not eject the donor.
    }
  }

  Future<void> _publishFocus({required bool nudge}) async {
    final analysis = _batch?.analysis;
    await _voice.publishMediaFocus(
      filenames: _files.map((f) => f.name).toList(),
      text: _description.text.trim(),
      analysis: analysis?.summary ?? '',
      nudge: nudge,
    );
  }

  Future<void> _addMore() async {
    final picker = ImagePicker();
    final picked = await picker.pickMultipleMedia();
    if (!mounted || picked.isEmpty) return;
    final extra = <_PendingFile>[];
    for (final f in picked) {
      final name = f.name.isNotEmpty ? f.name : f.path;
      if (!isMediaPath(name)) continue;
      extra.add(_PendingFile(file: f, bytes: await f.readAsBytes()));
    }
    if (extra.isEmpty) return;
    final id = _batch?.id;
    if (id == null) {
      setState(() => _files.addAll(extra));
      return;
    }
    setState(() => _uploading = true);
    try {
      final batch = await widget.memoromeService.addStagingFiles(
        id: id,
        files: [
          for (final f in extra)
            (
              filename: f.name,
              mimeType: f.file.mimeType ?? _guessMime(f.name),
              bytes: f.bytes,
            ),
        ],
      );
      extra.asMap().forEach((i, f) {
        final offset = _files.length + i;
        if (offset < batch.items.length) {
          f.itemId = batch.items[offset].id;
        }
      });
      if (!mounted) return;
      setState(() {
        _files.addAll(extra);
        _batch = batch;
        _uploading = false;
      });
      _publishFocus(nudge: false);
      _startPoll();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _uploading = false;
        _error = e.toString();
      });
    }
  }

  Future<void> _removeAt(int index) async {
    final pending = _files[index];
    final id = _batch?.id;
    final itemId = pending.itemId;
    if (id != null && itemId != null) {
      try {
        final batch = await widget.memoromeService.removeStagingItem(
          id: id,
          itemId: itemId,
        );
        if (!mounted) return;
        setState(() {
          _files.removeAt(index);
          _batch = batch;
        });
        _publishFocus(nudge: false);
        _startPoll();
        return;
      } catch (e) {
        if (!mounted) return;
        setState(() => _error = e.toString());
        return;
      }
    }
    setState(() => _files.removeAt(index));
  }

  Future<void> _confirm() async {
    final id = _batch?.id;
    if (id == null) return;
    setState(() => _committing = true);
    try {
      final desc = _description.text.trim();
      if (desc.isNotEmpty) {
        await widget.memoromeService.patchStaging(id: id, description: desc);
      }
      await widget.memoromeService.commitStaging(id: id, description: desc);
      _committed = true;
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _committing = false;
        _error = e.toString();
      });
    }
  }

  Future<void> _cancel() async {
    final id = _batch?.id;
    if (id != null) {
      try {
        await widget.memoromeService.deleteStaging(id);
      } catch (_) {}
    }
    _committed = true;
    if (!mounted) return;
    Navigator.of(context).pop(false);
  }

  String _guessMime(String name) {
    if (isVideoPath(name)) return 'video/mp4';
    if (name.toLowerCase().endsWith('.png')) return 'image/png';
    return 'image/jpeg';
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final analysis = _batch?.analysis;
    final looking = _batch != null && !_batch!.analysisReady;

    return Scaffold(
      backgroundColor: Colors.transparent,
      appBar: AppBar(
        title: const Text('Review upload'),
        leading: IconButton(
          icon: const Icon(Icons.close),
          tooltip: 'Cancel',
          onPressed: _committing ? null : _cancel,
        ),
      ),
      body: Column(
        children: [
          if (_error != null)
            Padding(
              padding: const EdgeInsets.all(ASpacing.md),
              child: Text(
                _error!,
                style: context.aText.bodySmall?.copyWith(color: colors.error),
              ),
            ),
          if (looking) const LinearProgressIndicator(minHeight: 2),
          Expanded(
            child: ListView(
              padding: const EdgeInsets.all(ASpacing.md),
              children: [
                SizedBox(
                  height: 180,
                  child: ListView.separated(
                    scrollDirection: Axis.horizontal,
                    itemCount: _files.length + 1,
                    separatorBuilder: (_, __) =>
                        const SizedBox(width: ASpacing.sm),
                    itemBuilder: (ctx, i) {
                      if (i == _files.length) {
                        return APressable(
                          onTap: _uploading ? null : _addMore,
                          semanticLabel: 'Add more',
                          child: Container(
                            width: 120,
                            decoration: BoxDecoration(
                              color: colors.surface,
                              borderRadius: BorderRadius.circular(12),
                            ),
                            child: Column(
                              mainAxisAlignment: MainAxisAlignment.center,
                              children: [
                                Icon(Icons.add, color: colors.accent),
                                const SizedBox(height: ASpacing.xs),
                                Text(
                                  'Add more',
                                  style: context.aText.labelSmall,
                                ),
                              ],
                            ),
                          ),
                        );
                      }
                      final f = _files[i];
                      return Stack(
                        children: [
                          ClipRRect(
                            borderRadius: BorderRadius.circular(12),
                            child: SizedBox(
                              width: 160,
                              height: 180,
                              child: f.isVideo
                                  ? ColoredBox(
                                      color: colors.surface,
                                      child: const Center(
                                        child: Icon(
                                          Icons.videocam_outlined,
                                          size: 36,
                                        ),
                                      ),
                                    )
                                  : Image.memory(f.bytes, fit: BoxFit.cover),
                            ),
                          ),
                          Positioned(
                            top: 4,
                            right: 4,
                            child: IconButton.filledTonal(
                              iconSize: 18,
                              onPressed: _committing
                                  ? null
                                  : () => _removeAt(i),
                              icon: const Icon(Icons.close),
                            ),
                          ),
                        ],
                      );
                    },
                  ),
                ),
                const SizedBox(height: ASpacing.lg),
                Text(
                  looking
                      ? 'Looking at these…'
                      : analysis?.status == 'skipped'
                      ? 'Kodama will ask you about these.'
                      : (analysis?.summary.isNotEmpty == true
                            ? analysis!.summary
                            : 'Add a note if you like.'),
                  style: context.aText.bodySmall?.copyWith(
                    color: colors.textSecondary,
                  ),
                ),
                const SizedBox(height: ASpacing.md),
                TextField(
                  controller: _description,
                  minLines: 3,
                  maxLines: 6,
                  onChanged: (_) {
                    _donorEditedDescription =
                        !_didPrefill ||
                        _description.text != (analysis?.summary ?? '');
                    _publishFocus(nudge: false);
                  },
                  decoration: const InputDecoration(
                    labelText: 'What are these?',
                    hintText: 'Who is this, when was it, why does it matter…',
                    border: OutlineInputBorder(),
                  ),
                ),
              ],
            ),
          ),
          SafeArea(
            child: Padding(
              padding: const EdgeInsets.all(ASpacing.md),
              child: Row(
                children: [
                  Expanded(
                    child: AButton(
                      label: 'Cancel',
                      variant: AButtonVariant.outlined,
                      onPressed: _committing ? null : _cancel,
                    ),
                  ),
                  const SizedBox(width: ASpacing.sm),
                  Expanded(
                    child: AButton(
                      label: 'Add to story',
                      loading: _committing || _uploading,
                      onPressed:
                          (_batch == null || _files.isEmpty || _committing)
                          ? null
                          : _confirm,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}
