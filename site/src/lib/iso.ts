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

  /** Outline of a box as seen by the camera. */
  const hull = ([x, y, z, w, d, h]: Box) =>
    poly([x, y + d, z], [x, y + d, z + h], [x, y, z + h], [x + w, y, z + h], [x + w, y, z], [x + w, y + d, z]);

  /** Rounded rectangle lying on a plane. */
  const pad = (x: number, y: number, z: number, w: number, d: number, r: number) => {
    const corners: [number, number, number][] = [[x + w - r, y + d - r, 0], [x + r, y + d - r, 1], [x + r, y + r, 2], [x + w - r, y + r, 3]];
    return poly(
      ...corners.flatMap(([cx, cy, q]) =>
        [0, 1, 2, 3, 4].map((i): P3 => {
          const a = ((q + i / 4) * Math.PI) / 2;
          return [cx + r * Math.cos(a), cy + r * Math.sin(a), z];
        }),
      ),
    );
  };

  const text = (m: string, at: P2, s: string, cls: string, attr = '') =>
    `<text class="${cls}" ${attr} transform="matrix(${m} ${n(at[0])} ${n(at[1])})">${s}</text>`;
  /** Lettering printed on the front-left face. */
  const textL = (at: P3, s: string, cls: string, attr = '') => text('0.866 0.5 0 1', p(...at), s, cls, attr);
  /** Lettering printed on the front-right face. */
  const textR = (at: P3, s: string, cls: string, attr = '') => text('0.866 -0.5 0 1', p(...at), s, cls, attr);
  /** Status lamp set into the front-left face. */
  const lamp = (at: P3, r = 0.042) => {
    const [x, y] = p(...at);
    return `<g class="lamp" transform="matrix(0.866 0.5 0 1 ${n(x)} ${n(y)})"><circle class="lamp-halo" r="${n(r * 3 * U)}"/><circle class="lamp-seat" r="${n(r * U + 0.9)}"/><circle class="lamp-core" r="${n(r * U)}"/></g>`;
  };

  return { U, p, line, hull, pad, textL, textR, lamp };
}
export type Iso = ReturnType<typeof iso>;
