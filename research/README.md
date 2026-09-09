# Kodama academic research base

The literature Kodama builds on, organised so that it can be cited from design docs and
used as the related-work skeleton for anything we publish.

| What | Where |
|---|---|
| Paper manifest (source of truth) | [`papers.yaml`](papers.yaml) |
| Generated BibTeX | [`bibliography.bib`](bibliography.bib) — `uv run inv research.bib` |
| PDFs (git-ignored, reproducible) | `papers/<area>/` — `uv run inv research.fetch` |
| Reading notes per area | this file, sections 2–7 |
| Open research questions | section 8 |

Only open-access PDFs are fetched. Entries whose `note` ends in *Paywalled* have DOI/URL only;
get them through a library. A handful of open-access hosts (PMC, PhilPapers, Cell, ACM, SAGE,
MIT Press, Durham) refuse datacenter IPs, so `research.fetch` may report failures from CI or a
cloud VM that succeed from a laptop.

---

## 1. Engramme — who they are and what they work on

[Engramme](https://www.engramme.com/) (Boston → San Francisco, founded 2025) is building
"Large Memory Models": AI that recalls a person's lifelong record *proactively*, without a
query. The company grew out of Gabriel Kreiman's lab at Harvard Medical School / Boston
Children's Hospital, which the founders closed to start it. Their public research output so
far is one position paper and one empirical blog study; the scientific substance is the lab's
prior decade of work on human episodic memory and continual learning.

### People

| Person | Role | Field | Why it matters for Kodama |
|---|---|---|---|
| **Gabriel Kreiman** | Founder | Computational neuroscience of vision and memory; human single-neuron recordings (MTL); neuro-inspired ML. Director of the Brains, Minds & Machines summer school. | Author on almost every paper in the `engramme` area. His lab's boundary-cell, order-cell and consolidation work is the neuroscience Kodama's event/compiled-memorome model should cite. |
| **Spandan Madan** | Co-founder | Out-of-distribution generalization in brains and networks (Harvard PhD 2025, advisors Pfister & Kreiman). | Frames memory as a generalization problem rather than retrieval; co-author of the Turing-test evaluation methodology. |
| **Will Xiao** | Lead author, position paper | Systems neuroscience (Harvard, Livingstone/Kreiman); memory and vision. | First author of *Memory is Not Search*, the clearest statement of what "proactive recall" has to mean computationally. |
| **Sanket Deshpande, Guha Mahesh** | Engramme researchers | ML systems / memory benchmarks. | Co-authors of the position paper; the benchmark-saturation analysis is theirs. |
| **Jie Zheng** | Kreiman + Rutishauser labs | Human intracranial electrophysiology of episodic memory. | Boundary cells (2022), theta phase precession (2024), order-selective cells (2025): how the brain segments and orders experience. |
| **Elisa Pavarino** | Harvard (Bowdoin Prize 2026) | Temporal structure of memory ("the spacetime of memory"). | Order-memory results with Zheng. |
| **Trenton Bricken** | Former Kreiman/Pehlevan student | Sparse Distributed Memory, associative memory theory. | Shows attention ≈ SDM and that sparsity gives continual learning; the architectural seed of "Large Memory Models". |
| **Mengmi Zhang** | Former Kreiman postdoc (now NTU) | Continual learning, human–machine comparison. | Turing-test protocol and curriculum work. |

### Their argument, in one paragraph

*Memory is Not Search* (xiao2026memory) defines the **memorome** — the lifelong, multimodal,
individual-specific record of a person — and argues that RAG and agentic search are the wrong
abstraction for it because both start from a query, and knowing *what* to query already
requires memory. Real memory is **proactive recall**: `Recall(M_t, x) → {m}`, where `x` is the
current ambience, not a question. They show existing memory benchmarks (LoCoMo, LongMemEval,
BEAM) are saturated or measure search, and call for new datasets, ambient-recall benchmarks,
and architectures that combine implicit (in-weights) and explicit memory. Their companion blog
study (engramme2026qitw) asked 134 people what they actually need to remember: overwhelmingly
their own recent actions, then people, schedules, and object locations.

### How this maps to Kodama

Kodama's *backthoughts* (`docs/12-cognition.md`) are exactly an attempt at ambient recall: the
listener's conversation is the ambience, and the memorizer/topic passes decide what surfaces
without an explicit query. The Engramme paper is therefore the best external articulation of
the design goal — and its critique of benchmark saturation is a warning that "beats LoCoMo"
would be a weak publishable claim. Where Kodama differs: the memorome belongs to a **donor**
who will be absent, recall happens for a **listener** who is a different person, and the
output must be **provenance-bound** (cite or abstain). Those three differences are the
research gap; see section 8.

---

## 2. Human memory science (`memory-neuro-cogsci`)

Read in this order:

1. **Tulving 2002** — episodic vs semantic memory, autonoetic consciousness. Our vocabulary.
2. **Conway & Pleydell-Pearce 2000** — the Self-Memory System: lifetime periods → general
   events → event-specific knowledge, retrieved under a "working self". This is a
   compiled-memorome hierarchy waiting to be adopted.
3. **Zacks et al. 2007** — Event Segmentation Theory. Prediction error chunks continuous
   experience into events; **Zheng et al. 2022** shows the neurons doing it; **Fountas et al.
   2025** (EM-LLM) implements it for token streams. One idea, three levels.
4. **Schacter & Addis 2007; Schacter 1999** — memory is reconstructive and error-prone in
   seven systematic ways. Grounds why a presence must say "I remember you telling me…" not
   "this happened", and why the interviewer should not lead.
5. **Kumaran, Hassabis & McClelland 2016** — Complementary Learning Systems. Fast episodic
   store + slow semantic store + replay. Kodama's raw transcripts → memorizer → compiled memorome *is* a CLS
   architecture; say so in the paper.
6. **Bluck et al. 2005; Alea & Bluck 2003; Hirst & Echterhoff 2012** — autobiographical memory
   has *self*, *social* and *directive* functions, and conversations reshape memories.
   Kodama outsources the social function to a proxy; the literature predicts what the
   listener will want and how the retelling will drift.
7. **Butler 1963; Westerhof & Bohlmeijer 2014; Woods et al. 2018** — life review and
   reminiscence therapy: the donor interview belongs to this tradition, and the Cochrane
   review is the evidence bar for any benefit claim.
8. **Memon et al. 2010** — the Cognitive Interview meta-analysis. Concrete elicitation
   techniques for the interviewer prompt (context reinstatement, report-everything, varied
   retrieval order).
9. **McAdams & McLean 2013** — narrative identity: the target representation for the
   memorizer's *synthesize* pass.

## 3. AI memory systems (`ai-memory`)

Three families, plus evaluation and persona work.

**Architectures.** Generative Agents (park2023generative) introduced memory stream +
recency×importance×relevance retrieval + reflection; nearly everything since is a variation.
MemGPT (tiered paging), MemoryBank (forgetting curve, companion deployment), A-MEM
(Zettelkasten linking), Mem0 (extract-then-update with ADD/UPDATE/DELETE), Zep (bi-temporal
knowledge graph), HippoRAG 1/2 (hippocampal indexing → KG + PageRank), Hindsight
(retain/recall/reflect). EM-LLM and Titans move memory into the model: event segmentation by
surprise, and test-time learned memory respectively. The Engramme paper classifies all of the
explicit ones as search.

**Surveys.** zhang2024surveymemory (operations taxonomy), wu2025humantoai (human ↔ AI memory
crosswalk), hu2025memoryage (most recent). pink2025episodic is the position paper closest in
spirit to Engramme's, from the cognitive-science side.

**Benchmarks.** LoCoMo, LongMemEval, BEAM. LongMemEval's *abstention* ability is the one
Kodama's cite-or-abstain rule targets; none of them test recall for an absent third party.

**Persona fidelity.** park2024thousand is the key result: two-hour interviews condition
agents that reproduce a person's survey answers at 85% of their own test-retest reliability.
serapio2023personality and chen2025personavectors give measurement tools for whether a
conditioned presence expresses the donor's traits and whether it drifts. shanahan2023roleplay
gives the non-anthropomorphic language ("superposition of simulacra").

**Grounding.** gao2023citations (ALCE metrics) and asai2023selfrag (reflection tokens) are the
evaluation and learned-analogue references for provenance-bound generation.

**Proactive recall precedents.** zulfikar2024memoro (queryless mode on a wearable) is the
existence proof the Engramme paper itself cites.

## 4. Grief psychology (`grief`)

The design-relevant findings, each with its anchor:

- **Continuing bonds are the paradigm** (klass1996continuing) but **not universally
  adaptive**: outcome depends on attachment style, whether the loss is accepted, and whether
  the bond is internalised or externalised (stroebe2010continuing, field2005continuing,
  root2013continuing). A talking presence is a strongly externalised bond; that is the central
  clinical question about Kodama.
- **Meaning-making moderates** everything (neimeyer2006continuing, neimeyer2016meaning): bonds
  help when the bereaved can make sense of the loss. A presence should support sense-making,
  not only contact.
- **Healthy grief oscillates** between loss- and restoration-orientation (stroebe1999dual);
  a product that rewards only loss-orientation could impede restoration.
- **Most people are resilient** (bonanno2004resilience); interventions offered to everyone
  can harm. Target people who seek it; do not presume need.
- **Prolonged / complicated grief** has validated criteria and ~7% prevalence
  (prigerson2009pgd, shear2011complicated, zisook2009grief). These are the signals the L0
  guardrail should watch for.
- **Sensing the deceased is common and mostly benign** (steffen2011presence, kamp2020sensory,
  barnby2023felt): 30–60% of bereaved people report it. A voice presence is a manufactured
  version of a natural experience; that framing cuts both ways.
- **Stage models are wrong** (stroebe2017cautioning); never encode Kübler-Ross in prompt or
  product logic.
- **Dignity therapy** (chochinov2005dignity) is the closest clinical protocol to the donor
  side: a recorded, edited legacy interview that measurably improves sense of dignity.

## 5. Digital afterlife: griefbots, deadbots, postmortem avatars (`digital-afterlife`)

This is Kodama's home literature, and it is young enough (2017–2026) that a well-executed
system paper with real users would be a contribution.

**Ethics and policy.** öhman2017political / öhman2018ethical (digital-afterlife industry;
treat digital remains with the dignity owed to human remains), lindemann2022deathbots
(regulate as medical devices), hollanek2024griefbots (the concrete checklist: consent of donor
*and* recipient, age limits, meaningful transparency, opt-out and retirement rituals),
morris2024ghosts (design space and risk/benefit agenda), mcstay2024hidden (presence as a
vector of influence), yang2025griefsupport (counselling-psychology cautions).

**Philosophy of what a replica is.** krueger2022communing (pro: tools for continuing bonds),
elder2020conversation (ritual objects that should not claim to *be* the person),
fabry2024affective / fabry2025disruption (affective scaffolding; deathbots change what
grieving is), campbell2025chatbots (cannot preserve the relationship, can preserve some
relational goods), buben2025beyond / buben2025replacement (what constructs of the dead are
for beyond grief; deflating the replacement worry), karpus2025replicas, voinea2025doppelgangers
(practical identity, pre-mortem consent), henrickson2023thanabots (who is the author of what
the bot says), jimenez2022griefbots, hoskins2024aimemory.

**Empirical work with users** — the thinnest and most valuable shelf: xygkou2023conversation
(10 bereaved chatbot users, co-authored by Prigerson and Neimeyer), li2026rememberyou (how
deadbot users reconstruct memories), manning2026designing (how people engage with generative
ghosts). Plus adjacent: xygkou2024mindtalker (voice LLM companion for early dementia),
bassett2018second ("second loss": fear of losing the digital remains), savinbaden2018immortality
(pre-LLM taxonomy), ishii2024teleabsence (traces instead of simulation).

## 6. Companion agents and social presence (`companion-hci`)

Why disclaimers will not stop people treating the presence as a person: reeves1996media,
nass2000mindlessness, epley2007seeing (anthropomorphism rises with loneliness).
biocca2003presence for measuring social presence. What companion chatbots do to people:
skjuve2021companion, ta2020social, laestadius2022toohuman ("too human" → dependence, "not
human enough" → rupture), maeda2024parasocial, maples2024loneliness (3% of 1,006 Replika users
say it halted suicidal ideation — the guardrail is not optional), defreitas2024companions
(loneliness reduction mediated by *feeling heard*). Design for the bereaved: odom2018honoring
(slowness, ritual, restraint), kim2024beside (participatory design of a continuing-bonds
artefact), brubaker2013beyond, sas2019futures. nikitina2018reminiscence and
zheng2025emotional are the nearest system precedents for the donor interviewer and for
user-configured support bots.

---

## 7. Cross-cutting themes

| Theme | Neuroscience | AI memory | Grief / HCI |
|---|---|---|---|
| Events as the unit of memory | zheng2022boundaries, zacks2007event | fountas2024emllm, park2023generative | xygkou2023 (users recount events) |
| Two stores + consolidation | kumaran2016cls, shaham2022consolidation | gutierrez2024hipporag, zhong2023memorybank | — |
| Reconstruction, not replay | schacter2007constructive, hirst2012remembering | gao2023citations, asai2023selfrag | henrickson2023thanabots (authorship) |
| Recall without a query | xiao2026memory | zulfikar2024memoro, pink2025episodic | steffen2011presence (spontaneous sense of presence) |
| Fidelity to a person | zhang2026turing | park2024thousand, serapio2023personality | campbell2025chatbots, karpus2025replicas |
| Harm and dependence | — | — | laestadius2022toohuman, lindemann2022deathbots, stroebe2010continuing |

## 8. Research agenda — where Kodama can publish

Gaps that none of the above papers close, and that Kodama's architecture is positioned to
study:

1. **Third-party ambient recall.** Every memory system and benchmark assumes the rememberer
   and the owner of the memories are the same agent. Kodama recalls a donor's memorome for a
   listener. A benchmark for *"what should surface for person B from person A's record, given
   B's current conversation"* does not exist. Build it from the L2 interview + listener
   sessions (Engramme's ambient-recall framing, section 6 of their paper, is the template).
2. **Provenance-bound presence.** Measure hallucination and abstention for a persona that must
   cite the donor's own words (ALCE metrics + LongMemEval abstention) and test whether
   citation-gating changes listeners' trust and grief outcomes.
3. **Interview-conditioned fidelity for a legacy persona.** Replicate park2024thousand's
   85%-of-test-retest result with the Kodama interview protocol and HEXACO/PVQ/MFQ
   instruments; report which parts of the interview carry the most predictive information.
4. **Continuing bonds with a conversational artefact: adaptive or externalised?** A
   longitudinal listener study using PGD criteria (prigerson2009pgd), the dual-process model,
   and meaning-making measures; the field currently has interview studies with ≤10 users.
5. **Design values from the HCI-of-death tradition applied to LLM presences.** Slowness,
   ritual, retirement (odom2018honoring, hollanek2024griefbots) as concrete interaction
   mechanics; evaluate against "always-on" companion defaults.
6. **The donor side as scalable dignity therapy.** Compare the interview protocol with
   chochinov2005dignity outcomes (sense of dignity, purpose, family-reported value of the
   generativity document).

Venues where the neighbouring papers appear: CHI and DIS (empirical HCI), FAccT (ethics),
*Philosophy & Technology* / *Ethics and Information Technology* (normative), *Death Studies*
/ *OMEGA* (grief), NeurIPS / ICLR / ACL (memory systems and benchmarks).

## 9. Maintaining this base

- Add papers to `papers.yaml` (fields documented in its header), then run
  `uv run inv research.fetch` and `uv run inv research.bib`.
- Keep the `note` field to one line that says *why it matters to Kodama*, not what the
  abstract says.
- When a design doc relies on a paper, cite its `key` inline (e.g. `[kumaran2016cls]`) so the
  BibTeX file resolves it.
- Discovery workflow used to build this: OpenAlex (`api.openalex.org/works?filter=cites:…`,
  `search=`), arXiv listing pages, Crossref for metadata verification, and OpenAlex
  `locations` for open-access copies when the publisher PDF is closed.
