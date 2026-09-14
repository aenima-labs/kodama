import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import '../main.dart';
import '../platform_api.dart';
import '../widgets.dart';
import 'presence_page.dart';
import 'register_page.dart';

class CatalogPage extends StatefulWidget {
  const CatalogPage({super.key, required this.operator, required this.onSignOut});

  final Operator operator;
  final Future<void> Function() onSignOut;

  @override
  State<CatalogPage> createState() => _CatalogPageState();
}

class _CatalogPageState extends State<CatalogPage> {
  late Future<List<Presence>> _future = api.listPresences();
  String _filter = '';

  void _refresh() => setState(() => _future = api.listPresences());

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Kodama platform'),
        actions: [
          IconButton(tooltip: 'Refresh', onPressed: _refresh, icon: const Icon(Icons.refresh)),
          OperatorChip(operator: widget.operator, onSignOut: widget.onSignOut),
          const SizedBox(width: 8),
        ],
      ),
      floatingActionButton: FloatingActionButton.extended(
        onPressed: () async {
          final created = await Navigator.of(context).push<bool>(
            MaterialPageRoute(builder: (_) => const RegisterPage()),
          );
          if (created == true && mounted) _refresh();
        },
        label: const Text('Register presence'),
        icon: const Icon(Icons.add),
      ),
      body: FutureBuilder<List<Presence>>(
        future: _future,
        builder: (context, snapshot) {
          if (snapshot.hasError) {
            return AEmptyState(
              icon: Icons.error_outline,
              message: '${snapshot.error}',
              isError: true,
              actionLabel: 'Retry',
              onAction: _refresh,
            );
          }
          if (!snapshot.hasData) {
            return const Center(child: CircularProgressIndicator());
          }
          final all = snapshot.data!;
          final list = _filter.isEmpty
              ? all
              : all
                  .where((p) =>
                      p.displayName.toLowerCase().contains(_filter) ||
                      p.slug.toLowerCase().contains(_filter) ||
                      p.status.contains(_filter))
                  .toList();
          return Column(
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 16, 16, 0),
                child: TextField(
                  decoration: const InputDecoration(
                    prefixIcon: Icon(Icons.search),
                    hintText: 'Filter by name, slug, or status',
                  ),
                  onChanged: (v) => setState(() => _filter = v.trim().toLowerCase()),
                ),
              ),
              Expanded(
                child: all.isEmpty
                    ? const AEmptyState(
                        icon: Icons.people_outline,
                        message: 'No presences yet. Register one, mint invites, then run evals.',
                      )
                    : ListView.separated(
                        padding: const EdgeInsets.all(16),
                        itemCount: list.length,
                        separatorBuilder: (_, __) => const SizedBox(height: 8),
                        itemBuilder: (context, i) {
                          final p = list[i];
                          return ACard(
                            padding: EdgeInsets.zero,
                            child: ListTile(
                              title: Text(p.displayName),
                              subtitle: Text(p.slug),
                              leading: StatusBadge(status: p.status),
                              trailing: const Icon(Icons.chevron_right),
                              onTap: () async {
                                await Navigator.of(context).push(
                                  MaterialPageRoute(builder: (_) => PresencePage(presenceId: p.id)),
                                );
                                if (mounted) _refresh();
                              },
                            ),
                          );
                        },
                      ),
              ),
            ],
          );
        },
      ),
    );
  }
}
