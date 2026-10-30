import { C } from "@explainer/kit";
import { maturityOf } from "./data";
import { defineTreeSlide } from "./treeSlide";

export const rings = defineTreeSlide({
  id: "tree-rings",
  eyebrow: "What · What we capture",
  title: "Four layers. The limits sit at the centre.",
  caption: "Heirs may decline the archive or end it. They may never widen what the donor authorised.",
  notes:
    "What we capture, read from the heartwood out, in the same four layers as the final deck. L0, redlines: what may never be said, signed alongside the will. Twenty-three rules are written; a keyword gate for two of them, professional advice and crisis routing, runs today, so the ring is a prototype. L1, calibration: six instruments in the donor app, HEXACO, PVQ, MFQ, ECR-R, NFC and CRT, feed the persona spec; this runs end to end. L2, artefacts: letters, writing, recordings, the professional record; photos and video are staged and captioned today, letters are not ingested yet. L3, the interview: six modules are scripted; the guided flow is next. Gold chips mark prototypes.",
  facts: ["ring_redlines", "ring_persona", "ring_artefacts", "ring_interview", "safety_rule_count"],
  rings: [
    { code: "L0", color: C.oxblood },
    { code: "L1", color: C.ochre },
    { code: "L2", color: C.goldTan },
    { code: "L3", color: C.moss },
  ],
  centreLabel: "Cross-section · heartwood first",
  rowH: 220,
  left: {
    heading: "The limits",
    tagline: "Signed first, checked every turn.",
    rows: [
      { kicker: "L0", title: "Redlines", sub: "What may never be said. 23 rules written, two enforced.", maturity: maturityOf("ring_redlines") },
      { kicker: "L1", title: "Calibration", sub: "Six instruments set how this person reasons and speaks.", maturity: maturityOf("ring_persona") },
    ],
  },
  right: {
    heading: "The person",
    tagline: "Gathered in life, and cited.",
    rows: [
      { kicker: "L2", title: "Artefacts", sub: "Letters, recordings, photos. Photos and video are read today.", maturity: maturityOf("ring_artefacts") },
      { kicker: "L3", title: "Interview", sub: "Six modules scripted. The guided flow comes next.", maturity: maturityOf("ring_interview") },
    ],
  },
});
