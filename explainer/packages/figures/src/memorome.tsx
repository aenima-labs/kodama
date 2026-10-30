import { page } from "./data";
import { defineTreeSlide } from "./treeSlide";

export const memoromeFigure = defineTreeSlide({
  id: "memorome",
  eyebrow: "How · The memorome",
  title: "What was given stays fixed. The rest is compiled.",
  caption: "Elias is an example donor. The pages on the right are his real starter memorome.",
  notes:
    "How memory grows. What the donor gave stays fixed: transcripts, recordings, photos and letters, questionnaire answers; the raw folder is never edited. What Kodama understands is compiled into linked pages: a person, an event, what is recalled with it, and named gaps, which are pages too, so the guide knows what it was never told. Onboarding, interviews and the memorizer compile the pages. Elias Karvonen is an example donor, not a real person; the page titles come from his starter memorome in the repo.",
  facts: ["raw_immutable"],
  left: {
    heading: "Immutable",
    tagline: "What the donor gave, never edited.",
    rows: [
      { title: "Transcripts", sub: "Every session, as it was spoken." },
      { title: "Recordings", sub: "The voice itself." },
      { title: "Photos and letters", sub: "As given, with captions beside them." },
      { title: "Questionnaire answers", sub: "The six calibration instruments." },
    ],
  },
  right: {
    heading: "Compiled",
    tagline: "Linked pages Kodama writes from it.",
    rows: [
      { kicker: "A person", title: page("entities/aino-karvonen").title },
      { kicker: "An event", title: page("events/meeting-aino").title },
      { kicker: "Recalled with it", title: page("events/summer-cottage").title },
      { kicker: "A named gap", title: page("voids/children").title, code: "voids/children.md", variant: "gap" },
    ],
  },
});
