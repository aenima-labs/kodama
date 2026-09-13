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

  factory MemoromeFileEntry.fromJson(Map<String, dynamic> j) => MemoromeFileEntry(
        path: j['path'] as String,
        section: j['section'] as String,
        sizeBytes: (j['size_bytes'] as num).toInt(),
        modified: DateTime.parse(j['modified'] as String),
      );
}

/// MediaItem mirrors the Go API response for a media upload record.
class MediaItem {
  final String id;
  final String uri;
  final String mimeType;
  final String filename;
  final int sizeBytes;
  final DateTime createdAt;

  const MediaItem({
    required this.id,
    required this.uri,
    required this.mimeType,
    required this.filename,
    required this.sizeBytes,
    required this.createdAt,
  });

  factory MediaItem.fromJson(Map<String, dynamic> j) => MediaItem(
        id: j['ID'] as String? ?? j['id'] as String? ?? '',
        uri: j['URI'] as String? ?? j['uri'] as String? ?? '',
        mimeType: j['MimeType'] as String? ?? j['mime_type'] as String? ?? '',
        filename: j['Filename'] as String? ?? j['filename'] as String? ?? '',
        sizeBytes: (j['SizeBytes'] as num? ?? j['size_bytes'] as num? ?? 0).toInt(),
        createdAt: DateTime.tryParse(
                j['CreatedAt'] as String? ?? j['created_at'] as String? ?? '') ??
            DateTime.now(),
      );
}

/// MemoromeService communicates with the backend memorome/media REST API.
class MemoromeService {
  final String baseUrl;
  final String bearerToken;
  final String presenceSlug;

  const MemoromeService({
    required this.baseUrl,
    required this.bearerToken,
    required this.presenceSlug,
  });

  Map<String, String> get _headers => {
        'Authorization': 'Bearer $bearerToken',
      };

  /// Auth headers needed to fetch protected resources directly (e.g. via
  /// `Image.network(url, headers: memoromeService.authHeaders)`).
  Map<String, String> get authHeaders => _headers;

  /// Uploaded media is stored under `raw/media/<filename>` (see backend
  /// `FilesystemMediaStore`), so it's servable through the same `/file`
  /// endpoint used for compiled/raw text files — no separate media-content
  /// endpoint is needed.
  Uri mediaFileUri(MediaItem item) {
    final path = 'raw/media/${item.filename}';
    return Uri.parse(
        '$baseUrl/v1/memoromes/$presenceSlug/file?path=${Uri.encodeComponent(path)}');
  }

  /// Fetch the tree of all compiled and raw files for the current presence.
  Future<List<MemoromeFileEntry>> fetchTree() async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/tree');
    final resp = await http.get(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('Memorome tree failed: ${resp.statusCode}');
    }
    final list = jsonDecode(resp.body) as List<dynamic>;
    return list
        .cast<Map<String, dynamic>>()
        .map(MemoromeFileEntry.fromJson)
        .toList();
  }

  /// Fetch the raw text content of a memorome file.
  Future<String> fetchFileContent(String path) async {
    final uri = Uri.parse(
        '$baseUrl/v1/memoromes/$presenceSlug/file?path=${Uri.encodeComponent(path)}');
    final resp = await http.get(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('File fetch failed: ${resp.statusCode}');
    }
    return resp.body;
  }

  /// List all uploaded media items.
  Future<List<MediaItem>> fetchMedia() async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/media');
    final resp = await http.get(uri, headers: _headers);
    if (resp.statusCode != 200) {
      throw Exception('Media list failed: ${resp.statusCode}');
    }
    final list = jsonDecode(resp.body) as List<dynamic>;
    return list.cast<Map<String, dynamic>>().map(MediaItem.fromJson).toList();
  }

  /// Upload a file to raw/media/.
  Future<MediaItem> uploadMedia({
    required String filename,
    required String mimeType,
    required Uint8List bytes,
  }) async {
    final uri = Uri.parse('$baseUrl/v1/memoromes/$presenceSlug/media');
    final request = http.MultipartRequest('POST', uri)
      ..headers.addAll(_headers)
      ..files.add(http.MultipartFile.fromBytes(
        'file',
        bytes,
        filename: filename,
      ));
    final streamed = await request.send();
    final resp = await http.Response.fromStream(streamed);
    if (resp.statusCode != 201) {
      throw Exception('Upload failed: ${resp.statusCode} ${resp.body}');
    }
    return MediaItem.fromJson(
        jsonDecode(resp.body) as Map<String, dynamic>);
  }
}
