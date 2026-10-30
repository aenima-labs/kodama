import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { SLIDES } from "@explainer/figures";
import { SlideFrame, SLIDE_H, SLIDE_W } from "./SlideFrame";
import { Gallery } from "./Gallery";
import { Presenter } from "./Presenter";

declare global {
  interface Window {
    __ready?: boolean;
    __setT?: (t: number) => void;
  }
}

async function fontsReady(): Promise<void> {
  const faces = [
    "400 20px 'IBM Plex Serif'",
    "600 20px 'IBM Plex Serif'",
    "italic 400 20px 'IBM Plex Serif'",
    "400 20px 'IBM Plex Mono'",
    "600 20px 'IBM Plex Mono'",
    "500 20px 'Cinzel Variable'",
    "600 20px 'Cinzel Variable'",
    "700 20px 'Cinzel Variable'",
  ];
  await Promise.all(faces.map((f) => document.fonts.load(f)));
  await document.fonts.ready;
}

/** One slide at native size and a chosen time; used by the render scripts. */
function Still({ id, t0 }: { id: string; t0: number | null }) {
  const index = Math.max(0, SLIDES.findIndex((s) => s.id === id));
  const fig = SLIDES[index];
  const [t, setT] = useState(t0 ?? fig?.duration ?? 0);
  const ready = useRef(false);

  useLayoutEffect(() => {
    window.__setT = (next: number) => flushSync(() => setT(next));
  }, []);

  useEffect(() => {
    if (ready.current) return;
    ready.current = true;
    fontsReady().then(() => {
      requestAnimationFrame(() => {
        window.__ready = true;
      });
    });
  }, []);

  if (!fig) return <div>Unknown slide: {id}</div>;
  return <SlideFrame fig={fig} index={index} t={t} />;
}

/** Every slide at its last frame, one per printed page. */
function Print() {
  useEffect(() => {
    fontsReady().then(() => {
      requestAnimationFrame(() => {
        window.__ready = true;
      });
    });
  }, []);
  return (
    <div className="print-root">
      {SLIDES.map((fig, i) => (
        <SlideFrame key={fig.id} fig={fig} index={i} t={fig.duration} />
      ))}
    </div>
  );
}

export function App() {
  const params = useMemo(() => new URLSearchParams(window.location.search), []);
  const mode = params.get("mode") ?? "present";
  const id = params.get("id") ?? SLIDES[0]?.id ?? "";
  const tParam = params.get("t");

  useEffect(() => {
    document.documentElement.style.background = mode === "present" || mode === "gallery" ? "#14170f" : "transparent";
    document.body.style.margin = "0";
  }, [mode]);

  if (mode === "still") return <Still id={id} t0={tParam === null ? null : Number(tParam)} />;
  if (mode === "print") return <Print />;
  if (mode === "gallery") return <Gallery initialId={id} />;
  return <Presenter />;
}

export { SLIDE_H, SLIDE_W };
