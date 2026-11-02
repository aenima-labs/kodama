# Layer 1 — Persona Calibration: Instrument Overview

> **Source:** Google Doc `11cidYd4BhzpBPpYLKc-_gE-sFs3bzg04-XY7TXwRrDY` ("Copy of 2026-07-05_Kodama_L1-InstrumentOverview_v1"), exported to markdown on 2026-08-05.
> **Status:** Reference material, verbatim export — not edited for this repo. See [Product Roadmap §1](../../../../../Library/CloudStorage/GoogleDrive-anton@chernov.io/My%20Drive/projects/aenima/02%20-%20Concept/archive/2026-07-21_Kodama_Product_Roadmap_v1.9.md) for how this feeds the onboarding graph, and [onboarding/instruments/](../../onboarding/instruments/) for the machine-readable definitions derived from it.
> **Licensing note:** HEXACO-PI-R requires a commercial license; PVQ-RR requires Schwartz's written author permission. Neither is resolved yet (see §4 below and the Product Roadmap's open decisions) — instrument definitions in this repo keep item *text* separate from item *metadata* for this reason.

---

KODAMA
AN AENIMA LABS VENTURE
Layer 1 — Persona Calibration
Instrument Overview
INTERNAL · v1 · 5 JULY 2026
Source of truth: 2026-06-11_Kodama_Product_AvatarDataArchitecture_v1.pptx
________________


1 · PURPOSE AND SCOPE
This document specifies the five psychometric instruments of Layer 1 (Persona Calibration) in the Kodama avatar data architecture. Layer 1 does not capture who the source person is — it bounds the envelope of who they are, so the avatar can respond plausibly to questions the source person never answered. The instruments are constraints on retrieval, never generation targets: a scaffold, not a portrait.
Client-facing framing is Persona Calibration or Self-Portrait Sessions — never 'a personality test.' Target burden is 90–120 minutes total across 2–3 sessions in a designed environment. DISC and MBTI appear only as a translation layer for client comprehension; they are not primary instruments.
2 · THE STACK AT A GLANCE
INSTRUMENT
	DIMENSION
	QUESTION ANSWERED
	ITEMS
	TIME
	MODEL OUTPUT
	HEXACO-PI-R (100)
	Traits
	What they tend to do
	100
	~15 min
	Behavioral envelope; generation parameters
	Schwartz PVQ-RR
	Values
	What matters to them
	57
	~10–12 min
	Ranked priorities; retrieval weights
	MFQ-30
	Morals
	How they reason about right
	30 (+2)
	~10 min
	Foundation weights; moral signature
	ECR-R
	Relational
	How they let people in
	36
	~8 min
	Anxiety + Avoidance scalars; warmth/distance
	NFC-18 + CRT-2
	Cognitive
	How they think
	18 + 4
	~8 min
	Hedging, evidence demands, temperature
	Triangulation beats any single instrument — the lift comes from cross-validating dimensions against one another and against Layer 2 behavioral artifacts.
2.1 · HEXACO-PI-R — THE TRAIT BASELINE
INSTRUMENT 01 OF 05 · TRAITS
Six-dimension personality inventory measuring stable behavioral dispositions — what the source person tends to do. It anchors the persona envelope: the dispositional baseline every other instrument refines.
WHY IT IS IN THE STACK
Chosen over Big Five because Honesty-Humility is the moral-character dimension descendants will recognize — and the dimension academic scrutiny (Lindemann, Hollanek) will test first. Facet-level resolution is why the 100-item version is specified over the 60-item brief: facets, not domains, drive the Persona Spec Sheet.
MEASURES
	Stable trait dispositions across six dimensions, 24 facets (plus an interstitial Altruism facet in the 100-item form).
	DIMENSIONS
	Honesty-Humility (sincerity, fairness, greed avoidance, modesty) · Emotionality (fearfulness, anxiety, dependence, sentimentality) · eXtraversion (social self-esteem, social boldness, sociability, liveliness) · Agreeableness (forgiveness, gentleness, flexibility, patience) · Conscientiousness (organization, diligence, perfectionism, prudence) · Openness (aesthetic appreciation, inquisitiveness, creativity, unconventionality).
	PROVENANCE
	Lee & Ashton (Calgary / Brock), 2000s. Open-access via hexaco.org. Free for research; commercial license required for Kodama's use case — straightforward to obtain.
	BURDEN
	100 items, ~15 minutes. 5-point agreement scale.
	MODEL OUTPUT
	6 dimensions × 4 facets, normalized 0–1. Drives generation parameters: verbosity, formality, sentence structure, hedging frequency.
	FAILURE MODE
	Self-report bias, strongest on Honesty-Humility (the dimension least visible to the self). Mitigation: pair with informant-report short forms for confidence intervals — deferred to v2 per Open Decision 03.
	

2.2 · SCHWARTZ PVQ-RR — THE VALUES ARCHITECTURE
INSTRUMENT 02 OF 05 · VALUES
Nineteen basic values organized in four higher-order regions — what matters to the source person, in rank order. Values are the avatar's motivational grammar: what it volunteers, defends, and pushes back on.
WHY IT IS IN THE STACK
The most empirically validated framework in cross-cultural psychology — 80+ countries, ~40 languages. Cross-cultural validity is non-negotiable for an EU-domiciled product serving HNW clients with diaspora ties. The third-person item format ('someone who…') structurally reduces social desirability bias.
MEASURES
	Ranked priorities across 19 values in four regions: Openness to Change (self-direction thought/action, stimulation, hedonism) · Self-Enhancement (achievement, power dominance/resources, face) · Conservation (security personal/societal, tradition, conformity rules/interpersonal, humility) · Self-Transcendence (universalism concern/nature/tolerance, benevolence care/dependability).
	PROVENANCE
	Schwartz (Hebrew University). PVQ-RR published 2012 (JPSP lineage). Item text is copyright-controlled; distribution requires author permission — see licensing flags, §8.
	BURDEN
	57 items, ~10–12 minutes. 6-point similarity scale ('How much is this person like you?').
	MODEL OUTPUT
	Ranked priority profile (ipsatized). Drives retrieval weights — topic advocacy, pushback triggers, what the avatar spontaneously raises.
	FAILURE MODE
	Aspirational vs. enacted values gap — people report the self they intend. Mitigation: reality-check against Layer 2 behavioral artifacts (calendar, spending, output).
	

2.3 · MFQ — THE ETHICAL SIGNATURE
INSTRUMENT 03 OF 05 · MORALS · INTERNAL-ONLY
Moral Foundations Questionnaire — how the source person reasons about right and wrong, not just what they value. Schwartz × MFQ together produce the full moral grammar: values supply priorities, foundations supply the reasoning style.
WHY IT IS IN THE STACK
The avatar must reason morally about questions the source person never explicitly addressed. Foundation weights make that extrapolation principled rather than generic. Deck accuracy note: Moral Foundations Theory describes six foundations (incl. Liberty/Oppression), but the MFQ-30 standard form scores five — Care, Fairness, Loyalty, Authority, Sanctity. Liberty items exist only as a separate supplementary scale. Doc and spec sheet should reference five scored foundations unless the Liberty supplement is added (~9 items, +3 min).
MEASURES
	Weights on five moral foundations: Care/Harm · Fairness/Cheating · Loyalty/Betrayal · Authority/Subversion · Sanctity/Degradation. Two response halves: moral-relevance ratings and judgment ratings.
	PROVENANCE
	Graham, Haidt & Nosek (Virginia / NYU). MFQ-30 standard form (2008 revision). Openly available via moralfoundations.org.
	BURDEN
	30 scored items + 2 catch items, ~10 minutes. 6-point scales (0–5).
	MODEL OUTPUT
	Foundation weight vector. Enables principled moral extrapolation — utilitarian / deontological / virtue signature in the spec sheet.
	FAILURE MODE
	Politically loaded in US discourse (foundation profiles map onto partisan identity). Handling: internal-only — never surfaced to client as 'your moral profile.' Plan B if brand-toxic: Kohlberg/Gilligan justice-vs-care framework — psychometrically looser, politically inert.
	

2.4 · ECR-R — THE RELATIONAL STANCE
INSTRUMENT 04 OF 05 · RELATIONAL
Experiences in Close Relationships–Revised — two continuous attachment dimensions (Anxiety, Avoidance) yielding four derived styles. This is the layer that determines how the avatar shows up emotionally with descendants.
WHY IT IS IN THE STACK
Without it the avatar regresses to a generic warm-but-respectful voice that isn't the source person. Attachment calibrates warmth, distance, disclosure propensity and conflict tolerance — the emotional texture of every conversation with the family.
MEASURES
	Attachment Anxiety (preoccupation with relationships, fear of abandonment) and Attachment Avoidance (discomfort with closeness, self-reliance). Derived styles: Secure, Anxious-preoccupied, Dismissive-avoidant, Fearful-avoidant.
	PROVENANCE
	Fraley, Waller & Brennan (2000). Among the most-cited adult attachment instruments. Item text published; free for research use.
	BURDEN
	36 items, ~8 minutes. 7-point agreement scale. Use the 'close others' adaptation for clients without long-term partner history.
	MODEL OUTPUT
	Two scalar values driving warmth, distance, conflict tolerance, and disclosure propensity in conversation with descendants.
	FAILURE MODE
	More state-influenced than trait inventories — attachment shifts with life events. Mitigation: re-test every 2–3 years specifically for this dimension (aligned with Open Decision 04 cadence).
	

2.5 · NFC + CRT — THE COGNITIVE SIGNATURE
INSTRUMENT 05 OF 05 · COGNITIVE
Need for Cognition measures preference for effortful thinking; the Cognitive Reflection Test measures capacity to override intuition. Paired because they correlate at only ~0.3 — overlapping but not redundant. High-NFC / low-CRT is a real and diagnostic profile: enjoys deliberation, reaches confident-but-flawed conclusions.
WHY IT IS IN THE STACK
This pair is what makes the avatar think like the source person, not just talk like them — whether it pauses or commits, refines or stands firm. It captures cognitive style that trait and value instruments miss entirely. Cheapest signal-to-burden ratio in the stack.
MEASURES
	NFC: dispositional enjoyment of and engagement in effortful cognition. CRT: behavioral capacity to suppress an intuitive-but-wrong answer in favor of a reflective-correct one.
	PROVENANCE
	NFC: Cacioppo & Petty (1982); 18-item short form (Cacioppo, Petty & Kao, 1984). CRT: Frederick (2005); use CRT-2 (Thomson & Oppenheimer, 2016) to avoid practice contamination from the widely-memed original items.
	BURDEN
	18 + 4 items, ~8 minutes combined. NFC on a 5-point scale; CRT open-response, scored correct/intuitive/other.
	MODEL OUTPUT
	Hedging frequency, evidence demands, comfort with uncertainty, model temperature settings, response-revision tendency.
	FAILURE MODE
	CRT ceiling/floor effects in highly educated clientele (most HNW clients score 3–4/4), reducing discrimination. Mitigation: treat CRT as a categorical check on NFC, not a continuous scale; NFC itself is robust to practice effects.
	

3 · BURDEN ROLL-UP AND SESSION DESIGN
INSTRUMENT
	ITEMS
	EST. TIME
	NOTES
	HEXACO-PI-R (100-item)
	100
	15 min
	Longest single block; facet resolution justifies it
	Schwartz PVQ-RR
	57
	10–12 min
	Third-person format; low fatigue
	MFQ-30
	32 presented / 30 scored
	10 min
	Two halves; 2 catch items for attention
	ECR-R
	36
	8 min
	'Close others' adaptation
	NFC-18 + CRT-2
	22
	8 min
	CRT needs mental freshness — never place last in a session
	TOTAL (instrument time)
	247 presented
	51–53 min
	vs. 90–120 min session envelope
	Pure instrument time is ~51–53 minutes — roughly half of the 90–120 minute envelope. The remainder is deliberate: onboarding ritual, pacing, breaks, and debrief are what convert a psychometric battery into a premium Self-Portrait experience (design response to failure mode 04, 'clinical ordeal'). The envelope is an experience budget, not a testing budget.
Recommended sequencing — three sessions (per Open Decision 02 lean)
SESSION
	CONTENT
	DURATION
	RATIONALE
	Session 1
	Onboarding ritual + HEXACO-PI-R (100)
	~40 min
	Least intrusive instrument first; longest block while motivation is highest; sets the reflective tone
	Session 2
	PVQ-RR + MFQ-30
	~40 min
	Values and morals pair conceptually (full moral grammar); third-person PVQ format eases into MFQ's judgment items
	Session 3
	CRT-2 + NFC-18 + ECR-R + debrief
	~40 min
	CRT first while fresh (performance test); ECR-R last — most intimate content lands best once trust is established; debrief closes the arc
	Ordering principles: performance tests before self-report within a session; intimacy gradient rises across sessions; every session ends on a reflective, non-evaluative note.
4 · OPEN FLAGS AND ACTION ITEMS
1. Licensing — HEXACO-PI-R: free for research only; obtain commercial license before client use (owner: Legal). PVQ-RR: item text is copyright-controlled by Schwartz; secure written permission before any client-facing deployment. MFQ-30, ECR-R, NFC, CRT: openly published, but confirm commercial-use terms in writing.
2. MFQ foundation count: theory names six foundations; MFQ-30 scores five (no Liberty/Oppression). Decide whether to add the Liberty supplement (~9 items, +3 min) or standardize the spec sheet on five foundations.
3. MFQ exposure: internal-only per deck. The client sees a values narrative (Schwartz-derived); foundation weights stay in the model layer. Plan B (Kohlberg/Gilligan) remains on the shelf if MFQ proves brand-toxic.
4. Informant validity (Open Decision 03): deferred to v2. When added, informant data flags validity and sets confidence intervals — it never overwrites self-report. Clients are preserving their seen-self; debias minimally.
5. Re-test cadence (Open Decision 04): triennial + on-demand for life events; ECR-R is the most state-sensitive instrument and anchors the cadence.
Layer 1 Instrument Overview · v1 · 2026-07-05