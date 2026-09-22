import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'package:kodama_core/client.dart';

import '../service/backend_profile_service.dart';
import '../service/session_token_store.dart';
import '../ui/kodama_onboarding_scaffold.dart';
import 'donor_screen.dart' show donorProvider;
import 'transcript_merge.dart';

/// First-class conversation transcript, always on the main rail.
///
/// Loads donation-mode history for the active presence and keeps the live
/// tail on the newest session. Scrolling toward older lines pages backward
/// through every session.
class TranscriptScreen extends ConsumerStatefulWidget {
  const TranscriptScreen({super.key, this.showCloseButton = false});

  final bool showCloseButton;

  @override
  ConsumerState<TranscriptScreen> createState() => _TranscriptScreenState();
}

class _TranscriptScreenState extends ConsumerState<TranscriptScreen> {
  final ScrollController _scroll = ScrollController();

  bool _autoscroll = true;
  List<StoredTranscriptLine> _history = const [];
  String? _nextBefore;
  bool _hasMore = false;
  bool _loading = false;
  String? _loadError;
  String? _requestKey;
  int _generation = 0;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  void _onScroll() {
    if (!_scroll.hasClients) return;
    final position = _scroll.position;
    if (_autoscroll && position.pixels > 48) {
      setState(() => _autoscroll = false);
    }
    if (position.maxScrollExtent - position.pixels < 240) {
      _loadOlder();
    }
  }

  _TranscriptCreds? _creds() {
    final sess = ref.read(donorProvider);
    final backend = sess.selectedBackend;
    final baseUrl =
        sess.apiUrl ??
        (backend?.kind == BackendKind.fixed ? backend!.baseUrl : null);
    if (baseUrl == null || baseUrl.isEmpty || sess.activePresenceSlug.isEmpty) {
      return null;
    }
    final token = resolvedBearerToken(backend, ref.read(sessionTokenProvider));
    if (token.isEmpty) return null;
    return _TranscriptCreds(
      baseUrl: baseUrl,
      token: token,
      slug: sess.activePresenceSlug,
    );
  }

  void _scheduleLoad(String key) {
    _requestKey = key;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _requestKey != key) return;
      _reload();
    });
  }

  Future<void> _reload() async {
    final generation = ++_generation;
    final creds = _creds();
    if (!mounted || generation != _generation) return;
    setState(() {
      _history = const [];
      _nextBefore = null;
      _hasMore = creds != null;
      _loading = creds != null;
      _loadError = null;
    });
    if (creds == null) return;
    await _fetch(generation: generation, reset: true);
  }

  Future<void> _loadOlder() async {
    if (_loading || !_hasMore || _nextBefore == null) return;
    await _fetch(generation: _generation, reset: false);
  }

  Future<void> _fetch({required int generation, required bool reset}) async {
    final creds = _creds();
    if (creds == null) {
      if (mounted && generation == _generation) {
        setState(() => _loading = false);
      }
      return;
    }
    final before = reset ? null : _nextBefore;
    setState(() {
      _loading = true;
      _loadError = null;
    });
    try {
      final page = await ApiService.fetchTranscript(
        baseUrl: creds.baseUrl,
        bearerToken: creds.token,
        presenceSlug: creds.slug,
        before: before,
      );
      if (!mounted || generation != _generation) return;
      final older = [
        for (final turn in page.turns)
          StoredTranscriptLine(
            id: turn.id,
            sessionId: turn.sessionId,
            role: turn.role,
            text: turn.text,
            time: turn.createdAt,
          ),
      ];
      setState(() {
        _history = reset ? older : [...older, ..._history];
        _nextBefore = page.nextBefore;
        _hasMore = page.nextBefore != null;
        _loading = false;
      });
      _fillIfShort();
    } catch (_) {
      if (!mounted || generation != _generation) return;
      setState(() {
        _loading = false;
        _loadError = "Couldn't load earlier messages.";
      });
    }
  }

  void _fillIfShort() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scroll.hasClients || _loading || !_hasMore) return;
      if (_scroll.position.maxScrollExtent < 48) _loadOlder();
    });
  }

  String _fmt(DateTime t) {
    final local = t.toLocal();
    return '${local.hour.toString().padLeft(2, '0')}:'
        '${local.minute.toString().padLeft(2, '0')}:'
        '${local.second.toString().padLeft(2, '0')}';
  }

  String _sessionStamp(DateTime t) {
    const months = [
      'Jan',
      'Feb',
      'Mar',
      'Apr',
      'May',
      'Jun',
      'Jul',
      'Aug',
      'Sep',
      'Oct',
      'Nov',
      'Dec',
    ];
    final local = t.toLocal();
    final hm =
        '${local.hour.toString().padLeft(2, '0')}:'
        '${local.minute.toString().padLeft(2, '0')}';
    return '${local.day} ${months[local.month - 1]} ${local.year} · $hm';
  }

  void _copyAll(TranscriptMerge merged) {
    final buf = StringBuffer();
    String? session;
    for (final line in merged.lines) {
      if (line.sessionId != session) {
        if (session != null) buf.writeln();
        buf.writeln(_sessionStamp(line.time));
        if (line.sessionId == merged.currentSessionId) {
          buf.writeln('This session');
        }
        session = line.sessionId;
      }
      final who = line.role == 'agent' ? 'Kodama' : 'You';
      buf.writeln('${_fmt(line.time)}  $who: ${line.text}');
    }
    Clipboard.setData(ClipboardData(text: buf.toString()));
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(const SnackBar(content: Text('Transcript copied.')));
  }

  List<_TranscriptRow> _rows(TranscriptMerge merged) {
    final rows = <_TranscriptRow>[];
    if (merged.lines.isNotEmpty &&
        (_loading || _loadError != null || _hasMore)) {
      rows.add(_TranscriptRow.status(loading: _loading, error: _loadError));
    }
    String? session;
    var sessionIndex = 0;
    for (final line in merged.lines) {
      if (line.sessionId != session) {
        rows.add(
          _TranscriptRow.header(
            time: line.time,
            current: line.sessionId == merged.currentSessionId,
            ruled: sessionIndex > 0,
          ),
        );
        session = line.sessionId;
        sessionIndex++;
      }
      rows.add(_TranscriptRow.line(line));
    }
    return rows;
  }

  @override
  Widget build(BuildContext context) {
    final slug = ref.watch(donorProvider.select((s) => s.activePresenceSlug));
    final apiUrl = ref.watch(donorProvider.select((s) => s.apiUrl));
    final backendId = ref.watch(
      donorProvider.select((s) => s.selectedBackend?.id),
    );
    final loadKey = '$slug|$apiUrl|$backendId';
    if (loadKey != _requestKey) _scheduleLoad(loadKey);

    ref.listen(donorProvider.select((s) => s.transcript.length), (prev, next) {
      if (prev == next || !_autoscroll) return;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || !_autoscroll || !_scroll.hasClients) return;
        _scroll.jumpTo(0);
      });
    });

    final live = ref.watch(donorProvider.select((s) => s.transcript));
    final merged = mergeTranscriptHistory(history: _history, live: live);
    final rows = _rows(merged);

    return KodamaOnboardingScaffold(
      title: 'Transcript',
      showCloseButton: widget.showCloseButton,
      actions: [
        IconButton(
          icon: Icon(_autoscroll ? Icons.vertical_align_bottom : Icons.pause),
          tooltip: _autoscroll ? 'Autoscroll on' : 'Autoscroll off',
          onPressed: () {
            setState(() => _autoscroll = !_autoscroll);
            if (_autoscroll && _scroll.hasClients) _scroll.jumpTo(0);
          },
        ),
        IconButton(
          icon: const Icon(Icons.copy_all),
          tooltip: 'Copy all',
          onPressed: merged.lines.isEmpty ? null : () => _copyAll(merged),
        ),
      ],
      body: merged.lines.isEmpty
          ? _EmptyTranscript(
              loading: _loading,
              error: _loadError,
              onRetry: _reload,
            )
          : ListView.builder(
              controller: _scroll,
              reverse: true,
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              itemCount: rows.length,
              itemBuilder: (_, i) {
                final row = rows[rows.length - 1 - i];
                return switch (row) {
                  _StatusRow(:final loading, :final error) => _StatusBanner(
                    loading: loading,
                    error: error,
                    onRetry: () {
                      if (_history.isEmpty) {
                        _reload();
                      } else {
                        _loadOlder();
                      }
                    },
                  ),
                  _HeaderRow(:final time, :final current, :final ruled) =>
                    _SessionHeader(
                      stamp: _sessionStamp(time),
                      current: current,
                      ruled: ruled,
                    ),
                  _LineRow(:final line) => _TranscriptBubble(line: line),
                };
              },
            ),
    );
  }
}

class _TranscriptCreds {
  final String baseUrl;
  final String token;
  final String slug;

  const _TranscriptCreds({
    required this.baseUrl,
    required this.token,
    required this.slug,
  });
}

sealed class _TranscriptRow {
  const _TranscriptRow();

  factory _TranscriptRow.status({required bool loading, String? error}) =
      _StatusRow;

  factory _TranscriptRow.header({
    required DateTime time,
    required bool current,
    required bool ruled,
  }) = _HeaderRow;

  factory _TranscriptRow.line(StoredTranscriptLine line) = _LineRow;
}

class _StatusRow extends _TranscriptRow {
  final bool loading;
  final String? error;
  const _StatusRow({required this.loading, this.error});
}

class _HeaderRow extends _TranscriptRow {
  final DateTime time;
  final bool current;
  final bool ruled;
  const _HeaderRow({
    required this.time,
    required this.current,
    required this.ruled,
  });
}

class _LineRow extends _TranscriptRow {
  final StoredTranscriptLine line;
  const _LineRow(this.line);
}

class _EmptyTranscript extends StatelessWidget {
  const _EmptyTranscript({
    required this.loading,
    required this.error,
    required this.onRetry,
  });

  final bool loading;
  final String? error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    if (loading) {
      return const Center(
        child: SizedBox(
          width: 18,
          height: 18,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      );
    }
    if (error != null) {
      return _StatusBanner(loading: false, error: error, onRetry: onRetry);
    }
    return const AEmptyState(
      icon: Icons.forum_outlined,
      message: 'No transcript yet.',
    );
  }
}

class _StatusBanner extends StatelessWidget {
  const _StatusBanner({
    required this.loading,
    required this.error,
    required this.onRetry,
  });

  final bool loading;
  final String? error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    if (loading) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 12),
        child: Center(
          child: SizedBox(
            width: 18,
            height: 18,
            child: CircularProgressIndicator(strokeWidth: 2),
          ),
        ),
      );
    }
    if (error != null) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 8),
        child: Center(
          child: TextButton(
            onPressed: onRetry,
            child: Text(error!, style: TextStyle(color: colors.textSecondary)),
          ),
        ),
      );
    }
    return const SizedBox(height: 8);
  }
}

class _SessionHeader extends StatelessWidget {
  const _SessionHeader({
    required this.stamp,
    required this.current,
    required this.ruled,
  });

  final String stamp;
  final bool current;
  final bool ruled;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final style = TextStyle(color: colors.textTertiary, fontSize: 12);
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 18, 12, 8),
      child: Column(
        children: [
          if (ruled) ...[
            Container(
              height: 1,
              color: colors.textTertiary.withValues(alpha: 0.35),
            ),
            const SizedBox(height: 12),
          ],
          Text(stamp, textAlign: TextAlign.center, style: style),
          if (current) ...[
            const SizedBox(height: 2),
            Text(
              'This session',
              textAlign: TextAlign.center,
              style: style.copyWith(fontSize: 11),
            ),
          ],
        ],
      ),
    );
  }
}

class _TranscriptBubble extends StatelessWidget {
  const _TranscriptBubble({required this.line});

  final StoredTranscriptLine line;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final isUser = line.role != 'agent';
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Align(
        alignment: isUser ? Alignment.centerRight : Alignment.centerLeft,
        child: Container(
          constraints: BoxConstraints(
            maxWidth: MediaQuery.of(context).size.width * 0.75,
          ),
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          decoration: BoxDecoration(
            color: isUser
                ? colors.accent.withValues(alpha: 0.15)
                : colors.overlay,
            borderRadius: BorderRadius.circular(12),
          ),
          child: Column(
            crossAxisAlignment: isUser
                ? CrossAxisAlignment.end
                : CrossAxisAlignment.start,
            children: [
              Text(
                isUser ? 'You' : 'Kodama',
                style: TextStyle(color: colors.textTertiary, fontSize: 11),
              ),
              const SizedBox(height: 2),
              Text(line.text, style: TextStyle(color: colors.textPrimary)),
            ],
          ),
        ),
      ),
    );
  }
}
