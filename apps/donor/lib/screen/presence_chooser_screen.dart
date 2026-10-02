import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:http/http.dart' as http;
import 'package:kodama_core/client.dart';
import 'package:kodama_core/ui.dart';

import '../service/backend_discovery.dart';
import '../service/backend_profile_service.dart';
import '../service/session_token_store.dart';

const _healthCheckTimeout = Duration(seconds: 3);
const _localProbeTimeout = Duration(seconds: 2);

/// Result of the combined house + presence choice.
class BackendSelection {
  final BackendProfile backend;
  final PresenceProfile profile;
  final String? apiUrl;
  final BackendEndpoints? endpoints;

  const BackendSelection({
    required this.backend,
    required this.profile,
    this.apiUrl,
    this.endpoints,
  });
}

/// Tester stand-in for the NFC tap: pick a house, then who to wake.
///
/// One screen, Kodama forest canvas. Picking a person commits. End customers
/// will not see this — the lock-screen identity is the production pattern.
class PresenceChooserScreen extends ConsumerStatefulWidget {
  const PresenceChooserScreen({
    super.key,
    required this.onSelected,
    this.allowDismiss = false,
  });

  final ValueChanged<BackendSelection> onSelected;

  /// When true (opened from the lock identity), a close control returns
  /// without changing the current pair. First-run has nothing to go back to.
  final bool allowDismiss;

  @override
  ConsumerState<PresenceChooserScreen> createState() =>
      _PresenceChooserScreenState();
}

class _PresenceChooserScreenState extends ConsumerState<PresenceChooserScreen> {
  final _store = const BackendProfileStore();

  List<BackendProfile> _houses = [];
  Map<String, bool> _availability = {};
  BackendProfile? _house;
  LastPresence? _lastPresence;

  List<PresenceProfile> _people = [];
  bool _housesLoading = true;
  bool _peopleLoading = false;
  String? _peopleError;
  BackendEndpoints? _localEndpoints;
  String? _resolvedUrl;

  final _manualHost = TextEditingController();

  @override
  void initState() {
    super.initState();
    _loadHouses();
  }

  @override
  void dispose() {
    _manualHost.dispose();
    super.dispose();
  }

  Future<void> _loadHouses() async {
    setState(() => _housesLoading = true);
    final all = await _store.list();
    final visible = kIsWeb
        ? all.where((p) => p.kind != BackendKind.local).toList()
        : all;
    visible.sort(_houseOrder);
    final selectedId = await _store.selectedId();
    final highlighted = visible.cast<BackendProfile?>().firstWhere(
      (p) => p!.id == selectedId,
      orElse: () => visible.isEmpty ? null : visible.first,
    );
    final last = highlighted == null
        ? null
        : await _store.lastPresence(highlighted.id);
    final availability = await _probeAvailability(visible);
    if (!mounted) return;
    setState(() {
      _houses = visible;
      _availability = availability;
      _house = highlighted;
      _lastPresence = last;
      _housesLoading = false;
    });
    if (highlighted != null) await _loadPeople(highlighted);
  }

  int _houseOrder(BackendProfile a, BackendProfile b) {
    int rank(BackendProfile p) {
      switch (p.id) {
        case localBackendId:
        case localhostBackendId:
          return 0;
        case gcpDevBackendId:
          return 1;
        case gcpProdBackendId:
          return 2;
        default:
          return 3;
      }
    }

    final d = rank(a) - rank(b);
    return d != 0 ? d : a.name.compareTo(b.name);
  }

  Future<Map<String, bool>> _probeAvailability(
    List<BackendProfile> houses,
  ) async {
    final entries = await Future.wait(
      houses.map((house) async {
        final available = house.kind == BackendKind.local
            ? await isLocalBackendAdvertising(timeout: _localProbeTimeout)
            : await _isReachable(house.baseUrl);
        return MapEntry(house.id, available);
      }),
    );
    return Map.fromEntries(entries);
  }

  Future<bool> _isReachable(String baseUrl) async {
    if (baseUrl.isEmpty) return false;
    try {
      final resp = await http
          .get(Uri.parse('$baseUrl/health'))
          .timeout(_healthCheckTimeout);
      return resp.statusCode == 200;
    } catch (_) {
      return false;
    }
  }

  Future<void> _selectHouse(BackendProfile house) async {
    if (_house?.id == house.id && _people.isNotEmpty) return;
    setState(() {
      _house = house;
      _people = [];
      _peopleError = null;
      _resolvedUrl = null;
      _localEndpoints = null;
    });
    final last = await _store.lastPresence(house.id);
    if (!mounted) return;
    setState(() => _lastPresence = last);
    await _loadPeople(house);
  }

  Future<void> _loadPeople(BackendProfile house, {String? manualHost}) async {
    setState(() {
      _peopleLoading = true;
      _peopleError = null;
      _people = [];
    });

    String? url;
    BackendEndpoints? endpoints;
    if (house.kind == BackendKind.local) {
      endpoints = await discoverBackend(manualHost: manualHost);
      url = endpoints?.apiUrl;
      if (url == null) {
        if (!mounted) return;
        setState(() {
          _peopleLoading = false;
          _peopleError = manualHost == null
              ? 'No Kodama on this network.'
              : 'Could not reach $manualHost.';
          _localEndpoints = null;
          _resolvedUrl = null;
        });
        return;
      }
    } else {
      url = house.baseUrl;
    }

    try {
      final token = resolvedBearerToken(house, ref.read(sessionTokenProvider));
      final people = await PresenceService(
        baseUrl: url,
        bearerToken: token,
      ).list();
      if (!mounted) return;
      setState(() {
        _people = people;
        _peopleLoading = false;
        _resolvedUrl = url;
        _localEndpoints = endpoints;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _peopleLoading = false;
        _peopleError = 'Could not list who is here.';
        _resolvedUrl = url;
        _localEndpoints = endpoints;
      });
    }
  }

  void _commit(PresenceProfile person) {
    final house = _house;
    if (house == null) return;
    widget.onSelected(
      BackendSelection(
        backend: house,
        profile: person,
        apiUrl:
            _resolvedUrl ??
            (house.kind == BackendKind.fixed ? house.baseUrl : null),
        endpoints: _localEndpoints,
      ),
    );
  }

  Future<void> _createPerson(String name, String slug) async {
    final url = _resolvedUrl;
    final house = _house;
    if (house == null || url == null) return;
    final token = resolvedBearerToken(house, ref.read(sessionTokenProvider));
    final person = await PresenceService(
      baseUrl: url,
      bearerToken: token,
    ).create(slug: slug, displayName: name);
    if (!mounted) return;
    _commit(person);
  }

  void _submitManualHost() {
    final house = _house;
    if (house == null || house.kind != BackendKind.local) return;
    final host = _manualHost.text.trim();
    if (host.isEmpty) return;
    _loadPeople(house, manualHost: host);
  }

  @override
  Widget build(BuildContext context) {
    final mark = PaperPalette.of(context).text;

    return Scaffold(
      backgroundColor: Colors.transparent,
      resizeToAvoidBottomInset: false,
      body: SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(8, 4, 8, 0),
              child: Row(
                children: [
                  if (widget.allowDismiss)
                    IconButton(
                      icon: Icon(
                        Icons.close,
                        color: mark.withValues(alpha: 0.55),
                      ),
                      tooltip: 'Keep current presence',
                      onPressed: () => Navigator.of(context).maybePop(),
                    )
                  else
                    const SizedBox(width: 48),
                  const Spacer(),
                  IconButton(
                    icon: Icon(
                      Icons.refresh,
                      color: mark.withValues(alpha: 0.45),
                    ),
                    tooltip: 'Re-check',
                    onPressed: _housesLoading
                        ? null
                        : () {
                            _loadHouses();
                          },
                  ),
                ],
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(28, 12, 28, 8),
              child: Text(
                'Who are you waking?',
                textAlign: TextAlign.center,
                style: GoogleFonts.cinzel(
                  color: mark,
                  fontSize: 26,
                  fontWeight: FontWeight.w500,
                  letterSpacing: 1.2,
                ),
              ),
            ),
            if (_housesLoading)
              const Expanded(
                child: Center(
                  child: CircularProgressIndicator(
                    color: KodamaColors.accent,
                    strokeWidth: 2,
                  ),
                ),
              )
            else ...[
              Padding(
                padding: const EdgeInsets.fromLTRB(20, 16, 20, 8),
                child: _houseRow(),
              ),
              Expanded(child: _peoplePane()),
              if (_resolvedUrl != null)
                _CreatePresencePane(onCreate: _createPerson),
            ],
          ],
        ),
      ),
    );
  }

  Widget _houseRow() {
    BackendProfile? here;
    BackendProfile? dev;
    BackendProfile? prod;
    for (final house in _houses) {
      switch (house.id) {
        case gcpDevBackendId:
          dev = house;
        case gcpProdBackendId:
          prod = house;
        default:
          here ??= house;
      }
    }

    final options = <HouseSwitchOption>[
      if (here != null)
        HouseSwitchOption(
          id: here.id,
          label: here.houseLabel,
          enabled:
              here.kind == BackendKind.local ||
              (_availability[here.id] ?? false),
        ),
      if (dev != null)
        HouseSwitchOption(
          id: dev.id,
          label: 'Dev',
          enabled: _availability[dev.id] ?? false,
          labs: true,
        ),
      if (prod != null)
        HouseSwitchOption(
          id: prod.id,
          label: 'Prod',
          enabled: _availability[prod.id] ?? false,
          labs: true,
        ),
    ];
    if (options.isEmpty) return const SizedBox.shrink();

    return Center(
      child: HouseSwitch(
        options: options,
        selectedId: _house?.id,
        onSelect: (id) {
          for (final house in _houses) {
            if (house.id == id) {
              _selectHouse(house);
              return;
            }
          }
        },
      ),
    );
  }

  Widget _peoplePane() {
    final mark = PaperPalette.of(context).text;

    if (_peopleLoading) {
      return const Center(
        child: CircularProgressIndicator(
          color: KodamaColors.accent,
          strokeWidth: 2,
        ),
      );
    }

    if (_peopleError != null) {
      return Padding(
        padding: const EdgeInsets.symmetric(horizontal: 32),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            Text(
              _peopleError!,
              textAlign: TextAlign.center,
              style: GoogleFonts.sourceSans3(
                color: mark.withValues(alpha: 0.7),
                fontSize: 16,
              ),
            ),
            const SizedBox(height: 16),
            TextButton(
              onPressed: _house == null ? null : () => _loadPeople(_house!),
              child: Text(
                'Try again',
                style: GoogleFonts.sourceSans3(color: KodamaColors.accent),
              ),
            ),
            if (_house?.kind == BackendKind.local) ...[
              const SizedBox(height: 20),
              TextField(
                controller: _manualHost,
                style: TextStyle(color: mark),
                keyboardType: TextInputType.url,
                textInputAction: TextInputAction.go,
                onSubmitted: (_) => _submitManualHost(),
                decoration: _chooserField(
                  'Or enter an address',
                  mark,
                  hint: '192.168.1.5',
                ),
              ),
            ],
          ],
        ),
      );
    }

    if (_people.isEmpty) {
      return Center(
        child: Text(
          'No one here yet.',
          style: GoogleFonts.sourceSans3(
            color: mark.withValues(alpha: 0.55),
            fontSize: 16,
          ),
        ),
      );
    }

    return ListView.builder(
      padding: const EdgeInsets.fromLTRB(12, 8, 12, 8),
      itemCount: _people.length,
      itemBuilder: (context, i) {
        final person = _people[i];
        final last = _lastPresence?.slug == person.slug;
        return _personTile(person, last);
      },
    );
  }

  Widget _personTile(PresenceProfile person, bool last) {
    final mark = PaperPalette.of(context).text;
    final name = person.displayName.isNotEmpty
        ? person.displayName
        : person.slug;
    return InkWell(
      onTap: () => _commit(person),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
        child: Row(
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    name,
                    style: GoogleFonts.cinzel(
                      color: mark,
                      fontSize: 18,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    person.slug,
                    style: GoogleFonts.sourceSans3(
                      color: mark.withValues(alpha: 0.4),
                      fontSize: 12,
                      letterSpacing: 0.4,
                    ),
                  ),
                ],
              ),
            ),
            if (last)
              Icon(
                Icons.check,
                size: 18,
                color: KodamaColors.accent.withValues(alpha: 0.8),
              ),
          ],
        ),
      ),
    );
  }
}

/// Create-presence form, isolated so keyboard inset and its own setState
/// do not relayout the house chips or people list.
class _CreatePresencePane extends StatefulWidget {
  const _CreatePresencePane({required this.onCreate});

  final Future<void> Function(String name, String slug) onCreate;

  @override
  State<_CreatePresencePane> createState() => _CreatePresencePaneState();
}

class _CreatePresencePaneState extends State<_CreatePresencePane> {
  bool _showCreate = false;
  bool _creating = false;
  final _personName = TextEditingController();
  final _personSlug = TextEditingController();

  @override
  void dispose() {
    _personName.dispose();
    _personSlug.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final name = _personName.text.trim();
    final typedSlug = _personSlug.text.trim();
    final slug = typedSlug.isNotEmpty ? _slugify(typedSlug) : _slugify(name);
    if (name.isEmpty || slug.isEmpty) return;

    setState(() => _creating = true);
    try {
      await widget.onCreate(name, slug);
    } catch (_) {
      if (!mounted) return;
      setState(() => _creating = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not create $name')));
    }
  }

  @override
  Widget build(BuildContext context) {
    final mark = PaperPalette.of(context).text;
    final bottom = 20 + MediaQuery.viewInsetsOf(context).bottom;

    if (!_showCreate) {
      return Padding(
        padding: EdgeInsets.fromLTRB(24, 0, 24, bottom),
        child: TextButton(
          onPressed: () => setState(() => _showCreate = true),
          child: Text(
            'Someone new',
            style: GoogleFonts.sourceSans3(
              color: mark.withValues(alpha: 0.5),
              letterSpacing: 0.6,
            ),
          ),
        ),
      );
    }

    return Padding(
      padding: EdgeInsets.fromLTRB(24, 0, 24, bottom),
      child: Column(
        children: [
          TextField(
            controller: _personName,
            style: TextStyle(color: mark),
            decoration: _chooserField('Name', mark, hint: 'Elias Karvonen'),
          ),
          const SizedBox(height: 8),
          TextField(
            controller: _personSlug,
            style: TextStyle(color: mark),
            decoration: _chooserField(
              'Slug (optional)',
              mark,
              hint: 'from the name',
            ),
          ),
          const SizedBox(height: 10),
          TextButton(
            onPressed: _creating ? null : _submit,
            child: Text(
              _creating ? 'Creating…' : 'Wake them',
              style: GoogleFonts.sourceSans3(color: KodamaColors.accent),
            ),
          ),
        ],
      ),
    );
  }
}

InputDecoration _chooserField(String label, Color ink, {String? hint}) {
  final parchment = ink;
  return InputDecoration(
    labelText: label,
    hintText: hint,
    isDense: true,
    filled: true,
    fillColor: parchment.withValues(alpha: 0.06),
    labelStyle: TextStyle(color: parchment.withValues(alpha: 0.55)),
    hintStyle: TextStyle(color: parchment.withValues(alpha: 0.3)),
    enabledBorder: OutlineInputBorder(
      borderSide: BorderSide(color: parchment.withValues(alpha: 0.18)),
    ),
    focusedBorder: const OutlineInputBorder(
      borderSide: BorderSide(color: KodamaColors.accent),
    ),
  );
}

String _slugify(String input) {
  final lower = input.toLowerCase().trim();
  final replaced = lower.replaceAll(RegExp(r'[^a-z0-9]+'), '-');
  return replaced.replaceAll(RegExp(r'^-+|-+$'), '');
}
