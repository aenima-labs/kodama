import { defineTreeSlide } from "./treeSlide";

export const cite = defineTreeSlide({
  id: "cite-or-abstain",
  eyebrow: "Technology · Cite or abstain",
  title: "Cite a page, or say it does not know",
  caption: "Why: a family must never hear, in her name, something she did not say.",
  notes:
    "Javier promised you a guide that cites or abstains. This is how we enforce it, not as a prompt but as a gate in the software. Three questions, three outcomes. A grounded question: the guide searches, reads the page, cites it, and only then do its words pass. A guess: if the model starts talking before it has read a page, those words are dropped at the gate and never spoken. And an honest gap: something she chose to keep private is a named gap in the memorome, so the guide says so instead of filling the silence. That is the contract. Now let me show it to you, live.",
  facts: [],
  centreLabel: "木霊 · The gate",
  rowH: 160,
  links: true,
  left: {
    heading: "A listener asks",
    tagline: "Three questions to the same presence.",
    rows: [
      { kicker: "Grounded", title: "“How did Aino meet Elias?”", variant: "quote", code: "search → read → cite" },
      { kicker: "Spoken first", title: "“What was her favourite song?”", variant: "quote", code: "no page read" },
      { kicker: "An honest gap", title: "“Why Kaisa and not Mikko?”", variant: "quote", code: "search → read → abstain" },
    ],
  },
  right: {
    heading: "What reaches them",
    tagline: "Nothing passes the gate without a page.",
    rows: [
      { kicker: "Kodama says", title: "They met at a dance in Tampere, in 1972.", code: "Source · events/meeting-elias.md" },
      { kicker: "Dropped, not spoken", title: "She loved the tango, I believe.", code: "No source", variant: "negate" },
      { kicker: "Kodama says it does not know", title: "She chose to keep that private, and I respect it.", code: "Gap · voids/succession-reasons.md", variant: "gap" },
    ],
  },
});
