import 'package:flutter/material.dart';

import '../main.dart';

class RegisterPage extends StatefulWidget {
  const RegisterPage({super.key});

  @override
  State<RegisterPage> createState() => _RegisterPageState();
}

class _RegisterPageState extends State<RegisterPage> {
  final _name = TextEditingController();
  final _slug = TextEditingController();
  final _notes = TextEditingController();
  var _busy = false;
  var _slugEdited = false;
  String? _error;

  @override
  void dispose() {
    _name.dispose();
    _slug.dispose();
    _notes.dispose();
    super.dispose();
  }

  String _slugify(String s) {
    final base = s.toLowerCase().replaceAll(RegExp(r'[^a-z0-9]+'), '-').replaceAll(RegExp(r'^-+|-+$'), '');
    return base.isEmpty ? '' : 'donor-$base';
  }

  Future<void> _submit() async {
    final name = _name.text.trim();
    var slug = _slug.text.trim();
    if (slug.isEmpty) slug = _slugify(name);
    if (name.isEmpty || slug.isEmpty) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await api.createPresence(slug: slug, displayName: name, notes: _notes.text.trim());
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      setState(() {
        _busy = false;
        _error = '$e';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Register presence')),
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 560),
          child: ListView(
            padding: const EdgeInsets.all(24),
            children: [
              TextField(
                controller: _name,
                autofocus: true,
                decoration: const InputDecoration(labelText: 'Display name', helperText: 'How Kodama addresses the donor'),
                onChanged: (v) {
                  if (!_slugEdited) _slug.text = _slugify(v);
                },
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _slug,
                decoration: const InputDecoration(
                  labelText: 'Slug',
                  helperText: 'Memorome directory and API id; donor- prefix by convention',
                ),
                onChanged: (_) => _slugEdited = true,
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _notes,
                decoration: const InputDecoration(labelText: 'Notes (channel, family contact, kit)'),
                maxLines: 3,
              ),
              if (_error != null) ...[
                const SizedBox(height: 12),
                Text(_error!, style: TextStyle(color: Theme.of(context).colorScheme.error)),
              ],
              const SizedBox(height: 24),
              FilledButton(
                onPressed: _busy ? null : _submit,
                child: Text(_busy ? 'Creating…' : 'Create presence'),
              ),
              const SizedBox(height: 8),
              Text(
                'Creates the catalog row (status: provisioning) and scaffolds an empty memorome. '
                'Mint a donor invite next; consuming it activates the presence.',
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ],
          ),
        ),
      ),
    );
  }
}
