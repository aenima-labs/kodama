import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { SLIDE_H, SLIDE_W } from "./SlideFrame";

/** Scale that fits a 1920 x 1080 slide inside the element. */
export function useFit(ref: RefObject<HTMLElement | null>): {
  scale: number;
  dx: number;
  dy: number;
} {
  const [box, setBox] = useState({ w: 1920, h: 1080 });
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setBox({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    setBox({ w: el.clientWidth, h: el.clientHeight });
    return () => ro.disconnect();
  }, [ref]);
  const scale = Math.min(box.w / SLIDE_W, box.h / SLIDE_H);
  return {
    scale,
    dx: (box.w - SLIDE_W * scale) / 2,
    dy: (box.h - SLIDE_H * scale) / 2,
  };
}

/**
 * Moves t towards a target at real time (rate 1), or jumps there when the
 * viewer prefers reduced motion. `jump` sets t immediately.
 */
export function useClock(): {
  t: number;
  playing: boolean;
  playTo: (target: number) => void;
  jump: (t: number) => void;
  pause: () => void;
} {
  const [t, setT] = useState(0);
  const [playing, setPlaying] = useState(false);
  const target = useRef(0);
  const cur = useRef(0);
  const raf = useRef(0);
  const last = useRef(0);

  const stop = () => {
    cancelAnimationFrame(raf.current);
    setPlaying(false);
  };

  const loop = (now: number) => {
    const dt = Math.min(0.1, (now - last.current) / 1000);
    last.current = now;
    if (cur.current < target.current) {
      cur.current = Math.min(target.current, cur.current + dt);
      setT(cur.current);
      raf.current = requestAnimationFrame(loop);
    } else {
      setPlaying(false);
    }
  };

  const playTo = (to: number) => {
    target.current = to;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      cur.current = to;
      setT(to);
      return;
    }
    cancelAnimationFrame(raf.current);
    last.current = performance.now();
    setPlaying(true);
    raf.current = requestAnimationFrame(loop);
  };

  const jump = (to: number) => {
    stop();
    target.current = to;
    cur.current = to;
    setT(to);
  };

  useEffect(() => () => cancelAnimationFrame(raf.current), []);

  return { t, playing, playTo, jump, pause: stop };
}
