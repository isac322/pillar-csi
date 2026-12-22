// The pillar-csi stack as a kit of isometric parts, in two compositions:
// `wide` puts the nodes side by side, `tall` stacks them like shelves in a rack.
import { iso, type Box, type Iso, type P2 } from './iso';

export type Layout = 'wide' | 'tall';

interface Spec {
  U: number;
  S: Box;
  W: Box;
  slot: { y: number; w: number; dep: number; s: [number, number]; w2: [number, number] };
  pool: Box;
  drawer: Box;
  pod: Box;
  agent: Box;
  controller: Box;
  node: Box;
  view: { full: string; tight: string };
}

const H = 7.2; // drop between the two shelves of the tall composition

const SPECS: Record<Layout, Spec> = {
  wide: {
    U: 44,
    S: [0, 0, -0.9, 5.4, 6, 0.9],
    W: [6.8, 0, -0.9, 5.6, 6, 0.9],
    slot: { y: 1.75, w: 0.5, dep: 0.4, s: [3.3, 5.4], w2: [6.8, 9.9] },
    pool: [0.5, 0.6, 0, 2.8, 2.8, 1.35],
    drawer: [3.3, 1.3, 0, 1.1, 1.4, 1.05],
    pod: [9.4, 1, 0, 2, 2, 1.35],
    agent: [0.5, 4.1, 0, 1.9, 1.2, 1],
    controller: [7.45, 4.1, 0, 2.1, 1.2, 0.85],
    node: [10.15, 4.1, 0, 1.9, 1.2, 0.85],
    view: { full: '-246 -204 738 660', tight: '-246 -80 738 536' },
  },
  tall: {
    U: 33,
    S: [0, 0, -0.8, 5, 5, 0.8],
    W: [0, 0, -H - 0.8, 5, 5, 0.8],
    slot: { y: 1.4, w: 0.5, dep: 0.4, s: [2.7, 5], w2: [2.2, 5] },
    pool: [0.4, 0.5, 0, 2.3, 2.3, 1.3],
    drawer: [2.7, 1.0, 0, 0.95, 1.3, 0.95],
    pod: [0.4, 0.7, -H, 1.9, 1.9, 1.25],
    agent: [0.7, 3.6, 0, 1.8, 1.05, 0.9],
    controller: [2.8, 3.6, -H, 2, 1.05, 0.8],
    node: [0.7, 3.6, -H, 1.8, 1.05, 0.8],
    view: { full: '-164 -84 384 520', tight: '-156 -62 376 498' },
  },
};

const xy = ([x, y]: P2) => `${x.toFixed(1)},${y.toFixed(1)}`;
const sub = (a: P2, b: P2): P2 => [a[0] - b[0], a[1] - b[1]];
const base = (g: Iso, [x, y, z, w, d]: Box) => g.p(x + w / 2, y + d / 2, z);

function part(name: string, cls: string, data: Record<string, string>, body: string, hidden = false) {
  const attrs = Object.entries(data)
    .map(([k, v]) => ` data-${k}="${v}"`)
    .join('');
  return `<g class="part ${cls}" data-part="${name}"${attrs}${hidden ? ' style="opacity:0"' : ''}>${body}</g>`;
}

/** Kernel plate: a pegboard base with an empty slot where the connection will go. */
function plate(g: Iso, b: Box, slot: Spec['slot'], sx: [number, number], taken: Box[], front: string, side?: string) {
  const [x, y, z, w, d, h] = b;
  const Z = z + h;
  const { y: sy, w: sw, dep } = slot;
  let holes = '';
  const [rx, ry] = [0.085 * 1.2247 * g.U, 0.085 * 0.7071 * g.U];
  for (let hx = x + 0.35; hx < x + w - 0.1; hx += 0.6)
    for (let hy = y + 0.35; hy < y + d - 0.1; hy += 0.6) {
      const hit = taken.some((q) => hx > q[0] - 0.12 && hx < q[0] + q[3] + 0.12 && hy > q[1] - 0.12 && hy < q[1] + q[4] + 0.12);
      if (hit || (hy > sy - 0.2 && hy < sy + sw + 0.2 && hx > sx[0] - 0.2)) continue;
      const [cx, cy] = g.p(hx, hy, Z);
      holes += `M${(cx - rx).toFixed(1)} ${cy.toFixed(1)}a${rx.toFixed(1)} ${ry.toFixed(1)} 0 1 0 ${(2 * rx).toFixed(1)} 0a${rx.toFixed(1)} ${ry.toFixed(1)} 0 1 0 ${(-2 * rx).toFixed(1)} 0`;
    }
  const slotTop = g.poly([sx[0], sy, Z], [sx[1], sy, Z], [sx[1], sy + sw, Z], [sx[0], sy + sw, Z]);
  const opensRight = Math.abs(sx[1] - (x + w)) < 0.01;
  const wall = g.poly([sx[0], sy, Z], [sx[1], sy, Z], [sx[1] - (opensRight ? 0 : dep), sy, Z - dep], [sx[0], sy, Z - dep]);
  return (
    `<g class="plate">` +
    g.box(b) +
    g.path('holes', holes) +
    g.path('slot', slotTop) +
    g.path('slot-wall', wall) +
    (opensRight ? g.path('slot', g.poly([sx[1], sy, Z], [sx[1], sy + sw, Z], [sx[1], sy + sw, Z - dep], [sx[1], sy, Z - dep])) : '') +
    g.textL([x + 0.25, y + d, z + 0.32], front, 'tx tx-plate') +
    (side ?? '') +
    `</g>`
  );
}

function poolZfs(g: Iso, b: Box) {
  const [x, y, z, w, d, h] = b;
  let s = g.box(b);
  for (const [i, j] of [[0, 0], [1, 0], [0, 1], [1, 1]])
    s += g.stud(x + w * (0.27 + 0.46 * i), y + d * (0.27 + 0.46 * j), z + h, w * 0.17, 0.32) +
      g.stud(x + w * (0.27 + 0.46 * i), y + d * (0.27 + 0.46 * j), z + h + 0.32, w * 0.05, 0.05);
  return s + g.textL([x + 0.2, y + d, z + h - 0.58], 'ZFS pool', 'tx tx-part');
}

function poolLvm(g: Iso, b: Box) {
  const [x, y, z, w, d] = b;
  const s = [0, 0.56, 1.12].map((dz, i) => g.box([x + (i === 1 ? 0.12 : 0), y + (i === 1 ? 0.12 : 0), z + dz, w - (i === 1 ? 0.12 : 0), d - (i === 1 ? 0.12 : 0), 0.52]));
  return s.join('') + g.textL([x + 0.2, y + d, z + 1.24], 'LVM group', 'tx tx-part');
}

const agentPart = (g: Iso, [x, y, z, w, d, h]: Box) =>
  g.box([x, y, z, w, d, h]) + g.box([x + 0.2, y + 0.25, z + h, w * 0.42, d - 0.5, 0.24]) + g.stud(x + w * 0.76, y + d / 2, z + h, 0.22, 0.16) +
  g.textL([x + 0.17, y + d, z + 0.34], 'agent', 'tx tx-part');
const controllerPart = (g: Iso, [x, y, z, w, d, h]: Box) =>
  g.box([x, y, z, w, d, h]) + [0.2, 0.5, 0.8].map((k) => g.stud(x + w * k, y + d / 2, z + h, 0.22, 0.16)).join('') +
  g.textL([x + 0.15, y + d, z + 0.28], 'controller', 'tx tx-part');
const nodePart = (g: Iso, [x, y, z, w, d, h]: Box) =>
  g.box([x, y, z, w, d, h]) + g.stud(x + w / 2, y + d / 2, z + h, 0.42, 0.2) + g.stud(x + w / 2, y + d / 2, z + h + 0.2, 0.18, 0.14) +
  g.textL([x + 0.17, y + d, z + 0.28], 'node', 'tx tx-part');

/** Open carton. Parts travel between its back walls and its front walls. */
function carton(g: Iso) {
  const [w, d, h] = [2.7, 2.1, 1.45];
  const back =
    g.path('shade', g.poly([0, d, 0], [0.4, d + 0.5, 0], [w + 0.4, d + 0.5, 0], [w + 0.4, 0.3, 0], [w, 0, 0])) +
    g.path('in-f', g.poly([0, 0, 0], [w, 0, 0], [w, d, 0], [0, d, 0])) +
    g.path('in-l', g.poly([0, 0, 0], [0, 0, h], [w, 0, h], [w, 0, 0])) +
    g.path('in-r', g.poly([0, 0, 0], [0, 0, h], [0, d, h], [0, d, 0])) +
    g.path('t', g.poly([0, 0, h], [w, 0, h], [w - 0.12, -0.45, h + 0.62], [0.12, -0.45, h + 0.62])) +
    g.path('r', g.poly([0, 0, h], [0, d, h], [-0.45, d - 0.12, h + 0.62], [-0.45, 0.12, h + 0.62]));
  const front =
    g.path('l', g.poly([0, d, 0], [0, d, h], [w, d, h], [w, d, 0])) +
    g.path('r', g.poly([w, 0, 0], [w, 0, h], [w, d, h], [w, d, 0])) +
    g.path('t', g.poly([0, d, h], [w, d, h], [w - 0.1, d + 0.36, h - 0.06], [0.1, d + 0.36, h - 0.06])) +
    g.path('t', g.poly([w, 0, h], [w, d, h], [w + 0.36, d - 0.1, h - 0.06], [w + 0.36, 0.1, h - 0.06])) +
    g.textL([0.22, d, 0.24], 'pillar-csi', 'tx tx-carton');
  const lid = g.path('t', g.poly([0, 0, h], [w, 0, h], [w, d, h], [0, d, h])) + g.path('tape', g.poly([0, d / 2 - 0.16, h], [w, d / 2 - 0.16, h], [w, d / 2 + 0.16, h], [0, d / 2 + 0.16, h]));
  return { back, front, lid, base: g.p(w / 2, d / 2, 0.15) };
}

export function scene(layout: Layout, opts: { id: string; pools: ('zfs' | 'lvm')[]; carton?: boolean }) {
  const s = SPECS[layout];
  const g = iso(s.U);
  const { U } = s;
  const wide = layout === 'wide';
  const { slot } = s;
  const y1 = slot.y + slot.w;
  const yc = slot.y + slot.w / 2;
  const FAR = 2000;

  // The connection sits inside the kernel plates: clip away whatever the plate would hide.
  let clips = '';
  let channel = '';
  const lane = (pts: P2[], cls: string) => `<path class="flow ${cls}" d="${g.line(pts, false)}"/>`;
  const keyed = (at: (x: number, w: number) => string, studs: string) =>
    `<g data-key="nvme">${at(0.6, 0.16)}</g><g data-key="iscsi">${at(0.4, 0.16)}${at(0.85, 0.16)}</g><g data-key="nfs">${studs}</g>`;

  if (wide) {
    const [x0, x1] = [slot.s[0], slot.w2[1]];
    const [gs, ge] = [slot.s[1], slot.w2[0]];
    const [a, b] = [g.p(-20, y1), g.p(x1, slot.y)];
    clips += `<clipPath id="${opts.id}-ch"><path d="${g.line([a, g.p(gs, y1), g.p(gs, y1, -slot.dep - 0.04), g.p(ge - slot.dep, y1, -slot.dep - 0.04), g.p(ge, y1), g.p(x1, y1), b, [b[0], -FAR], [a[0], -FAR]])}"/></clipPath>`;
    const bar: Box = [x0, slot.y, -slot.dep, x1 - x0, slot.w, slot.dep];
    const up = `0,${(-2.3 * U).toFixed(1)}`;
    channel =
      `<g clip-path="url(#${opts.id}-ch)">` +
      part('channel', 'path-part', { in: up }, g.box(bar) +
        lane([g.p(x0, yc - 0.1), g.p(x1, yc - 0.1)], 'to-pod') + lane([g.p(x0, yc + 0.12), g.p(x1, yc + 0.12)], 'to-pool') +
        keyed((x, w) => g.box([gs + x, slot.y - 0.04, 0, w, slot.w + 0.08, 0.14]), g.stud(gs + 0.7, yc, 0, 0.17, 0.16))) +
      `</g>`;
  } else {
    // A U-shaped connector that slides into both shelves from the right.
    const [cx, cw] = [5.12, 0.5];
    const off = g.p(2.3, 0);
    const clip = (z: number, k: string) => {
      const [a, c] = [g.p(-20, y1, z), g.p(5, y1, z)];
      clips += `<clipPath id="${opts.id}-${k}"><path d="${g.line([a, c, [c[0], FAR], [FAR, FAR], [FAR, -FAR], [a[0], -FAR]])}"/></clipPath>`;
    };
    clip(0, 'ca');
    clip(-H, 'cb');
    const run = (x0: number, z: number): Box => [x0, slot.y, z - slot.dep, cx + cw - x0, slot.w, slot.dep];
    const col: Box = [cx, slot.y, -H - slot.dep, cw, slot.w, H + slot.dep];
    const mid = cx + cw / 2;
    channel =
      `<g clip-path="url(#${opts.id}-cb)">` +
      part('channel', 'path-part', { in: xy(off) }, g.box(run(slot.w2[0], -H)) +
        lane([g.p(cx, yc - 0.1, -H), g.p(slot.w2[0], yc - 0.1, -H)], 'to-pod') + lane([g.p(cx, yc + 0.12, -H), g.p(slot.w2[0], yc + 0.12, -H)], 'to-pool')) +
      `</g><g clip-path="url(#${opts.id}-ca)">` +
      part('channel', 'path-part', { in: xy(off) }, g.box(run(slot.s[0], 0)) + g.box(col) + g.path('t seam', g.top(run(slot.s[0], 0))) +
        lane([g.p(slot.s[0], yc - 0.1), g.p(mid + 0.1, yc - 0.1), g.p(mid + 0.1, y1), g.p(mid + 0.1, y1, -H - slot.dep)], 'to-pod') +
        lane([g.p(slot.s[0], yc + 0.12), g.p(mid - 0.12, yc + 0.12), g.p(mid - 0.12, y1), g.p(mid - 0.12, y1, -H - slot.dep)], 'to-pool') +
        keyed((x, w) => g.box([cx - 0.05, slot.y - 0.05, -2.6 - x * 1.4, cw + 0.1, slot.w + 0.1, w + 0.04]), g.box([cx - 0.08, slot.y - 0.08, -3.3, cw + 0.16, slot.w + 0.16, 0.5]))) +
      `</g>`;
  }

  // One volume slides out of the pool like a drawer, and stays part of the pool.
  const [dx, dy, dz, dw, dd, dh] = s.drawer;
  clips += `<clipPath id="${opts.id}-dr"><path d="${g.hull([dx, dy, dz, dw + 0.08, dd, dh + 0.04])}"/></clipPath>`;
  const closed = sub(g.p(0, 0), g.p(dw, 0));
  const volume =
    `<g clip-path="url(#${opts.id}-dr)">` +
    part('volume', 'path-part', { in: xy(closed) }, g.box(s.drawer) + g.textR([dx + dw, dy + dd - 0.12, dz + dh * 0.36], opts.pools[0] === 'lvm' ? 'LV' : 'zvol', 'tx tx-vol', 'data-text="volume"')) +
    `</g>`;

  const pools = opts.pools
    .map((k, i) => part(`pool-${k}`, 'pool', { in: `0,${(-1.5 * U).toFixed(1)}` }, k === 'zfs' ? poolZfs(g, s.pool) : poolLvm(g, s.pool), i > 0))
    .join('');

  const [px, py, pz, pw, pd, ph] = s.pod;
  const pod = part('pod', 'path-part pod', { in: `0,${(-(wide ? 2.4 : 1.5) * U).toFixed(1)}` },
    g.box(s.pod) + [[0.27, 0.27], [0.73, 0.27], [0.27, 0.73], [0.73, 0.73]].map(([i, j]) => g.stud(px + pw * i, py + pd * j, pz + ph, 0.27, 0.2)).join('') +
    g.textL([px + 0.22, py + pd, pz + 0.46], 'pod', 'tx tx-pod'));

  // Drivers: out of the carton, along their guide, onto the plate.
  const out: P2 = wide ? [0, -5.4 * U] : sub(g.p(0, 1.75), g.p(0, 0));
  const cg = wide ? iso(U, 8.75 * U, 0.55 * U) : iso(U * 0.76, 4.42 * U, 0.1 * U);
  const c = carton(cg);
  const rail = (wide ? -2.75 : -2.15) * U;
  const drivers: [string, Box, (g: Iso, b: Box) => string][] = [
    ['agent', s.agent, agentPart],
    ['controller', s.controller, controllerPart],
    ['node', s.node, nodePart],
  ];
  let driverSvg = '';
  let g2 = '';
  let g5 = '';
  let prints = '';
  for (const [name, b, draw] of drivers) {
    const seat = base(g, b);
    const upper = wide || name === 'agent';
    const via: P2[] = upper
      ? [c.base, [c.base[0], rail], [seat[0], rail]]
      : [c.base, [c.base[0], 6.3 * U], [seat[0], 6.3 * U]];
    // The part rides with its middle on the guide, not its base.
    const ride = via.map(([x, y], i): P2 => [x, i ? y + (b[5] / 2) * U : y]);
    const lid: P2 = [seat[0], seat[1] - (b[5] + 0.42) * U];
    g2 += g.guide(upper ? [[c.base[0], c.base[1] - 1.3 * U], ...via.slice(1), lid] : [[c.base[0], c.base[1] + 1.2 * U], ...via.slice(1), lid]);
    const dirEnd: P2 = [seat[0] + out[0], seat[1] + out[1]];
    g5 += wide ? g.guide([seat, [dirEnd[0], dirEnd[1] + 0.95 * U]]) : g.guide([seat, [seat[0] + out[0] * 0.42, seat[1] + out[1] * 0.42]]);
    prints += g.path('print', g.poly([b[0], b[1], b[2]], [b[0] + b[3], b[1], b[2]], [b[0] + b[3], b[1] + b[4], b[2]], [b[0], b[1] + b[4], b[2]]));
    driverSvg += part(name, `driver ${name}`, { in: `0,${(-1.6 * U).toFixed(1)}`, out: xy(out), path: ride.map((q) => xy(sub(q, seat))).join(' ') }, draw(g, b));
  }

  const chTop = wide ? g.p(6.1, yc, 0.3) : g.p(5.75, yc, -3.6);
  const g3 = wide ? g.guide([[chTop[0], chTop[1] - 2.1 * U], chTop]) : '';
  const podTop = base(g, [px, py, pz + ph + 0.36, pw, pd, 0]);
  const g4 = g.guide([[podTop[0], podTop[1] - (wide ? 1.7 : 0.8) * U], podTop]);

  // Protocol callout: beside the cable, clear of every plate.
  const at: P2 = wide ? g.p(6.55, 7.9) : [3.86 * U, 4.75 * U];
  const anchor = wide ? 'end' : 'start';
  const [lx, ly] = wide ? [at[0] - 8, at[1] + 14] : at;
  const label =
    `<g class="callout" text-anchor="${anchor}">` +
    (wide ? `<path class="leader" d="${g.line([g.p(6.55, y1 + 0.02, -0.1), g.p(6.55, y1 + 0.02), at], false)}"/>` : '') +
    `<text class="c-name" data-text="proto" x="${lx.toFixed(1)}" y="${ly.toFixed(1)}">NVMe-oF/TCP</text>` +
    `<text class="c-mono" data-text="from" x="${lx.toFixed(1)}" y="${(ly + (wide ? 24 : 20)).toFixed(1)}">nvmet</text>` +
    `<text class="c-mono" data-text="to" x="${lx.toFixed(1)}" y="${(ly + (wide ? 44 : 37)).toFixed(1)}">to nvme_tcp</text>` +
    `<text class="c-mono" data-text="port" x="${lx.toFixed(1)}" y="${(ly + (wide ? 64 : 54)).toFixed(1)}">port 4420</text></g>`;

  const shadow = (b: Box) => g.path('shade', g.poly([b[0], b[1] + b[4], b[2]], [b[0] + 0.45, b[1] + b[4] + 0.55, b[2]], [b[0] + b[3] + 0.45, b[1] + b[4] + 0.55, b[2]], [b[0] + b[3] + 0.45, b[1] + 0.35, b[2]], [b[0] + b[3], b[1], b[2]], [b[0] + b[3], b[1] + b[4], b[2]]));

  const kernelR = (b: Box) => g.textR([b[0] + b[3], b[1] + b[4] - 0.25, b[2] + 0.28], 'Linux kernel', 'tx tx-plate tx-soft');
  const kernelL = (b: Box) => g.textL([b[0] + b[3] - 0.25, b[1] + b[4], b[2] + 0.32], 'Linux kernel', 'tx tx-plate tx-soft', 'text-anchor="end"');
  const kernel = wide ? kernelL : kernelR;

  const body =
    `<defs>${clips}</defs>` +
    shadow(s.S) + shadow(s.W) +
    plate(g, s.S, slot, slot.s, [s.pool, s.drawer, s.agent], 'Storage node', kernel(s.S)) +
    plate(g, s.W, slot, slot.w2, [s.pod, s.controller, s.node], 'Worker', kernel(s.W)) +
    `<g class="prints">${prints}</g>` +
    pools + channel + volume + pod +
    (opts.carton ? `<g class="carton">${c.back}</g>` : '') +
    `<g class="guide" data-guide="5">${g5}</g>` +
    driverSvg +
    (opts.carton ? `<g class="carton">${c.front}<g class="lid">${c.lid}</g></g><g class="guide" data-guide="2">${g2}</g>` : '') +
    `<g class="guide" data-guide="3">${g3}</g><g class="guide" data-guide="4">${g4}</g>` +
    label;
  return { body, view: s.view };
}

/** Small loose parts for the inventory, all built from the same boxes and studs. */
export function loosePart(kind: string) {
  const g = iso(17, 40, 34);
  const b = (...q: Box) => g.box(q);
  const st = g.stud;
  const shapes: Record<string, () => string> = {
    zfs: () => st(1, 1, 0, 0.95, 0.42) + st(1, 1, 0.5, 0.95, 0.42) + st(1, 1, 1, 0.95, 0.42) + st(1, 1, 1.42, 0.25, 0.14),
    lvm: () => b(0, 0, 0, 2.1, 1.7, 0.42) + b(0.15, 0.15, 0.48, 1.95, 1.55, 0.42) + b(0, 0, 0.96, 2.1, 1.7, 0.42),
    target: () => b(0, 0.2, 0, 1.6, 1.5, 0.95) + b(1.6, 0.35, 0.3, 0.8, 0.3, 0.3) + b(1.6, 1.2, 0.3, 0.8, 0.3, 0.3),
    export: () => b(0, 0, 0, 0.5, 1.9, 1.6) + b(0.5, 0, 0, 1.7, 1.9, 0.4) + st(1.4, 0.95, 0.4, 0.32, 0.22),
    mkfs: () => b(0, 0, 0, 2.4, 1.6, 0.4) + [0.4, 1.2, 2].flatMap((x) => [0.4, 1.2].map((y) => st(x, y, 0.4, 0.24, 0.2))).join(''),
    mount: () => b(0, 0, 0, 1.9, 1.9, 0.4) + st(0.95, 0.95, 0.4, 0.6, 0.75) + st(0.95, 0.95, 1.15, 0.3, 0.2),
    connect: () => b(-0.3, 0.6, 0, 3, 0.7, 0.45) + b(0.7, 0.52, 0.45, 0.3, 0.86, 0.22) + b(1.4, 0.52, 0.45, 0.3, 0.86, 0.22),
    host: () => b(-0.6, -0.4, 0, 4.2, 3, 0.7) + b(0, 0, 0.7, 1.7, 1.7, 0.85) + [0.45, 1.25].flatMap((x) => [0.45, 1.25].map((y) => st(x, y, 1.55, 0.27, 0.2))).join(''),
    login: () => b(-0.2, 0.7, 0.2, 1.5, 0.55, 0.45) + b(1.3, 0.1, 0, 1, 1.7, 0.9) + st(1.8, 0.95, 0.9, 0.3, 0.18),
  };
  return shapes[kind]();
}
