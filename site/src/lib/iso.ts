// Isometric drawing helpers. World axes: x runs right-down, y runs left-down, z is up.
const C = Math.cos(Math.PI / 6);
const n = (v: number) => Math.round(v * 10) / 10;

export type P2 = [number, number];
type P3 = [number, number, number];
/** x, y, z of the back-bottom corner, then width (x), depth (y), height (z). */
export type Box = [number, number, number, number, number, number];

export function iso(U: number, ox = 0, oy = 0) {
  const p = (x: number, y: number, z = 0): P2 => [ox + (x - y) * C * U, oy + ((x + y) / 2 - z) * U];
  const line = (pts: P2[], close = true) =>
    pts.map(([x, y], i) => `${i ? 'L' : 'M'}${n(x)} ${n(y)}`).join('') + (close ? 'Z' : '');
  const poly = (...pts: P3[]) => line(pts.map((q) => p(...q)));
  const path = (cls: string, d: string) => `<path class="${cls}" d="${d}"/>`;

  const hull = ([x, y, z, w, d, h]: Box) =>
    poly([x, y + d, z], [x, y + d, z + h], [x, y, z + h], [x + w, y, z + h], [x + w, y, z], [x + w, y + d, z]);
  const top = ([x, y, z, w, d, h]: Box) =>
    poly([x, y, z + h], [x + w, y, z + h], [x + w, y + d, z + h], [x, y + d, z + h]);
  const left = ([x, y, z, w, d, h]: Box) =>
    poly([x, y + d, z], [x, y + d, z + h], [x + w, y + d, z + h], [x + w, y + d, z]);
  const right = ([x, y, z, w, d, h]: Box) =>
    poly([x + w, y, z], [x + w, y, z + h], [x + w, y + d, z + h], [x + w, y + d, z]);

  const box = (b: Box) =>
    path('sil', hull(b)) + path('l', left(b)) + path('r', right(b)) + path('t', top(b));

  /** Upright cylinder; a circle on the ground plane projects to a 1.2247 : 0.7071 ellipse. */
  const stud = (cx: number, cy: number, z: number, r: number, h: number) => {
    const [bx, by] = p(cx, cy, z);
    const rx = r * 1.2247 * U;
    const ry = r * 0.7071 * U;
    const H = h * U;
    const side = `M${n(bx - rx)} ${n(by - H)}V${n(by)}A${n(rx)} ${n(ry)} 0 0 0 ${n(bx + rx)} ${n(by)}V${n(by - H)}Z`;
    const cap = `<ellipse class="t" cx="${n(bx)}" cy="${n(by - H)}" rx="${n(rx)}" ry="${n(ry)}"/>`;
    return path('l', side) + cap;
  };

  const text = (m: string, at: P2, s: string, cls: string, attr = '') =>
    `<text class="${cls}" ${attr} transform="matrix(${m} ${n(at[0])} ${n(at[1])})">${s}</text>`;
  /** Lettering moulded into the front-left face. */
  const textL = (at: P3, s: string, cls: string, attr = '') => text('0.866 0.5 0 1', p(...at), s, cls, attr);
  /** Lettering moulded into the front-right face. */
  const textR = (at: P3, s: string, cls: string, attr = '') => text('0.866 -0.5 0 1', p(...at), s, cls, attr);

  /** Dashed travel guide with rounded elbows and an arrowhead at the end. */
  const guide = (pts: P2[]) => {
    let d = `M${n(pts[0][0])} ${n(pts[0][1])}`;
    for (let i = 1; i < pts.length - 1; i++) {
      const [a, b, c] = [pts[i - 1], pts[i], pts[i + 1]];
      const toward = (q: P2): P2 => {
        const len = Math.hypot(q[0] - b[0], q[1] - b[1]);
        const r = Math.min(12, len / 2) / len;
        return [b[0] + (q[0] - b[0]) * r, b[1] + (q[1] - b[1]) * r];
      };
      const [s, e] = [toward(a), toward(c)];
      d += `L${n(s[0])} ${n(s[1])}Q${n(b[0])} ${n(b[1])} ${n(e[0])} ${n(e[1])}`;
    }
    const [end, prev] = [pts[pts.length - 1], pts[pts.length - 2]];
    d += `L${n(end[0])} ${n(end[1])}`;
    const deg = (Math.atan2(end[1] - prev[1], end[0] - prev[0]) * 180) / Math.PI;
    return (
      path('gl', d) +
      `<path class="gh" d="M3 0L-9 -6.5V6.5Z" transform="translate(${n(end[0])} ${n(end[1])}) rotate(${n(deg)})"/>`
    );
  };

  return { U, p, line, poly, path, hull, top, left, right, box, stud, textL, textR, guide };
}
export type Iso = ReturnType<typeof iso>;
