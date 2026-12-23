// The pillar-csi stack as a kit of rendered isometric parts, in two compositions:
// `wide` puts the nodes side by side, `tall` stacks them like shelves in a rack.
// Part images and their offsets come from site/kit/render.py.
import { iso, type Box, type Iso, type P2 } from './iso';
import KIT from './kit.json';

export type Layout = 'wide' | 'tall';
type P3 = [number, number, number];
type Rect = [number, number, number, number];

const DROP = 8.2; // between the two shelves of the tall composition
const SLOT = { y: 1.75, w: 0.5 };
const PLATE: P3 = [5.6, 6, 0.9];
const SIZE = { pool: [2.8, 2.8, 1.35], agent: [1.9, 1.2, 0.86], controller: [2.1, 1.2, 0.8], node: [1.9, 1.2, 0.72], volume: [1.1, 1.4, 1], pod: [2, 2, 1.1] } as const;

interface Spec { U: number; W: P3; pod: P3; agent: P3; controller: P3; node: P3; view: { full: string; tight: string } }
const SPECS: Record<Layout, Spec> = {
  wide: {
    U: 44, W: [7, 0, 0],
    pod: [9.7, 1, 0], agent: [0.5, 4.25, 0], controller: [7.5, 4.25, 0], node: [10.15, 4.25, 0],
    view: { full: '-250 -186 748 656', tight: '-250 -76 748 546' },
  },
  tall: {
    U: 31, W: [0, 0, -DROP],
    pod: [1.3, 1, -DROP], agent: [0.5, 4.25, 0], controller: [0.5, 4.25, -DROP], node: [3.1, 4.25, -DROP],
    view: { full: '-178 -96 414 584', tight: '-178 -48 414 536' },
  },
};
const POOL: P3 = [0.5, 0.6, 0];
const VOLUME: P3 = [3.3, 1.3, 0];
const CARTON: P3 = [2.9, 2.3, 1.5];

const f1 = (v: number) => v.toFixed(1);
const xy = ([x, y]: P2) => `${f1(x)},${f1(y)}`;
const sub = (a: P2, b: P2): P2 => [a[0] - b[0], a[1] - b[1]];
const rect = (name: string) => (KIT as unknown as Record<string, Rect>)[name];

function sprite(g: Iso, name: string, at: P3) {
  const [rx, ry, rw, rh] = rect(name);
  const [x, y] = g.p(...at);
  return `<image href="/kit/${name}.webp" x="${f1(x + rx * g.U)}" y="${f1(y + ry * g.U)}" width="${f1(rw * g.U)}" height="${f1(rh * g.U)}"/>`;
}

/** Carton half: one tall strip of frames behind a window. `--f` picks the frame. */
function strip(g: Iso, side: 'back' | 'front', at: P3, frame = 0) {
  const [rx, ry, rw, rh] = rect(`carton-${side}`);
  const [x, y] = g.p(...at);
  const [w, h] = [rw * g.U, rh * g.U];
  return `<svg x="${f1(x + rx * g.U)}" y="${f1(y + ry * g.U)}" width="${f1(w)}" height="${f1(h)}" viewBox="0 0 ${f1(w)} ${f1(h)}"><image data-frames="${KIT.frames}" data-h="${h.toFixed(3)}" href="/kit/carton-${side}.webp" width="${f1(w)}" height="${(h * KIT.frames).toFixed(3)}"${frame ? ` y="${(-frame * h).toFixed(3)}"` : ''} preserveAspectRatio="none"/></svg>`;
}

export function scene(layout: Layout, opts: { id: string; pools: ('zfs' | 'lvm')[]; carton?: boolean }) {
  const s = SPECS[layout];
  const { U } = s;
  const g = iso(U);
  const wide = layout === 'wide';
  const y1 = SLOT.y + SLOT.w;
  const yc = SLOT.y + SLOT.w / 2;
  const [WX, , WZ] = s.W;

  const part = (name: string, cls: string, data: Record<string, string>, body: string, hidden = false) =>
    `<g class="part lit ${cls}" data-part="${name}"${Object.entries(data).map(([k, v]) => ` data-${k}="${v}"`).join('')}${hidden ? ' style="opacity:0"' : ''}>${body}</g>`;
  const shadow = (name: string, img: string, at: P3, hidden = false) =>
    `<g class="shadow" data-shadow="${name}"${hidden ? ' style="opacity:0"' : ''}>${sprite(g, `${img}-shadow`, at)}</g>`;
  const lift = (h: number) => `0,${f1(-h * U)}`;

  // Kernel plates
  const plate = (at: P3, name: string, title: string) => {
    const [x, y, z] = at;
    const [w, d] = PLATE;
    return (
      sprite(g, name, at) +
      g.textL([x + 0.52, y + d, z - 0.47], title, 'tx tx-plate') +
      (wide
        ? g.textL([x + w - 0.56, y + d, z - 0.47], 'Linux kernel', 'tx tx-plate tx-soft', 'text-anchor="end"')
        : g.textR([x + w, y + d - 0.52, z - 0.47], 'Linux kernel', 'tx tx-plate tx-soft'))
    );
  };
  const ground = sprite(g, 'plate-s-shadow', [0, 0, 0]) + sprite(g, 'plate-s-shadow', s.W);

  // The connection sits inside the plates: clip away what their front halves hide.
  const front = (x: number, z: number): Box => [x, y1, z - PLATE[2], PLATE[0], PLATE[1] - y1, PLATE[2]];
  let clips = `<clipPath id="${opts.id}-ch"><path clip-rule="evenodd" d="M-3000 -3000H3000V3000H-3000Z${g.hull(front(0, 0))}${g.hull(front(WX, WZ))}"/></clipPath>`;
  const lane = (cls: string, ...pts: P3[]) => `<path class="flow ${cls}" d="${g.line(pts.map((q) => g.p(...q)), false)}"/>`;
  const lanes = (at: (o: number) => P3[]) => lane('to-pod', ...at(-0.075)) + lane('to-pool', ...at(0.075));
  const keys = (prefix: string, at: P3) =>
    ['nvme', 'iscsi', 'nfs'].map((k) => `<g data-key="${k}">${sprite(g, `${prefix}-${k}`, at)}</g>`).join('');
  const X0 = VOLUME[0];
  const channelIn = wide ? lift(2.3) : xy(sub(g.p(2.2, 0), g.p(0, 0)));
  const colX = X0 + 2.6;
  const channelBody = wide
    ? sprite(g, 'channel', [X0, SLOT.y, 0]) + lanes((o) => [[X0 + 0.2, yc + o, -0.05], [X0 + 6.9, yc + o, -0.05]]) + keys('key', [5.68, SLOT.y, 0])
    : sprite(g, 'riser', [X0, SLOT.y, 0]) +
      lanes((o) => [[X0 + 0.2, yc + o, -0.05], [colX + 0.25 - o, yc + o, -0.05], [colX + 0.25 - o, y1, -0.05], [colX + 0.25 - o, y1, -DROP - 0.2]]) +
      lanes((o) => [[colX - 0.1, yc + o, -DROP - 0.05], [X0 + 0.1, yc + o, -DROP - 0.05]]) +
      keys('vkey', [colX, SLOT.y, -4.7]);
  const channel = `<g clip-path="url(#${opts.id}-ch)">${part('channel', 'channel', { in: channelIn }, channelBody)}</g>`;

  // One volume slides out of the pool like a drawer, and stays part of the pool.
  const [vw, vd, vh] = SIZE.volume;
  const [vx, vy] = VOLUME;
  clips += `<clipPath id="${opts.id}-dr"><path d="${g.hull([vx, vy, 0, vw + 0.05, vd, vh + 0.02])}"/></clipPath>`;
  const closed = xy(sub(g.p(0, 0), g.p(vw + 0.05, 0)));
  const volume =
    `<g clip-path="url(#${opts.id}-dr)">` +
    part('volume', 'volume', { in: closed, slide: '' }, sprite(g, 'volume', VOLUME) + g.textR([vx + vw, vy + vd / 2, 0.4], opts.pools[0] === 'lvm' ? 'LV' : 'zvol', 'tx tx-vol', 'data-text="volume" text-anchor="middle"')) +
    `</g>`;

  const pools = opts.pools
    .map((k, i) => part(`pool-${k}`, 'pool', { in: lift(1.6) }, sprite(g, `pool-${k}`, POOL) + g.textL([POOL[0] + 0.34, POOL[1] + SIZE.pool[1], k === 'zfs' ? 0.86 : 1.07], k === 'zfs' ? 'ZFS pool' : 'LVM group', k === 'zfs' ? 'tx tx-part' : 'tx tx-part tx-thin'), i > 0))
    .join('');
  const poolShadows = opts.pools.map((k, i) => shadow(`pool-${k}`, `pool-${k}`, POOL, i > 0)).join('');

  const [px, py, pz] = s.pod;
  const pod = part('pod', 'pod', { in: lift(wide ? 2.4 : 1.6) }, sprite(g, 'pod', s.pod) + g.textL([px + 0.38, py + 2, pz + 0.38], 'pod', 'tx tx-pod') + g.lamp([px + 1.68, py + 2, pz + 0.55]));

  // Drivers: out of the carton, along their guide, onto the plate.
  const cg = wide ? iso(U, 8.5 * U, 0.5 * U) : iso(U * 0.72, 4 * U, 0.35 * U);
  const inBox = cg.p(CARTON[0] / 2, CARTON[1] / 2, 0.1);
  const rail = (wide ? -2.55 : -1.6) * U;
  const out: P2 = [0, (wide ? -5 : -4.2) * U];
  let drivers = '';
  let lowerDrivers = '';
  let driverShadows = '';
  let g2 = '';
  let g5 = '';
  let prints = '';
  for (const name of ['agent', 'controller', 'node'] as const) {
    const at = s[name];
    const [w, d, h] = SIZE[name];
    const seat = g.p(at[0] + w / 2, at[1] + d / 2, at[2]);
    const upper = wide || name === 'agent';
    const railY = upper ? rail : 7.8 * U;
    const side = 5.7 * U; // the lower shelf is reached around the right edge
    const via: P2[] = upper
      ? [inBox, [inBox[0], railY], [seat[0], railY]]
      : [[inBox[0], inBox[1] - 1.2 * U], [inBox[0], inBox[1] - 1.8 * U], [side, inBox[1] - 1.8 * U], [side, railY], [seat[0], railY]];
    const mid = (h / 2) * U;
    const lid: P2 = [seat[0], seat[1] - (h + (wide ? 0.5 : 0.4)) * U];
    if (opts.carton) g2 += guide(g, upper ? [[inBox[0], inBox[1] - 1.5 * U], [inBox[0], railY - mid], [seat[0], railY - mid], lid] : [[side, inBox[1] + 1.4 * U], [side, railY - mid], [seat[0], railY - mid], lid]);
    const end: P2 = [seat[0] + out[0], seat[1] + out[1]];
    g5 += guide(g, [seat, [end[0], end[1] + 0.2 * U]]);
    prints += `<path class="print" d="${g.pad(at[0], at[1], at[2], w, d, 0.2)}"/>`;
    driverShadows += shadow(name, name, at);
    const body = part(
      name, 'driver',
      { in: lift(1.7), out: xy(out), path: via.map((q) => xy(sub(q, seat))).join(' ') },
      sprite(g, name, at) + g.textL([at[0] + 0.23, at[1] + d, at[2] + h * 0.3], name, `tx tx-part${name === 'controller' ? ' tx-long' : ''}`) + g.lamp([at[0] + w - 0.2, at[1] + d, at[2] + h * 0.7]),
    );
    if (upper) drivers += body;
    else lowerDrivers += body;
  }

  // Protocol callout: beside the cable, clear of every plate.
  const gap = 6.3;
  const at: P2 = wide ? g.p(gap, 7.9) : [4.5 * U, 5 * U];
  const [lx, ly] = wide ? [at[0] - 10, at[1] + 6] : at;
  const row = (dy: number, cls: string, key: string, v: string) => `<text class="${cls}" data-text="${key}" x="${f1(lx)}" y="${f1(ly + dy)}">${v}</text>`;
  const callout =
    `<g class="callout" text-anchor="${wide ? 'end' : 'start'}">` +
    (wide ? `<path class="leader" d="${g.line([g.p(gap, y1 + 0.14, -0.32), at], false)}"/>` : '') +
    row(0, 'c-name', 'proto', 'NVMe-oF/TCP') +
    row(wide ? 23 : 18, 'c-mono', 'from', 'nvmet') +
    row(wide ? 42 : 34, 'c-mono', 'to', 'to nvme_tcp') +
    row(wide ? 61 : 50, 'c-mono', 'port', 'port 4420') +
    `</g>`;

  const ctop = wide ? g.p(gap, yc, 0.5) : ([0, 0] as P2);
  const ptop = g.p(px + 1, py + 1, pz + 1.7);
  const carton = opts.carton
    ? { back: `<g class="carton">${sprite(cg, 'carton-back-0-shadow', [0, 0, 0])}${strip(cg, 'back', [0, 0, 0])}</g>`, front: `<g class="carton">${strip(cg, 'front', [0, 0, 0])}${cg.textL([0.3, CARTON[1] + 0.03, 0.5], 'pillar-csi', 'tx tx-carton')}</g>` }
    : { back: '', front: '' };
  const guideAt = (k: number, body: string) => `<g class="guide" data-guide="${k}">${body}</g>`;

  const body =
    `<defs>${clips}</defs>` +
    ground + plate([0, 0, 0], 'plate-s', 'Storage node') +
    plate(s.W, wide ? 'plate-w' : 'plate-s', 'Worker') +
    `<g class="prints">${prints}</g>` +
    poolShadows + shadow('pod', 'pod', s.pod) + driverShadows +
    guideAt(5, g5) + pools + channel + shadow('volume', 'volume', VOLUME) + volume + pod +
    guideAt(2, g2) + carton.back + drivers + carton.front + lowerDrivers +
    (wide ? guideAt(3, guide(g, [[ctop[0], ctop[1] - 1.9 * U], ctop])) : '') +
    guideAt(4, guide(g, [[ptop[0], ptop[1] - (wide ? 1.7 : 0.8) * U], ptop])) +
    callout;
  return { body, view: s.view, U };
}

/** Hairline travel guide with rounded elbows, ending in a small dot. */
function guide(g: Iso, pts: P2[]) {
  let d = `M${f1(pts[0][0])} ${f1(pts[0][1])}`;
  for (let i = 1; i < pts.length - 1; i++) {
    const [a, b, c] = [pts[i - 1], pts[i], pts[i + 1]];
    const toward = (q: P2): P2 => {
      const len = Math.hypot(q[0] - b[0], q[1] - b[1]);
      const r = Math.min(0.5 * g.U, len / 2) / len;
      return [b[0] + (q[0] - b[0]) * r, b[1] + (q[1] - b[1]) * r];
    };
    const [s, e] = [toward(a), toward(c)];
    d += `L${xy(s)}Q${xy(b)} ${xy(e)}`;
  }
  const end = pts[pts.length - 1];
  return `<path class="gl" d="${d}L${xy(end)}"/><circle class="gd" cx="${f1(end[0])}" cy="${f1(end[1])}" r="2.5"/>`;
}

/** The carton, open and empty. */
export function emptyBox(U = 74) {
  const g = iso(U);
  const last = KIT.frames - 1;
  const body = sprite(g, 'carton-back-0-shadow', [0, 0, 0]) + strip(g, 'back', [0, 0, 0], last) + strip(g, 'front', [0, 0, 0], last) + g.textL([0.3, CARTON[1] + 0.03, 0.5], 'pillar-csi', 'tx tx-carton');
  const [x, y, w, h] = rect('carton-back');
  return { body, view: [(x - 0.2) * U, (y - 0.1) * U, (w + 0.9) * U, (h + 1.2) * U].map(f1).join(' ') };
}

/** Drawing window that fits a loose part and its shadow. */
export function looseView(name: string, U = 48) {
  const [x, y, w, h] = rect(name);
  const pad = 0.42;
  return {
    view: [x * U - pad * U, y * U - 0.25 * U, (w + 2 * pad) * U, (h + 0.6) * U].map(f1).join(' '),
    ratio: (w + 2 * pad) / (h + 0.6),
    body: { shadow: sprite(iso(U), `${name}-shadow`, [0, 0, 0]), part: sprite(iso(U), name, [0, 0, 0]) },
  };
}
