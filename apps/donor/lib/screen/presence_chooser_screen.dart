import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:http/http.dart' as http;

import '../service/backend_discovery.dart';
import '../service/backend_profile_service.dart';
import '../service/presence_service.dart';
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

class _PresenceChooserScreenState
    extends ConsumerState<PresenceChooserScreen> {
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

  bool _showAddHouse = false;
  bool _showCreate = false;
  bool _creating = false;

  final _houseName = TextEditingController();
  final _houseUrl = TextEditingController();
  final _personName = TextEditingController();
  final _personSlug = TextEditingController();
  final _manualHost = TextEditingController();

  @override
  void initState() {
    super.initState();
    _loadHouses();
  }

  @override
  void dispose() {
    _houseName.dispose();
    _houseUrl.dispose();
    _personName.dispose();
    _personSlug.dispose();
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
        case 'gcp-dev':
          return 1;
        case 'gcp-prod':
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
    final entries = await Future.wait(houses.map((house) async {
      final available = house.kind == BackendKind.local
          ? await isLocalBackendAdvertising(timeout: _localProbeTimeout)
          : await _isReachable(house.baseUrl);
      return MapEntry(house.id, available);
    }));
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
    final last = await _store.lastPresence(house.id);
    if (!mounted) return;
    setState(() {
      _house = house;
      _lastPresence = last;
      _people = [];
      _peopleError = null;
      _resolvedUrl = null;
      _localEndpoints = null;
      _showAddHouse = false;
    });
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
      final token = resolvedBearerToken(
        house,
        ref.read(sessionTokenProvider),
      );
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
    widget.onSelected(BackendSelection(
      backend: house,
      profile: person,
      apiUrl: _resolvedUrl ??
          (house.kind == BackendKind.fixed ? house.baseUrl : null),
      endpoints: _localEndpoints,
    ));
  }

  Future<void> _addCustomHouse() async {
    final name = _houseName.text.trim();
    var url = _houseUrl.text.trim();
    if (name.isEmpty || url.isEmpty) return;
    if (url.endsWith('/')) url = url.substring(0, url.length - 1);
    final profile = BackendProfile(
      id: 'custom-${DateTime.now().microsecondsSinceEpoch}',
      name: name,
      kind: BackendKind.fixed,
      baseUrl: url,
    );
    await _store.upsert(profile);
    _houseName.clear();
    _houseUrl.clear();
    setState(() => _showAddHouse = false);
    await _loadHouses();
    if (!mounted) return;
    await _selectHouse(profile);
  }

  Future<void> _removeCustom(BackendProfile house) async {
    await _store.remove(house.id);
    await _loadHouses();
  }

  Future<void> _createPerson() async {
    final name = _personName.text.trim();
    final typedSlug = _personSlug.text.trim();
    final slug = typedSlug.isNotEmpty ? _slugify(typedSlug) : _slugify(name);
    final url = _resolvedUrl;
    final house = _house;
    if (house == null || url == null) return;
    if (name.isEmpty || slug.isEmpty) return;

    setState(() => _creating = true);
    try {
      final token = resolvedBearerToken(
        house,
        ref.read(sessionTokenProvider),
      );
      final person = await PresenceService(
        baseUrl: url,
        bearerToken: token,
      ).create(slug: slug, displayName: name);
      if (!mounted) return;
      _commit(person);
    } catch (e) {
      if (!mounted) return;
      setState(() => _creating = false);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Could not create $name')),
      );
    }
  }

  void _submitManualHost() {
    final house = _house;
    if (house == null || house.kind != BackendKind.local) return;
    final host = _manualHost.text.trim();
    if (host.isEmpty) return;
    _loadPeople(house, manualHost: host);
  }

  InputDecoration _field(String label, {String? hint}) {
    final parchment = KodamaColors.mark;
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

  @override
  Widget build(BuildContext context) {
    final mark = KodamaColors.mark;

    return Scaffold(
      backgroundColor: KodamaColors.background,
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
                      icon: Icon(Icons.close, color: mark.withValues(alpha: 0.55)),
                      tooltip: 'Keep current presence',
                      onPressed: () => Navigator.of(context).maybePop(),
                    )
                  else
                    const SizedBox(width: 48),
                  const Spacer(),
                  IconButton(
                    icon: Icon(Icons.refresh, color: mark.withValues(alpha: 0.45)),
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
                child: Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  alignment: WrapAlignment.center,
                  children: [
                    for (final house in _houses) _houseChip(house),
                    _otherChip(),
                  ],
                ),
              ),
              if (_showAddHouse) _addHouseForm(),
              Expanded(child: _peoplePane()),
              if (_resolvedUrl != null) _createPane(),
            ],
          ],
        ),
      ),
    );
  }

  Widget _houseChip(BackendProfile house) {
    final selected = _house?.id == house.id;
    // Local stays tappable even when the probe misses — testers can still
    // enter a host. Fixed houses that fail /health are visible but inert.
    final reachable = _availability[house.id] ?? false;
    final enabled = house.kind == BackendKind.local || reachable;
    final accent = KodamaColors.accent;
    final mark = KodamaColors.mark;

    return GestureDetector(
      onTap: enabled ? () => _selectHouse(house) : null,
      onLongPress: house.builtin ? null : () => _removeCustom(house),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 180),
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        decoration: BoxDecoration(
          color: selected ? accent.withValues(alpha: 0.18) : Colors.transparent,
          borderRadius: BorderRadius.circular(20),
          border: Border.all(
            color: selected
                ? accent.withValues(alpha: 0.85)
                : mark.withValues(alpha: enabled ? 0.28 : 0.12),
          ),
        ),
        child: Text(
          house.houseLabel,
          style: GoogleFonts.sourceSans3(
            color: enabled
                ? mark.withValues(alpha: selected ? 0.95 : 0.7)
                : mark.withValues(alpha: 0.28),
            fontSize: 14,
            fontWeight: selected ? FontWeight.w600 : FontWeight.w400,
            letterSpacing: 0.6,
          ),
        ),
      ),
    );
  }

  Widget _otherChip() {
    final mark = KodamaColors.mark;
    return GestureDetector(
      onTap: () => setState(() => _showAddHouse = !_showAddHouse),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 180),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(20),
          border: Border.all(
            color: mark.withValues(alpha: _showAddHouse ? 0.5 : 0.18),
          ),
        ),
        child: Text(
          _showAddHouse ? 'Close' : 'Other',
          style: GoogleFonts.sourceSans3(
            color: mark.withValues(alpha: 0.5),
            fontSize: 14,
            letterSpacing: 0.6,
          ),
        ),
      ),
    );
  }

  Widget _addHouseForm() {
    final mark = KodamaColors.mark;
    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 4, 24, 12),
      child: Column(
        children: [
          TextField(
            controller: _houseName,
            style: TextStyle(color: mark),
            decoration: _field('Name', hint: 'Staging'),
          ),
          const SizedBox(height: 8),
          TextField(
            controller: _houseUrl,
            style: TextStyle(color: mark),
            keyboardType: TextInputType.url,
            decoration: _field('URL', hint: 'https://staging.api.kodama.house'),
          ),
          const SizedBox(height: 10),
          TextButton(
            onPressed: _addCustomHouse,
            child: Text(
              'Add house',
              style: GoogleFonts.sourceSans3(color: KodamaColors.accent),
            ),
          ),
        ],
      ),
    );
  }

  Widget _peoplePane() {
    final mark = KodamaColors.mark;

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
                decoration: _field('Or enter an address', hint: '192.168.1.5'),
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
    final mark = KodamaColors.mark;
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
              Icon(Icons.check, size: 18, color: KodamaColors.accent.withValues(alpha: 0.8)),
          ],
        ),
      ),
    );
  }

  Widget _createPane() {
    final mark = KodamaColors.mark;
    if (!_showCreate) {
      return Padding(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 20),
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
      padding: const EdgeInsets.fromLTRB(24, 0, 24, 20),
      child: Column(
        children: [
          TextField(
            controller: _personName,
            style: TextStyle(color: mark),
            decoration: _field('Name', hint: 'Elias Karvonen'),
          ),
          const SizedBox(height: 8),
          TextField(
            controller: _personSlug,
            style: TextStyle(color: mark),
            decoration: _field('Slug (optional)', hint: 'from the name'),
          ),
          const SizedBox(height: 10),
          TextButton(
            onPressed: _creating ? null : _createPerson,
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

String _slugify(String input) {
  final lower = input.toLowerCase().trim();
  final replaced = lower.replaceAll(RegExp(r'[^a-z0-9]+'), '-');
  return replaced.replaceAll(RegExp(r'^-+|-+$'), '');
}
