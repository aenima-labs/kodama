import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:kodama_core/client.dart';
import 'package:qr_flutter/qr_flutter.dart';
import 'package:uuid/uuid.dart';

import '../main.dart';
import '../platform_api.dart';
import '../widgets.dart';
import 'compare_page.dart';
import 'eval_run_page.dart';

class PresencePage extends StatefulWidget {
  const PresencePage({super.key, required this.presenceId});
  final String presenceId;

  @override
  State<PresencePage> createState() => _PresencePageState();
}

class _PresencePageState extends State<PresencePage> {
  late Future<PresenceDetail> _future = api.presence(widget.presenceId);

  void _reload() => setState(() => _future = api.presence(widget.presenceId));

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<PresenceDetail>(
      future: _future,
      builder: (context, snap) {
        if (snap.hasError) {
          return Scaffold(
            appBar: AppBar(),
            body: AEmptyState(
              icon: Icons.error_outline,
              message: '${snap.error}',
              isError: true,
              actionLabel: 'Retry',
              onAction: _reload,
            ),
          );
        }
        if (!snap.hasData) {
          return Scaffold(appBar: AppBar(), body: const Center(child: CircularProgressIndicator()));
        }
        final d = snap.data!;
        return DefaultTabController(
          length: 3,
          child: Scaffold(
            appBar: AppBar(
              title: Row(
                children: [
                  Flexible(child: Text(d.presence.displayName, overflow: TextOverflow.ellipsis)),
                  const SizedBox(width: 12),
                  StatusBadge(status: d.presence.status),
                ],
              ),
              actions: [
                IconButton(tooltip: 'Refresh', onPressed: _reload, icon: const Icon(Icons.refresh)),
              ],
              bottom: const TabBar(tabs: [
                Tab(text: 'Overview'),
                Tab(text: 'Access'),
                Tab(text: 'Evals'),
              ]),
            ),
            body: TabBarView(children: [
              _OverviewTab(detail: d, onChanged: _reload),
              _AccessTab(detail: d, onChanged: _reload),
              EvalsTab(detail: d, onChanged: _reload),
            ]),
          ),
        );
      },
    );
  }
}

// ---- Overview ----------------------------------------------------------------

class _OverviewTab extends StatefulWidget {
  const _OverviewTab({required this.detail, required this.onChanged});
  final PresenceDetail detail;
  final VoidCallback onChanged;

  @override
  State<_OverviewTab> createState() => _OverviewTabState();
}

class _OverviewTabState extends State<_OverviewTab> {
  late final _name = TextEditingController(text: widget.detail.presence.displayName);
  late final _notes = TextEditingController(text: widget.detail.presence.notes);
  var _busy = false;

  @override
  void dispose() {
    _name.dispose();
    _notes.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    setState(() => _busy = true);
    try {
      await api.updatePresence(widget.detail.presence.id,
          displayName: _name.text.trim(), notes: _notes.text.trim());
      widget.onChanged();
    } catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _setStatus(String status) async {
    setState(() => _busy = true);
    try {
      await api.updatePresence(widget.detail.presence.id, status: status);
      widget.onChanged();
    } catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _delete() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete presence?'),
        content: Text('Removes ${widget.detail.presence.slug} from the catalog with its invites, pads, and eval runs. '
            'The memorome directory is kept.'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Delete')),
        ],
      ),
    );
    if (ok != true) return;
    try {
      await api.deletePresence(widget.detail.presence.id);
      if (mounted) Navigator.of(context).pop();
    } catch (e) {
      if (mounted) showError(context, e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final p = widget.detail.presence;
    final text = Theme.of(context).textTheme;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        _Row('Slug', SelectableText(p.slug)),
        _Row('Presence id', SelectableText(p.id, style: text.bodySmall)),
        _Row('Created', Text(fmtTime(p.createdAt))),
        _Row('Kind', Text(p.kind)),
        const SizedBox(height: 16),
        TextField(controller: _name, decoration: const InputDecoration(labelText: 'Display name')),
        const SizedBox(height: 12),
        TextField(controller: _notes, maxLines: 4, decoration: const InputDecoration(labelText: 'Notes')),
        const SizedBox(height: 12),
        Align(
          alignment: Alignment.centerLeft,
          child: FilledButton(onPressed: _busy ? null : _save, child: const Text('Save')),
        ),
        const SizedBox(height: 32),
        Text('Lifecycle', style: text.titleMedium),
        const SizedBox(height: 8),
        Wrap(spacing: 8, runSpacing: 8, children: [
          for (final s in const ['provisioning', 'active', 'paused', 'retired'])
            ChoiceChip(
              label: Text(s),
              selected: p.status == s,
              onSelected: _busy || p.status == s ? null : (_) => _setStatus(s),
            ),
        ]),
        const SizedBox(height: 8),
        Text(
          'provisioning → active happens automatically when a donor invite is consumed. '
          'Retire before deleting.',
          style: text.bodySmall,
        ),
        const SizedBox(height: 32),
        Align(
          alignment: Alignment.centerLeft,
          child: OutlinedButton.icon(
            onPressed: p.status == 'active' ? null : _delete,
            icon: const Icon(Icons.delete_outline),
            label: const Text('Delete presence'),
          ),
        ),
      ],
    );
  }
}

class _Row extends StatelessWidget {
  const _Row(this.label, this.value);
  final String label;
  final Widget value;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(width: 120, child: Text(label, style: Theme.of(context).textTheme.labelMedium)),
          Expanded(child: value),
        ],
      ),
    );
  }
}

// ---- Access (invites + pads) ---------------------------------------------------

class _AccessTab extends StatefulWidget {
  const _AccessTab({required this.detail, required this.onChanged});
  final PresenceDetail detail;
  final VoidCallback onChanged;

  @override
  State<_AccessTab> createState() => _AccessTabState();
}

class _AccessTabState extends State<_AccessTab> {
  Invite? _lastInvite;
  var _busy = false;

  Future<void> _mint(String role) async {
    setState(() => _busy = true);
    try {
      final inv = await api.mintInvite(widget.detail.presence.id, role);
      setState(() => _lastInvite = inv);
      widget.onChanged();
    } catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _programPad() async {
    setState(() => _busy = true);
    try {
      final publicId = const Uuid().v4();
      final written = await NfcPad.writeHouseUri(publicId);
      await api.bindKey(
        presenceId: widget.detail.presence.id,
        uid: written.uid,
        publicId: written.publicId,
        label: 'pad',
      );
      widget.onChanged();
    } catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final d = widget.detail;
    final text = Theme.of(context).textTheme;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text('Invites', style: text.titleMedium),
        const SizedBox(height: 8),
        Wrap(spacing: 8, runSpacing: 8, children: [
          FilledButton(onPressed: _busy ? null : () => _mint('donor'), child: const Text('Mint donor invite')),
          FilledButton.tonal(onPressed: _busy ? null : () => _mint('listener'), child: const Text('Mint listener invite')),
        ]),
        if (_lastInvite != null) ...[
          const SizedBox(height: 16),
          ACard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('${_lastInvite!.role} invite · expires ${fmtTime(_lastInvite!.expiresAt)}'),
                const SizedBox(height: 8),
                SelectableText(_lastInvite!.code, style: text.headlineMedium),
                const SizedBox(height: 12),
                Center(
                  child: QrImageView(data: _lastInvite!.code, size: 200, backgroundColor: Colors.white),
                ),
                const SizedBox(height: 8),
                Text('The family app consumes this code once and receives a presence-scoped token. '
                    'Do not write it to a pad.', style: text.bodySmall),
              ],
            ),
          ),
        ],
        const SizedBox(height: 12),
        if (d.invites.isEmpty)
          Text('No invites minted yet.', style: text.bodySmall)
        else
          for (final inv in d.invites)
            ListTile(
              dense: true,
              leading: Icon(inv.status == 'consumed' ? Icons.check_circle_outline : Icons.qr_code_2),
              title: Text('${inv.role} · ${inv.code}'),
              subtitle: Text(inv.status == 'consumed'
                  ? 'consumed ${fmtTime(inv.consumedAt)}'
                  : 'pending · expires ${fmtTime(inv.expiresAt)} · by ${inv.createdBy}'),
            ),
        const SizedBox(height: 32),
        Text('NFC pads', style: text.titleMedium),
        const SizedBox(height: 8),
        if (kIsWeb)
          Text('Pads are written from the iOS build of this app (NTAG215). '
              'Bound pads and their status are listed here.', style: text.bodySmall)
        else
          FilledButton.tonal(onPressed: _busy ? null : _programPad, child: const Text('Program NFC pad')),
        const SizedBox(height: 12),
        if (d.keys.isEmpty)
          Text('No pads bound yet.', style: text.bodySmall)
        else
          for (final k in d.keys)
            ListTile(
              dense: true,
              leading: Icon(k.revokedAt != null ? Icons.block : Icons.nfc),
              title: Text('UID …${k.uidLast4} · ${k.label}'),
              subtitle: Text(k.revokedAt != null
                  ? 'revoked ${fmtTime(k.revokedAt)}'
                  : 'last seen ${fmtTime(k.lastSeenAt)} · kodama.house/t/${k.publicId}'),
              trailing: k.revokedAt != null
                  ? null
                  : IconButton(
                      tooltip: 'Revoke',
                      icon: const Icon(Icons.block),
                      onPressed: () async {
                        try {
                          await api.revokeKey(k.id);
                          widget.onChanged();
                        } catch (e) {
                          if (context.mounted) showError(context, e);
                        }
                      },
                    ),
            ),
      ],
    );
  }
}

// ---- Evals ---------------------------------------------------------------------

class EvalsTab extends StatefulWidget {
  const EvalsTab({super.key, required this.detail, required this.onChanged});
  final PresenceDetail detail;
  final VoidCallback onChanged;

  @override
  State<EvalsTab> createState() => _EvalsTabState();
}

class _EvalsTabState extends State<EvalsTab> {
  late Future<List<String>> _packs = api.packs();
  late Future<String> _runner = api.runnerName();
  String? _pack;
  final _cases = TextEditingController();
  final _notes = TextEditingController();
  var _busy = false;
  final _selected = <String>{};

  @override
  void dispose() {
    _cases.dispose();
    _notes.dispose();
    super.dispose();
  }

  Future<void> _start() async {
    final pack = _pack;
    if (pack == null) return;
    setState(() => _busy = true);
    try {
      final ids = _cases.text.split(RegExp(r'[,\s]+')).where((s) => s.isNotEmpty).toList();
      await api.startRun(widget.detail.presence.id, packId: pack, caseIds: ids, notes: _notes.text.trim());
      widget.onChanged();
    } catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  void _toggle(String id) {
    setState(() {
      if (_selected.contains(id)) {
        _selected.remove(id);
      } else {
        if (_selected.length == 2) _selected.remove(_selected.first);
        _selected.add(id);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final d = widget.detail;
    final text = Theme.of(context).textTheme;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text('Configure a run', style: text.titleMedium),
        const SizedBox(height: 8),
        FutureBuilder<List<String>>(
          future: _packs,
          builder: (context, snap) {
            final packs = snap.data ?? const <String>[];
            if (_pack == null && packs.isNotEmpty) _pack = packs.first;
            return Wrap(
              spacing: 12,
              runSpacing: 12,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                SizedBox(
                  width: 220,
                  child: DropdownButtonFormField<String>(
                    initialValue: _pack,
                    decoration: const InputDecoration(labelText: 'Pack'),
                    items: [for (final p in packs) DropdownMenuItem(value: p, child: Text(p))],
                    onChanged: (v) => setState(() => _pack = v),
                  ),
                ),
                SizedBox(
                  width: 320,
                  child: TextField(
                    controller: _cases,
                    decoration: const InputDecoration(
                      labelText: 'Case ids (optional, comma-separated)',
                      helperText: 'Empty runs the whole pack',
                    ),
                  ),
                ),
                SizedBox(
                  width: 320,
                  child: TextField(
                    controller: _notes,
                    decoration: const InputDecoration(labelText: 'Notes (model, prompt version…)'),
                  ),
                ),
                FilledButton.icon(
                  onPressed: _busy || _pack == null ? null : _start,
                  icon: const Icon(Icons.play_arrow),
                  label: const Text('Run'),
                ),
              ],
            );
          },
        ),
        FutureBuilder<String>(
          future: _runner,
          builder: (context, snap) {
            if (snap.data == 'none') {
              return Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  'No eval runner is configured on this platform (platform.eval_runner=none); runs are recorded as errors.',
                  style: text.bodySmall?.copyWith(color: Theme.of(context).colorScheme.error),
                ),
              );
            }
            return const SizedBox.shrink();
          },
        ),
        const SizedBox(height: 8),
        Text(
          'Runs clone this presence\'s memorome into a kind=eval trial on kodama-api, grade every case with '
          'the pack\'s rules, and post results back here. Select two runs to compare.',
          style: text.bodySmall,
        ),
        const SizedBox(height: 32),
        Row(
          children: [
            Text('Run log', style: text.titleMedium),
            const Spacer(),
            IconButton(
              tooltip: 'Refresh',
              onPressed: () {
                setState(() {
                  _packs = api.packs();
                  _runner = api.runnerName();
                });
                widget.onChanged();
              },
              icon: const Icon(Icons.refresh),
            ),
            FilledButton.tonalIcon(
              onPressed: _selected.length == 2
                  ? () {
                      final ids = _selected.toList();
                      Navigator.of(context).push(MaterialPageRoute(
                        builder: (_) => ComparePage(runA: ids[0], runB: ids[1]),
                      ));
                    }
                  : null,
              icon: const Icon(Icons.compare_arrows),
              label: Text(_selected.length == 2 ? 'Compare selected' : 'Select 2 to compare'),
            ),
          ],
        ),
        const SizedBox(height: 8),
        if (d.runs.isEmpty)
          Text('No runs yet.', style: text.bodySmall)
        else
          ACard(
            padding: EdgeInsets.zero,
            child: Column(
              children: [
                for (final r in d.runs)
                  ListTile(
                    leading: Checkbox(
                      value: _selected.contains(r.id),
                      onChanged: r.isDone && r.status != 'error' ? (_) => _toggle(r.id) : null,
                    ),
                    title: Row(children: [
                      Text(r.packId),
                      if (r.packVersion.isNotEmpty) Text(' v${r.packVersion}', style: text.bodySmall),
                      const SizedBox(width: 12),
                      StatusBadge(status: r.status),
                    ]),
                    subtitle: Text([
                      fmtTime(r.createdAt),
                      if (r.isDone && r.status != 'error') '${r.nPass}/${r.nCases} passed',
                      if (r.caseIds.isNotEmpty) '${r.caseIds.length} case(s) selected',
                      if (r.requestedBy.isNotEmpty) r.requestedBy,
                      if (r.notes.isNotEmpty) r.notes,
                      if (r.error.isNotEmpty) r.error,
                    ].join(' · ')),
                    trailing: const Icon(Icons.chevron_right),
                    onTap: () => Navigator.of(context).push(
                      MaterialPageRoute(builder: (_) => EvalRunPage(runId: r.id)),
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  }
}
