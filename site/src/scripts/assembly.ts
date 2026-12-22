// Drives the isometric figures. A figure is always in one of a few poses; changing pose moves only
// the parts that differ, each along its own guide, with a decelerating settle and no overshoot.
type Pt = [number, number];
export type Step = 1 | 2 | 3 | 4 | 5;

export const reduced = matchMedia('(prefers-reduced-motion: reduce)');
const SETTLE = 'cubic-bezier(0.16, 1, 0.3, 1)';
const DRIVERS = ['agent', 'controller', 'node'];

const parse = (s = '0,0') => s.split(',').map(Number) as Pt;
const css = ([x, y]: Pt) => `translate(${x}px, ${y}px)`;
const HOME: Pt = [0, 0];

interface Move {
  to: Pt;
  show?: boolean;
  from?: Pt;
  via?: Pt[];
  ms?: number;
  delay?: number;
}

export class Assembly {
  readonly root: HTMLElement;
  private parts = new Map<string, SVGGElement[]>();

  constructor(root: HTMLElement) {
    this.root = root;
    for (const el of root.querySelectorAll<SVGGElement>('[data-part]')) {
      const name = el.dataset.part!;
      this.parts.set(name, [...(this.parts.get(name) ?? []), el]);
    }
    keepIoRunningOnlyOnScreen(root);
  }

  move(name: string, plan: (el: SVGGElement) => Move) {
    for (const el of this.parts.get(name) ?? []) {
      const { to, show = true, from, via = [], ms = 620, delay = 0 } = plan(el);
      const running = el.getAnimations().length > 0;
      const now = running ? getComputedStyle(el) : null;
      const start = from ? css(from) : now ? now.transform : el.style.transform || css(HOME);
      const startOpacity = from ? '0' : now ? now.opacity : el.style.opacity || '1';
      for (const a of el.getAnimations()) a.cancel();
      el.style.transform = css(to);
      el.style.opacity = show ? '1' : '0';
      if (reduced.matches || ms === 0 || (start === css(to) && startOpacity === el.style.opacity)) continue;
      el.animate(this.frames(start, startOpacity, from, via, to, show), { duration: ms, delay, fill: 'backwards', easing: via.length ? 'linear' : SETTLE });
    }
  }

  private frames(start: string, startOpacity: string, from: Pt | undefined, via: Pt[], to: Pt, show: boolean): Keyframe[] {
    const end = { transform: css(to), opacity: show ? 1 : 0 };
    if (!via.length || !from) return [{ transform: start, opacity: startOpacity }, ...(show ? [{ opacity: 1, offset: 0.25 }] : []), end];
    const pts = [from, ...via, to];
    const len = pts.map((p, i) => (i ? Math.hypot(p[0] - pts[i - 1][0], p[1] - pts[i - 1][1]) : 0));
    // The last leg is the one worth watching: it gets a longer share of the time and decelerates.
    len[len.length - 1] *= 1.9;
    const total = len.reduce((a, b) => a + b);
    let run = 0;
    return pts.map((p, i) => {
      run += len[i];
      const last = i === pts.length - 2;
      return { transform: css(p), opacity: i ? 1 : 0, offset: run / total, easing: i === 0 ? 'cubic-bezier(0.5, 0, 0.9, 0.6)' : last ? 'cubic-bezier(0.2, 0.75, 0.25, 1)' : 'linear' };
    });
  }

  /** Pose for a step of the build. `prev` decides whether parts arrive from the carton. */
  step(next: Step, animate = true) {
    const prev = Number(this.root.dataset.step);
    this.root.dataset.step = String(next);
    const ms = (v: number) => (animate ? v : 0);
    const forward = next > prev;

    DRIVERS.forEach((name, i) =>
      this.move(name, (el) => {
        if (next === 1) return { to: parse(el.dataset.in), show: false, ms: ms(360) };
        if (next === 5) return { to: parse(el.dataset.out), ms: ms(950), delay: i * 90 };
        if (next === 2 && forward) {
          const path = el.dataset.path!.split(' ').map(parse);
          return { to: HOME, from: path[0], via: path.slice(1), ms: ms(1700), delay: ms(260 + i * 240) };
        }
        return { to: HOME, ms: ms(700) };
      }),
    );
    const arrive = (on: number, delay = 0) => (el: SVGGElement): Move =>
      next >= on ? { to: HOME, ms: ms(900), delay: forward ? ms(delay) : 0 } : { to: parse(el.dataset.in), show: false, ms: ms(420) };
    this.move('channel', arrive(3, 120));
    this.move('volume', arrive(4, 120));
    this.move('pod', arrive(4, 520));
  }

  /** The hero builds itself once, slowly, then rests. */
  build() {
    const drop = (name: string, delay: number, ms = 900) =>
      this.move(name, (el) => ({ to: HOME, from: parse(el.dataset.in), delay, ms }));
    this.root.dataset.step = 'done';
    DRIVERS.forEach((name, i) => drop(name, 250 + i * 200));
    drop('channel', 1150);
    this.move('volume', (el) => ({ to: HOME, from: parse(el.dataset.in), delay: 1750 }));
    drop('pod', 2100);
  }

  label(name: string, value: string) {
    for (const t of this.root.querySelectorAll(`[data-text="${name}"]`)) t.textContent = value;
  }
}

/* I/O along the connection: paused by the visitor, off screen, or in a hidden tab. */
const figures = new Set<HTMLElement>();
const visible = new Set<Element>();
let pausedByUser = false;
const io = new IntersectionObserver((entries) => {
  for (const e of entries) e.isIntersecting ? visible.add(e.target) : visible.delete(e.target);
  syncIo();
});
function syncIo() {
  for (const f of figures) f.classList.toggle('io-on', visible.has(f) && !pausedByUser && !document.hidden && !reduced.matches);
}
function keepIoRunningOnlyOnScreen(root: HTMLElement) {
  figures.add(root);
  io.observe(root);
}
document.addEventListener('visibilitychange', syncIo);

export function wirePauseButtons() {
  const buttons = document.querySelectorAll<HTMLButtonElement>('[data-io-toggle]');
  const sync = () => {
    for (const b of buttons) {
      b.hidden = reduced.matches;
      b.querySelector('[data-io-label]')!.textContent = pausedByUser ? 'Play I/O' : 'Pause I/O';
      b.classList.toggle('is-paused', pausedByUser);
    }
    syncIo();
  };
  for (const b of buttons)
    b.addEventListener('click', () => {
      pausedByUser = !pausedByUser;
      sync();
    });
  reduced.addEventListener('change', sync);
  sync();
}
