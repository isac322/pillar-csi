// Drives the isometric figures. A figure is always in one of a few poses; changing pose
// moves only the parts that differ. Each part glides along its own guide and lands
// without overshoot, while its shadow gathers under it as the distance closes.
type Pt = [number, number];
export type Step = 1 | 2 | 3 | 4 | 5;
interface Move { to: Pt; show?: boolean; from?: Pt; via?: Pt[]; ms?: number; delay?: number }

export const reduced = matchMedia('(prefers-reduced-motion: reduce)');
const DRIVERS = ['agent', 'controller', 'node'];
const HOME: Pt = [0, 0];
const FRAMES = 40;

const parse = (s = '0,0') => s.split(',').map(Number) as Pt;
const css = ([x, y]: Pt) => `translate(${x.toFixed(2)}px, ${y.toFixed(2)}px)`;
const clamp = (v: number) => Math.min(1, Math.max(0, v));
/** A hand setting something down: quick away, long and gentle at the end. */
const settle = (t: number) => 1 - (1 - t) ** 4;
/** The same landing, but with a soft start for longer trips and departures. */
const glide = (t: number) => 1 - (1 - t ** 1.7) ** 3.4;

/** Evenly spaced points along a polyline with rounded elbows. */
function route(pts: Pt[], radius: number): (t: number) => Pt {
  const dense: Pt[] = [pts[0]];
  for (let i = 1; i < pts.length - 1; i++) {
    const [a, b, c] = [pts[i - 1], pts[i], pts[i + 1]];
    const toward = (q: Pt): Pt => {
      const len = Math.hypot(q[0] - b[0], q[1] - b[1]) || 1;
      const k = Math.min(radius, len / 2) / len;
      return [b[0] + (q[0] - b[0]) * k, b[1] + (q[1] - b[1]) * k];
    };
    const [s, e] = [toward(a), toward(c)];
    for (let j = 0; j <= 10; j++) {
      const u = j / 10;
      dense.push([0, 1].map((k) => (1 - u) ** 2 * s[k] + 2 * u * (1 - u) * b[k] + u * u * e[k]) as Pt);
    }
  }
  dense.push(pts[pts.length - 1]);
  const at = [0];
  for (let i = 1; i < dense.length; i++) at.push(at[i - 1] + Math.hypot(dense[i][0] - dense[i - 1][0], dense[i][1] - dense[i - 1][1]));
  const total = at[at.length - 1];
  return (t) => {
    const want = t * total;
    let i = 1;
    while (i < at.length - 1 && at[i] < want) i++;
    const u = clamp((want - at[i - 1]) / (at[i] - at[i - 1] || 1));
    return [0, 1].map((k) => dense[i - 1][k] + (dense[i][k] - dense[i - 1][k]) * u) as Pt;
  };
}

interface Piece { el: SVGGElement; shadow: SVGGElement | null; unit: number; slide: boolean }

export class Assembly {
  readonly root: HTMLElement;
  private pieces = new Map<string, Piece[]>();

  constructor(root: HTMLElement) {
    this.root = root;
    for (const svg of root.querySelectorAll<SVGSVGElement>('.scene')) {
      for (const el of svg.querySelectorAll<SVGGElement>('[data-part]')) {
        const name = el.dataset.part!;
        const piece = { el, shadow: svg.querySelector<SVGGElement>(`[data-shadow="${name}"]`), unit: Number(svg.dataset.u), slide: 'slide' in el.dataset };
        this.pieces.set(name, [...(this.pieces.get(name) ?? []), piece]);
      }
    }
    keepIoRunningOnlyOnScreen(root);
  }

  /** Images decoded, so the first build never plays with missing parts. */
  ready() {
    const shown = [...this.root.querySelectorAll<SVGImageElement>('.scene image')].filter((i) => i.getClientRects().length);
    return Promise.race([Promise.allSettled(shown.map((i) => Object.assign(new Image(), { src: i.href.baseVal }).decode())), new Promise((r) => setTimeout(r, 1800))]);
  }

  move(name: string, plan: (el: SVGGElement) => Move) {
    for (const piece of this.pieces.get(name) ?? []) {
      const { el, shadow } = piece;
      const { to, show = true, from, via = [], ms = 640, delay = 0 } = plan(el);
      const running = el.getAnimations().length > 0;
      const now = running ? getComputedStyle(el) : el.style;
      const m = new DOMMatrixReadOnly(now.transform || 'none');
      const start: Pt = from ?? [m.e, m.f];
      const alpha = from ? 0 : Number(now.opacity || 1);
      const goal = show ? 1 : 0;
      for (const a of [...el.getAnimations(), ...(shadow?.getAnimations() ?? [])]) a.cancel();

      const pose = (p: Pt, o: number) => ({ transform: css(p), opacity: o.toFixed(3) });
      Object.assign(el.style, pose(to, goal));
      if (shadow) Object.assign(shadow.style, this.shade(piece, to, goal));
      const lit = show && to[0] === 0 && to[1] === 0;
      const still = start[0] === to[0] && start[1] === to[1] && alpha === goal;
      if (reduced.matches || ms === 0 || still) {
        el.classList.toggle('lit', lit);
        continue;
      }
      el.classList.remove('lit');

      const along = route([start, ...via, to], piece.unit * 0.8);
      const ease = via.length || !show ? glide : settle;
      const body: Keyframe[] = [];
      const under: Keyframe[] = [];
      for (let i = 0; i <= FRAMES; i++) {
        const t = i / FRAMES;
        const p = along(ease(t));
        const o = show ? alpha + (1 - alpha) * clamp(t / (via.length ? 0.07 : 0.24)) : alpha * (1 - clamp((t - 0.2) / 0.6));
        body.push(pose(p, o));
        under.push(this.shade(piece, p, o));
      }
      const timing = { duration: ms, delay, fill: 'backwards' as const };
      const anim = el.animate(body, timing);
      shadow?.animate(under, timing);
      // The status lamp comes on once the part is seated.
      if (lit) anim.finished.then(() => el.classList.add('lit'), () => {});
    }
  }

  /** Shadow for a part held at `p` away from its seat: it slides off along the light and thins out. */
  private shade({ unit, slide, el }: Piece, p: Pt, o: number) {
    if (slide) {
      const open = 1 - clamp(Math.abs(p[0]) / Math.abs(parse(el.dataset.in)[0] || 1));
      return { transform: css(p), opacity: (o * open).toFixed(3) };
    }
    const h = Math.max(0, -p[1]);
    const near = clamp(1 - h / (1.5 * unit)) * clamp(1 - Math.abs(p[0]) / (0.4 * unit));
    const lift = Math.min(h, unit);
    return { transform: css([lift * 0.8, -lift * 0.08]), opacity: (o * near ** 1.6).toFixed(3) };
  }

  /** Pose for a step of the build. `prev` decides whether parts arrive from the carton. */
  step(next: Step, animate = true) {
    const prev = Number(this.root.dataset.step);
    this.root.dataset.step = String(next);
    const ms = (v: number) => (animate ? v : 0);
    const forward = next > prev;
    const unpack = next === 2 && forward && animate;
    this.carton(unpack);

    DRIVERS.forEach((name, i) =>
      this.move(name, (el) => {
        if (next === 1) return { to: parse(el.dataset.in), show: false, ms: ms(420) };
        if (next === 5) return { to: parse(el.dataset.out), ms: ms(1250), delay: i * 110 };
        if (unpack) {
          const path = el.dataset.path!.split(' ').map(parse);
          return { to: HOME, from: path[0], via: path.slice(1), ms: 1750, delay: 820 + i * 300 };
        }
        return { to: HOME, ms: ms(900), delay: prev === 5 ? i * 90 : 0 };
      }),
    );
    const arrive = (on: number, delay: number) => (el: SVGGElement): Move =>
      next >= on ? { to: HOME, ms: ms(1000), delay: forward ? ms(delay) : 0 } : { to: parse(el.dataset.in), show: false, ms: ms(460) };
    this.move('channel', arrive(3, 120));
    this.move('volume', arrive(4, 120));
    this.move('pod', arrive(4, 480));
  }

  private carton(opening: boolean) {
    for (const strip of this.root.querySelectorAll<SVGImageElement>('[data-frames]')) {
      const last = Number(strip.dataset.frames) - 1;
      const end = `translateY(${(-last * Number(strip.dataset.h)).toFixed(3)}px)`;
      for (const a of strip.getAnimations()) a.cancel();
      strip.style.transform = end;
      if (opening && !reduced.matches) {
        strip.animate([{ transform: 'translateY(0)' }, { transform: end }], { duration: 560, delay: 420, easing: `steps(${last}, end)`, fill: 'backwards' });
      }
    }
  }

  /** The hero builds itself once, slowly, then rests. */
  build() {
    const drop = (name: string, delay: number, ms = 1050) =>
      this.move(name, (el) => ({ to: HOME, from: parse(el.dataset.in), delay, ms }));
    this.root.dataset.step = 'done';
    DRIVERS.forEach((name, i) => drop(name, 200 + i * 170));
    drop('channel', 1050, 1150);
    drop('volume', 1800, 900);
    drop('pod', 2050, 1150);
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
