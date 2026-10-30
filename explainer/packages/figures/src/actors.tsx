import { defineTreeSlide } from "./treeSlide";

export const actors = defineTreeSlide({
  id: "actors",
  eyebrow: "Why · Who it is for",
  title: "A spirit in the tree keeps one person's judgement",
  caption: "Kodama, 木霊: in Japanese folklore, a spirit that lives in a tree.",
  notes:
    "Kodama, 木霊, is a spirit that lives in a tree in Japanese folklore. The tree stores a person's presence. The donor writes it while they are around, signs the limits, and corrects the guide before it is sealed: the need is to leave how I decide, not a copy of me. After they die or retire, the designated heirs consult it. Close relatives weigh a family choice the way the donor would; a successor hears why an offer was turned down; colleagues ask how the work was judged. Kodama speaks about the person, never as them, and cites.",
  facts: [],
  left: {
    heading: "The donor",
    tagline: "Leave how I decide, not a copy of me.",
    rows: [
      { title: "Writes it while around", sub: "In guided interviews, in their own words." },
      { title: "Signs the limits", sub: "What may be said, and what never may." },
      { title: "Stays in charge", sub: "Corrects the guide before it is sealed." },
    ],
  },
  right: {
    heading: "Designated heirs",
    tagline: "Kodama speaks about them, and cites.",
    rows: [
      { kicker: "Close relatives", title: "Weigh a family choice the way they would." },
      { kicker: "A successor", title: "Hear why they turned down an offer." },
      { kicker: "Colleagues", title: "Ask how they judged the work." },
    ],
  },
});
