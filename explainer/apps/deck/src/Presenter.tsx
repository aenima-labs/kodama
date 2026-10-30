import { useCallback, useEffect, useRef, useState } from "react";
import { SLIDES } from "@explainer/figures";
import { SlideFrame, SLIDE_H, SLIDE_W } from "./SlideFrame";
import { useClock, useFit } from "./hooks";

function startIndex(): number {
  const n = Number(window.location.hash.replace("#", ""));
  return Number.isFinite(n) && n >= 1 && n <= SLIDES.length ? n - 1 : 0;
}

export function Presenter() {
  const host = useRef<HTMLDivElement>(null);
  const { scale, dx, dy } = useFit(host);
  const [idx, setIdx] = useState(startIndex);
  const [shown, setShown] = useState(0);
  const [notes, setNotes] = useState(false);
  const clock = useClock();
  const fig = SLIDES[idx];

  const enter = useCallback(
    (i: number, atEnd: boolean) => {
      const f = SLIDES[i];
      if (!f) return;
      setIdx(i);
      window.history.replaceState(null, "", `#${i + 1}`);
      if (atEnd) {
        setShown(f.steps.length);
        clock.jump(f.duration);
      } else {
        setShown(0);
        clock.jump(0);
      }
    },
    [clock],
  );

  const next = useCallback(() => {
    if (!fig) return;
    if (shown < fig.steps.length) {
      const step = fig.steps[shown];
      if (step) clock.playTo(step.to);
      setShown(shown + 1);
    } else if (idx < SLIDES.length - 1) {
      enter(idx + 1, false);
    }
  }, [fig, shown, idx, clock, enter]);

  const prev = useCallback(() => {
    if (!fig) return;
    if (shown > 0) {
      const back = shown - 1;
      setShown(back);
      clock.jump(back === 0 ? 0 : (fig.steps[back - 1]?.to ?? 0));
    } else if (idx > 0) {
      enter(idx - 1, true);
    }
  }, [fig, shown, idx, clock, enter]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (["ArrowRight", "ArrowDown", " ", "PageDown", "Enter"].includes(e.key)) {
        e.preventDefault();
        next();
      } else if (["ArrowLeft", "ArrowUp", "PageUp", "Backspace"].includes(e.key)) {
        e.preventDefault();
        prev();
      } else if (e.key === "Home") {
        enter(0, false);
      } else if (e.key === "End") {
        enter(SLIDES.length - 1, true);
      } else if (e.key === "f") {
        if (document.fullscreenElement) void document.exitFullscreen();
        else void document.documentElement.requestFullscreen();
      } else if (e.key === "n") {
        setNotes((v) => !v);
      } else if (e.key === "g") {
        window.location.search = `?mode=gallery&id=${fig?.id ?? ""}`;
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [next, prev, enter, fig]);

  if (!fig) return null;
  return (
    <div
      ref={host}
      style={{ position: "fixed", inset: 0, overflow: "hidden", background: "#14170f" }}
      onClick={(e) => (e.clientX > window.innerWidth / 3 ? next() : prev())}
    >
      <div
        className="fit"
        style={{
          width: SLIDE_W,
          height: SLIDE_H,
          transform: `translate(${dx}px, ${dy}px) scale(${scale})`,
        }}
      >
        <SlideFrame fig={fig} index={idx} t={clock.t} />
      </div>
      {notes && (
        <div
          style={{
            position: "fixed",
            left: 0,
            right: 0,
            bottom: 0,
            padding: "18px 28px",
            background: "rgba(20,23,15,0.94)",
            color: "#e6dfcf",
            font: "18px/1.5 'IBM Plex Serif', serif",
          }}
        >
          {fig.notes}
        </div>
      )}
    </div>
  );
}
