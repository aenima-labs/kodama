import { useEffect, useRef, useState } from "react";
import { SLIDES } from "@explainer/figures";
import { stepIndexAt } from "@explainer/kit";
import { SlideFrame, SLIDE_H, SLIDE_W } from "./SlideFrame";
import { useClock, useFit } from "./hooks";

export function Gallery({ initialId }: { initialId: string }) {
  const start = Math.max(0, SLIDES.findIndex((s) => s.id === initialId));
  const [idx, setIdx] = useState(start);
  const host = useRef<HTMLDivElement>(null);
  const { scale, dx, dy } = useFit(host);
  const clock = useClock();
  const fig = SLIDES[idx];

  useEffect(() => {
    if (fig) clock.jump(fig.duration);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [idx]);

  if (!fig) return null;
  const step = stepIndexAt(fig.steps, clock.t);

  return (
    <div className="gallery">
      <aside>
        {SLIDES.map((s, i) => (
          <button key={s.id} className={i === idx ? "on" : ""} onClick={() => setIdx(i)}>
            {String(i + 1).padStart(2, "0")} {s.id}
          </button>
        ))}
      </aside>
      <main>
        <div className="stage" ref={host}>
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
        </div>
        <div className="bar">
          <button onClick={() => (clock.playing ? clock.pause() : (clock.jump(0), clock.playTo(fig.duration)))}>
            {clock.playing ? "pause" : "play"}
          </button>
          {fig.steps.map((s, i) => (
            <button key={s.id} onClick={() => clock.jump(s.to)} style={{ opacity: i === step ? 1 : 0.6 }}>
              {i + 1} {s.label}
            </button>
          ))}
          <input
            type="range"
            min={0}
            max={fig.duration}
            step={0.01}
            value={clock.t}
            onChange={(e) => clock.jump(Number(e.target.value))}
          />
          <span>
            t {clock.t.toFixed(2)} / {fig.duration.toFixed(1)} s
          </span>
        </div>
      </main>
    </div>
  );
}
