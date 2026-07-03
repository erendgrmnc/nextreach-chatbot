// Motion hooks shared by the landing page. Both respect
// prefers-reduced-motion by settling instantly on their final state.
import { RefObject, useEffect, useRef, useState } from "react";

function prefersReducedMotion(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

// useReveal flips `visible` once the element scrolls into view (one-shot).
export function useReveal<ElementType extends HTMLElement>(): {
  ref: RefObject<ElementType>;
  visible: boolean;
} {
  const ref = useRef<ElementType>(null);
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    if (prefersReducedMotion()) {
      setVisible(true);
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { threshold: 0.15 },
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  return { ref, visible };
}

const countUpDurationMs = 1400;

// useCountUp animates 0 → target once `start` becomes true.
export function useCountUp(target: number, start: boolean): number {
  const [current, setCurrent] = useState(0);

  useEffect(() => {
    if (!start) return;
    if (prefersReducedMotion()) {
      setCurrent(target);
      return;
    }
    let frame = 0;
    const startedAt = performance.now();
    const tick = (now: number) => {
      const progress = Math.min((now - startedAt) / countUpDurationMs, 1);
      const eased = 1 - Math.pow(1 - progress, 3);
      setCurrent(Math.round(target * eased));
      if (progress < 1) frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [target, start]);

  return current;
}
