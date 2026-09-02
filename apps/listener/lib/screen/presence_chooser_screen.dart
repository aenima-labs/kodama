import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:google_fonts/google_fonts.dart';
import 'package:http/http.dart' as http;

import '../service/backend_profile_service.dart';
import '../service/presence_service.dart';

const _healthCheckTimeout = Duration(seconds: 3);

/// Result of the combined house + presence choice.
class BackendSelection {
  final BackendProfile backend;
  final PresenceProfile profile;

  const BackendSelection({required this.backend, required this.profile});
}

/// Tester stand-in for the NFC tap: pick a house, then who to visit.
class PresenceChooserScreen extends StatefulWidget {
  const PresenceChooserScreen({
    super.key,
    required this.onSelected,
    this.allowDismiss = false,
  });

  final ValueChanged<BackendSelection> onSelected;
  final bool allowDismiss;

  @override
  State<PresenceChooserScreen> createState() => _PresenceChooserScreenState();
}

class _PresenceChooserScreenState extends State<PresenceChooserScreen> {
  final _store = const BackendProfileStore();

  List<BackendProfile> _houses = [];
  Map<String, bool> _availability = {};
  BackendProfile? _house;
  LastPresence? _lastPresence;

  List<PresenceProfile> _people = [];
  bool _housesLoading = true;
  bool _peopleLoading = false;
  String? _peopleError;

  bool _showAddHouse = false;

  final _houseName = TextEditingController();
  final _houseUrl = TextEditingController();

  @override
  void initState() {
    super.initState();
    _loadHouses();
  }

  @override
  void dispose() {
    _houseName.dispose();
    _houseUrl.dispose();
    super.dispose();
  }

  List<BackendProfile> _dedupe(List<BackendProfile> all) {
    // Hide the build-default chip when another builtin already owns that URL
    // (TestFlight bakes GCP-dev as the default, and also lists Dev).
    return all.where((p) {
      if (p.id != buildDefaultBackendId) return true;
      return !all.any((o) => o.id != p.id && o.baseUrl == p.baseUrl);
    }).toList();
  }

  int _houseOrder(BackendProfile a, BackendProfile b) {
    int rank(BackendProfile p) {
      switch (p.houseLabel) {
        case 'Here':
          return 0;
        case 'Dev':
          return 1;
        case 'Prod':
          return 2;
        default:
          return 3;
      }
    }

    final d = rank(a) - rank(b);
    return d != 0 ? d : a.name.compareTo(b.name);
  }

  Future<void> _loadHouses() async {
    setState(() => _housesLoading = true);
    final visible = _dedupe(await _store.list())..sort(_houseOrder);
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

  Future<Map<String, bool>> _probeAvailability(
    List<BackendProfile> houses,
  ) async {
    final entries = await Future.wait(houses.map((house) async {
      return MapEntry(house.id, await _isReachable(house.baseUrl));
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
      _showAddHouse = false;
    });
    await _loadPeople(house);
  }

  Future<void> _loadPeople(BackendProfile house) async {
    setState(() {
      _peopleLoading = true;
      _peopleError = null;
      _people = [];
    });
    try {
      final people = await PresenceService(
        baseUrl: house.baseUrl,
        bearerToken: house.effectiveBearerToken,
      ).list();
      if (!mounted) return;
      setState(() {
        _people = people;
        _peopleLoading = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _peopleLoading = false;
        _peopleError = 'Could not list who is here.';
      });
    }
  }

  void _commit(PresenceProfile person) {
    final house = _house;
    if (house == null) return;
    widget.onSelected(BackendSelection(backend: house, profile: person));
  }

  Future<void> _addCustomHouse() async {
    final name = _houseName.text.trim();
    var url = _houseUrl.text.trim();
    if (name.isEmpty || url.isEmpty) return;
    if (url.endsWith('/')) url = url.substring(0, url.length - 1);
    final profile = BackendProfile(
      id: 'custom-${DateTime.now().microsecondsSinceEpoch}',
      name: name,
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
                    onPressed: _housesLoading ? null : _loadHouses,
                  ),
                ],
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(28, 12, 28, 8),
              child: Text(
                'Who are you visiting?',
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
            ],
          ],
        ),
      ),
    );
  }

  Widget _houseChip(BackendProfile house) {
    final selected = _house?.id == house.id;
    final enabled = _availability[house.id] ?? false;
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
          ],
        ),
      );
    }

    if (_people.isEmpty) {
      return Center(
        child: Text(
          'No one here yet — create a presence from the donor app.',
          textAlign: TextAlign.center,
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
        final name =
            person.displayName.isNotEmpty ? person.displayName : person.slug;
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
      },
    );
  }
}
