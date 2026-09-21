import 'dart:convert';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

/// MemoromeFileEntry mirrors the Go API response for a single compiled/raw file.
class MemoromeFileEntry {
  final String path;
  final String section; // "compiled" or "raw"
  final int sizeBytes;
  final DateTime modified;

  const MemoromeFileEntry({
    required this.path,
    required this.section,
    required this.sizeBytes,
    required this.modified,
  });

  factory MemoromeFileEntry.fromJson(Map<String, dynamic> j) =>
      MemoromeFileEntry(
        path: j['path'] as String,
        section: j['section'] as String,
        sizeBytes: (j['size_bytes'] as num).toInt(),
        modified: DateTime.parse(j['modified'] as String),
      );

  String get basename => path.split('/').last;
}

/// MediaItem mirrors the Go API response for a media upload record.
class MediaItem {
  final String id;
  final String uri;
  final String mimeType;
  final String filename;
  final String storedName;
  final String description;
  final int sizeBytes;
  final DateTime createdAt;

  const MediaItem({
    required this.id,
    required this.uri,
    required this.mimeType,
    required this.filename,
    this.storedName = '',
    this.description = '',
    required this.sizeBytes,
    required this.createdAt,
  });

  factory MediaItem.fromJson(Map<String, dynamic> j) => MediaItem(
    id: j['ID'] as String? ?? j['id'] as String? ?? '',
    uri: j['URI'] as String? ?? j['uri'] as String? ?? '',
    mimeType: j['MimeType'] as String? ?? j['mime_type'] as String? ?? '',
    filename: j['Filename'] as String? ?? j['filename'] as String? ?? '',
    storedName: j['StoredName'] as String? ?? j['stored_name'] as String? ?? '',
    description:
        j['Description'] as String? ?? j['description'] as String? ?? '',
    sizeBytes: (j['SizeBytes'] as num? ?? j['size_bytes'] as num? ?? 0).toInt(),
    createdAt:
        DateTime.tryParse(
          j['CreatedAt'] as String? ?? j['created_at'] as String? ?? '',
        ) ??
        DateTime.now(),
  );

  String get diskName => storedName.isNotEmpty ? storedName : filename;
}

class MediaStagingItem {
  final String id;
  final String filename;
  final String mimeType;
  final String relPath;
  final int sizeBytes;

  const MediaStagingItem({
    required this.id,
    required this.filename,
    required this.mimeType,
    required this.relPath,
    required this.sizeBytes,
  });

  factory MediaStagingItem.fromJson(Map<String, dynamic> j) => MediaStagingItem(
    id: j['id'] as String? ?? '',
    filename: j['filename'] as String? ?? '',
    mimeType: j['mime_type'] as String? ?? '',
    relPath: j['rel_path'] as String? ?? '',
    sizeBytes: (j['size_bytes'] as num? ?? 0).toInt(),
  );

  bool get isImage => mimeType.startsWith('image/');
  bool get isVideo => mimeType.startsWith('video/');
}

class MediaAnalysisItem {
  final String id;
  final String filename;
  final String caption;
  final String people;
  final String place;
  final String time;
  final bool nudge;

  const MediaAnalysisItem({
    required this.id,
    required this.filename,
    this.caption = '',
    this.people = '',
    this.place = '',
    this.time = '',
    this.nudge = false,
  });

  factory MediaAnalysisItem.fromJson(Map<String, dynamic> j) =>
      MediaAnalysisItem(
        id: j['id'] as String? ?? '',
        filename: j['filename'] as String? ?? '',
        caption: j['caption'] as String? ?? '',
        people: j['people'] as String? ?? '',
        place: j['place'] as String? ?? '',
        time: j['time'] as String? ?? '',
        nudge: j['nudge'] as bool? ?? false,
      );
}

class MediaAnalysis {
  final String status;
  final String reason;
  final bool nudge;
  final String summary;
  final List<MediaAnalysisItem> items;

  const MediaAnalysis({
    required this.status,
    this.reason = '',
    this.nudge = false,
    this.summary = '',
    this.items = const [],
  });

  factory MediaAnalysis.fromJson(Map<String, dynamic> j) => MediaAnalysis(
    status: j['status'] as String? ?? '',
    reason: j['reason'] as String? ?? '',
    nudge: j['nudge'] as bool? ?? false,
    summary: j['summary'] as String? ?? '',
    items: (j['items'] as List<dynamic>? ?? [])
        .cast<Map<String, dynamic>>()
        .map(MediaAnalysisItem.fromJson)
        .toList(),
  );
}

class MediaStagingBatch {
  final String id;
  final String status;
  final String description;
  final MediaAnalysis? analysis;
  final List<MediaStagingItem> items;

  const MediaStagingBatch({
    required this.id,
    required this.status,
    this.description = '',
    this.analysis,
    this.items = const [],
  });

  factory MediaStagingBatch.fromJson(Map<String, dynamic> j) {
    MediaAnalysis? analysis;
    final raw = j['analysis'];
    if (raw is Map<String, dynamic>) {
      analysis = MediaAnalysis.fromJson(raw);
    }
    return MediaStagingBatch(
      id: j['id'] as String? ?? '',
      status: j['status'] as String? ?? '',
      description: j['description'] as String? ?? '',
      analysis: analysis,
      items: (j['items'] as List<dynamic>? ?? [])
          .cast<Map<String, dynamic>>()
          .map(MediaStagingItem.fromJson)
          .toList(),
    );
  }

  bool get analysisReady => status == 'ready' || status == 'skipped';
}

bool isImagePath(String path) {
  final n = path.toLowerCase();
  return n.endsWith('.jpg') ||
      n.endsWith('.jpeg') ||
      n.endsWith('.png') ||
      n.endsWith('.gif') ||
      n.endsWith('.webp') ||
      n.endsWith('.heic') ||
      n.endsWith('.heif') ||
      n.endsWith('.bmp');
}

bool isVideoPath(String path) {
  final n = path.toLowerCase();
  return n.endsWith('.mp4') ||
      n.endsWith('.mov') ||
      n.endsWith('.m4v') ||
      n.endsWith('.webm') ||
      n.endsWith('.avi');
}

bool isMediaPath(String path) => isImagePath(path) || isVideoPath(path);

/// MemoromeService communicates with the backend memorome/media REST API.
class MemoromeService {
  final String baseUrl;
  final String bearerToken;
  final String presenceSlug;
  final http.Client _client;

  MemoromeService({
    required this.baseUrl,
    required this.bearerToken,
    required this.presenceSlug,
    http.Client? httpClient,
  }) : _client = httpClient ?? http.Client();

  Map<String, String> get _headers => {'Authorization': 'Bearer $bearerToken'};

  Map<String, String> get authHeaders => _headers;

  Uri fileUri(String path) => Uri.parse(
    '$baseUrl/v1/memoromes/$presenceSlug/file?path=${Uri.encodeComponent(path)}',
  );

  Uri mediaFileUri(MediaItem item) => fileUri('raw/media/${item.diskName}');

  Future<List<MemoromeFileEntry>> fetchTree() async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/tree');
    final resp = await _client.get(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('Memorome tree failed: ${resp.statusCode}');
    }
    final list = jsonDecode(resp.body) as List<dynamic>;
    return list
        .cast<Map<String, dynamic>>()
        .map(MemoromeFileEntry.fromJson)
        .toList();
  }

  Future<String> fetchFileContent(String path) async {
    final resp = await _client.get(fileUri(path), headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('File fetch failed: ${resp.statusCode}');
    }
    return resp.body;
  }

  Future<List<MediaItem>> fetchMedia() async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/media');
    final resp = await _client.get(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('Media list failed: ${resp.statusCode}');
    }
    final list = jsonDecode(resp.body) as List<dynamic>;
    return list.cast<Map<String, dynamic>>().map(MediaItem.fromJson).toList();
  }

  Future<MediaItem> uploadMedia({
    required String filename,
    required String mimeType,
    required Uint8List bytes,
    String description = '',
  }) async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/media');
    final request = http.MultipartRequest('POST', uri)
      ..headers.addAll(_headers)
      ..files.add(
        http.MultipartFile.fromBytes('file', bytes, filename: filename),
      );
    if (description.isNotEmpty) {
      request.fields['description'] = description;
    }
    final streamed = await _client.send(request);
    final resp = await http.Response.fromStream(streamed);
    if (resp.statusCode != 201) {
      throw Exception('Upload failed: ${resp.statusCode} ${resp.body}');
    }
    return MediaItem.fromJson(jsonDecode(resp.body) as Map<String, dynamic>);
  }

  Future<MediaStagingBatch> createStaging({
    required List<({String filename, String mimeType, Uint8List bytes})> files,
    String description = '',
  }) async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/media/staging');
    final request = http.MultipartRequest('POST', uri)
      ..headers.addAll(_headers);
    if (description.isNotEmpty) {
      request.fields['description'] = description;
    }
    for (final f in files) {
      request.files.add(
        http.MultipartFile.fromBytes('file', f.bytes, filename: f.filename),
      );
    }
    final streamed = await _client.send(request);
    final resp = await http.Response.fromStream(streamed);
    if (resp.statusCode != 201) {
      throw Exception('Staging create failed: ${resp.statusCode} ${resp.body}');
    }
    return MediaStagingBatch.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<MediaStagingBatch> fetchStaging(String id) async {
    final uri = Uri.parse(
      '$baseUrl/v1/memoromes/$presenceSlug/media/staging/$id',
    );
    final resp = await _client.get(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('Staging fetch failed: ${resp.statusCode}');
    }
    return MediaStagingBatch.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<MediaStagingBatch> patchStaging({
    required String id,
    required String description,
  }) async {
    final uri = Uri.parse(
      '$baseUrl/v1/memoromes/$presenceSlug/media/staging/$id',
    );
    final resp = await _client.patch(
      uri,
      headers: {..._headers, 'Content-Type': 'application/json'},
      body: jsonEncode({'description': description}),
    );
    if (resp.statusCode != 200) {
      throw Exception('Staging patch failed: ${resp.statusCode}');
    }
    return MediaStagingBatch.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<MediaStagingBatch> addStagingFiles({
    required String id,
    required List<({String filename, String mimeType, Uint8List bytes})> files,
  }) async {
    final uri = Uri.parse(
      '$baseUrl/v1/memoromes/$presenceSlug/media/staging/$id/files',
    );
    final request = http.MultipartRequest('POST', uri)
      ..headers.addAll(_headers);
    for (final f in files) {
      request.files.add(
        http.MultipartFile.fromBytes('file', f.bytes, filename: f.filename),
      );
    }
    final streamed = await _client.send(request);
    final resp = await http.Response.fromStream(streamed);
    if (resp.statusCode != 200) {
      throw Exception('Staging add failed: ${resp.statusCode} ${resp.body}');
    }
    return MediaStagingBatch.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<MediaStagingBatch> removeStagingItem({
    required String id,
    required String itemId,
  }) async {
    final uri = Uri.parse(
      '$baseUrl/v1/memoromes/$presenceSlug/media/staging/$id/items/$itemId',
    );
    final resp = await _client.delete(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('Staging remove failed: ${resp.statusCode}');
    }
    return MediaStagingBatch.fromJson(
      jsonDecode(resp.body) as Map<String, dynamic>,
    );
  }

  Future<List<MediaItem>> commitStaging({
    required String id,
    String description = '',
  }) async {
    final uri = Uri.parse(
      '$baseUrl/v1/memoromes/$presenceSlug/media/staging/$id/commit',
    );
    final resp = await _client.post(
      uri,
      headers: {..._headers, 'Content-Type': 'application/json'},
      body: jsonEncode({'description': description}),
    );
    if (resp.statusCode != 201) {
      throw Exception('Staging commit failed: ${resp.statusCode} ${resp.body}');
    }
    final list = jsonDecode(resp.body) as List<dynamic>;
    return list.cast<Map<String, dynamic>>().map(MediaItem.fromJson).toList();
  }

  Future<void> deleteStaging(String id) async {
    final uri = Uri.parse(
      '$baseUrl/v1/memoromes/$presenceSlug/media/staging/$id',
    );
    final resp = await _client.delete(uri, headers: _headers);
    if (resp.statusCode != 204 && resp.statusCode != 200) {
      throw Exception('Staging delete failed: ${resp.statusCode}');
    }
  }
}
