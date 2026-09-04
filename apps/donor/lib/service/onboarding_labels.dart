/// Donor-facing labels for onboarding sections/sessions/asks.
///
/// The backend hands back clinical/technical names (e.g. instrument `name`
/// "HEXACO-PI-R", or raw graph node ids like "ask_preferred_name") that must
/// never reach the donor UI directly — see the Product Roadmap's framing
/// ("Self-portrait", never "personality test"). This is the single place
/// that maps those wire identifiers onto warm, donor-facing copy, shared by
/// the status list, the questionnaire header, and the live progress pill.
library;

const _formTitles = {
  'hexaco-pi-r': 'Session 1 · traits',
  'pvq-rr': 'Session 2 · values',
  'mfq-30': 'Session 2 · more questions',
  'crt-2': 'Session 3 · thinking puzzles',
  'nfc-18': 'Session 3 · how you think',
  'ecr-r': 'Session 3 · close others',
};

/// Friendly title for a questionnaire instrument `ref` (e.g. `hexaco-pi-r`).
/// Falls back to the raw ref for any instrument not yet mapped above.
String friendlyFormTitle(String ref) => _formTitles[ref] ?? ref;

const _askTitles = {
  'ask_preferred_name': 'Your name',
  'setup_safety_contact': 'Safety contact',
};

/// Friendly title for an "ask" graph node id. Falls back to a de-slugified
/// version of the id for any ask node not yet mapped above.
String friendlyAskTitle(String nodeId) =>
    _askTitles[nodeId] ?? nodeId.replaceAll('_', ' ');

const _sectionTitles = {
  'introduction': 'Introduction',
  'questionnaire': 'Self-portrait sessions',
  'interview': 'Life conversations',
};

/// Friendly title for an onboarding graph section id.
String friendlySectionTitle(String id) => _sectionTitles[id] ?? id;
