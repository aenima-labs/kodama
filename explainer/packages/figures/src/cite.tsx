import { defineTreeSlide } from "./treeSlide";

export const cite = defineTreeSlide({
  id: "cite-or-abstain",
  eyebrow: "How · Cite or abstain",
  title: "Cite a page, or say it does not know",
  caption: "Words spoken before a page is read never reach the listener.",
  notes:
    "This is the rule that makes the product safe to trust. Three questions to the same presence, each passing through the tree. First, a question the memorome can answer: the model searches, reads the page about how Aino met Elias, cites it, and only then do its words pass, carrying their source. Second, a guess: if the model starts talking before it has read or cited any page this turn, the words are dropped at the gate and recorded as an uncited assertion; nothing invented reaches the listener. Third, an honest gap: Aino chose not to record why she picked Kaisa over her son as her successor, and the memorome has a named gap for it, marked as declined, so Kodama says so instead of filling the silence. The replies on the slide are illustrative; the gate is how the product works.",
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
