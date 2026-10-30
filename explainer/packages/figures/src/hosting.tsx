import { str } from "./data";
import { defineTreeSlide } from "./treeSlide";

export const hosting = defineTreeSlide({
  id: "hosting",
  eyebrow: "How · Two ways to run",
  title: "Hosted for convenience, local for ownership",
  caption: "Dashed is not built. The same open models already run on a laptop in the local stack.",
  notes: `The same presence is designed to run two ways. Hosted is what runs today, on Google Cloud: each person's compiled pages in a folder of their own, fast hosted models for speech, language and voice, and reach from anywhere: the donor and listener apps, a voice line and the operator desk. Local is the promise of ownership: a device in the house with the memory and every model on it, unlocked in person with a tap. The device itself is designed, not built, so it is drawn dashed. The open models it would use, ${str("local_llm_model")} for language, faster-whisper ${str("local_stt_model")} for speech and Piper for the voice, already run on a developer laptop in the local stack. The customer will choose.`,
  facts: ["hosted_stt_model", "hosted_llm_model", "hosted_tts_model", "local_llm_model", "local_stt_model", "local_tts_voice", "local_device"],
  left: {
    heading: "Hosted",
    tagline: "Running today, on Google Cloud.",
    frame: "running",
    rows: [
      { title: "Memory in the cloud", sub: "Each person's pages in a folder of their own." },
      { title: "Fast hosted models", sub: "Speech, language and voice, as services.", code: `${str("hosted_stt_model")} · ${str("hosted_llm_model")} · ElevenLabs` },
      { title: "Reachable anywhere", sub: "Two apps, a voice line, the operator desk." },
    ],
  },
  right: {
    heading: "Local",
    tagline: "Ownership: nothing leaves the house.",
    frame: "planned",
    rows: [
      { title: "Memory on the device", sub: "Raw words fixed, pages compiled at home." },
      { title: "Open models on the device", sub: "Speech, language, voice and embeddings.", code: `${str("local_llm_model")} · faster-whisper · Piper` },
      { title: "Unlocked in person", sub: "A tap on an NFC tag opens it." },
    ],
  },
});
