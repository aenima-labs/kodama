import { str } from "./data";
import { defineTreeSlide } from "./treeSlide";

export const cite = defineTreeSlide({
  id: "cite-or-abstain",
  eyebrow: "One turn · Cite or abstain",
  title: "Cite a page, or say it does not know",
  caption: "Replies are illustrative. The gate is real: words spoken before a page is read are dropped.",
  notes:
    "This is the rule that makes the product safe to trust. Three questions to the same presence, each passing through the tree. First, a question the memorome can answer: the model searches, reads the page about how Elias met Aino, cites it, and only then do its words pass, carrying their source. Second, a guess: if the model starts talking before it has read or cited any page this turn, the words are dropped at the gate and recorded as an uncited assertion; nothing invented reaches the listener. Third, an honest gap: Elias never spoke about grandchildren, and the memorome has a named gap for it, so Kodama says it does not know instead of filling the silence. Provenance is tracked per turn, not per sentence. The replies are illustrative; the gate behaviour is from the code.",
  facts: ["drop_reason_uncited"],
  centreLabel: "木霊 · The gate",
  rowH: 160,
  links: true,
  left: {
    heading: "A listener asks",
    tagline: "Three questions to the same presence.",
    rows: [
      { kicker: "Grounded", title: "“How did Elias meet Aino?”", variant: "quote", code: "search → read → cite" },
      { kicker: "Spoken first", title: "“What was his favourite song?”", variant: "quote", code: "no page read" },
      { kicker: "An honest gap", title: "“Did he have grandchildren?”", variant: "quote", code: "search → read → abstain" },
    ],
  },
  right: {
    heading: "What reaches them",
    tagline: "Nothing passes the gate without a page.",
    rows: [
      { kicker: "Kodama says", title: "They met at a dance in Tampere, in 1972.", code: "Source · events/meeting-aino.md" },
      { kicker: "Dropped, not spoken", title: "He loved the tango, I believe.", code: str("drop_reason_uncited"), variant: "negate" },
      { kicker: "Kodama says it does not know", title: "He never told me about children or grandchildren.", code: "Gap · voids/children.md", variant: "gap" },
    ],
  },
});
