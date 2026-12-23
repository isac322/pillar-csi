# Design: "Assembly sheet"
The site is the instruction booklet that comes in the box. Its story is zero-install: every userspace
tool ships inside one Helm release, and the host brings only a kernel and a pool.

## World
- Parts are small enamelled hardware, modelled and rendered in 3D: rounded uprights, softened edges, real
  contact shadows. No outlines. Each form says what the part does (platters in the ZFS pool, stacked slabs in
  the LVM group, a brass channel for the data path).
- One light, high on the left. Rendered parts, buttons and sheets all follow it: lit top edge, shadow falling right.
- **Brass is the data path and the current choice.** Volume, channel and collar are brass; so are the current step,
  the chosen option and the star. Driver parts are green and never brass.
- The connection lives in a slot inside the kernel plates, never through a driver part. Each protocol has its own collar.
- A lamp on a part means seated and running. It goes out when the part lifts off.
- Names are printed on the faces as live text. Only the protocol gets a callout.

## Colour
| Token | Hex | Role |
|---|---|---|
| `--bg` | #DBE5E0 | Page ground, a pale tint of brand steel |
| `--surface` | #F7FAF8 | Reading sheet, inventory sheet, plain buttons |
| `--enamel` / `--green` | #15352B / #2D5F4C | Dark band, main button; dark-theme ground |
| `--cream` | #F1EAD6 | Text on enamel |
| `--brass`, `--brass-face` | #D4A849 | Current choice, star |
| `--ink` | #112A23 | Text; hairlines at 14 to 16% |

The only added hue is the danger red #B4452F (dark theme #E28A72), used by docs danger notes and a pair that does not fit.

Every page follows the system theme and switches live. The docs toggle overrides it; toggling back to the system's theme
clears the override. The landing's dark ground is #152B24, a little lighter than the rendered shadows, so parts still sit on it.
The parts themselves are the same images in both themes.

## Type
- Red Hat Display: headings 700 to 760, tracking -0.015 to -0.03em with 0.05em word spacing.
- Red Hat Text: body 430 at 17px/1.6, measure under 75ch; labels 560 to 640. No uppercase labels.
- Red Hat Mono: code, module names, ports.

## Shape and depth
Hairlines are 1px box shadows, never a dark keyline. Radius 10px controls, 12px code and notes, 20px sheets, circles for
steps and markers. Recessed tracks hold one sliding brass marker (backend, protocol). Controls are at least
44px tall, except the 36px docs copy button.

## Motion
- Focal: the five-step build. Scroll or the arrow buttons pick a pose; nothing is scrubbed.
- Supporting: the backend/protocol swap (old part out, new part in; a pair that does not fit touches its slot and backs
  off) and I/O pulses in the channel.
- Parts move only along their dotted guide, start softly, land without overshoot, and gather their shadow as they come down.
- I/O pulses are the only loop. They start once the pod is seated and stop off screen, in hidden tabs, on Pause, and under
  reduced motion.
- Reduced motion: every pose changes instantly and the hero starts assembled.
- Docs: nothing moves beside prose except opening a navigation group.

## Assets
- `kit/render.py` models and renders every part with Blender's Cycles, then packs `public/kit/*.webp` and
  `src/lib/kit.json`. Edit the script, never the images.
- `src/lib/scene.ts` places the parts; `src/scripts/assembly.ts` holds the poses.
- 900px and up: nodes side by side. Below: a rack, storage node over worker, joined by a riser.

## Docs

Reading comfort comes first; the docs borrow the landing's palette and type, not its hardware look.

- One flat paper ground for sidebar, prose and contents list. No page card, no filled bars, no brass outside the star.
- The sidebar shows seven task groups and opens only the current one. Labels are short nouns; the page title stays full.
- Prose sits at a readable measure; tables may run wider. Code is a pale panel in light theme, a darker one in dark theme.
- The docs home sells the install first (name a pool, install one chart, claim a volume), then lists every page.
- `public/og.png` comes from the landing scene: run `kit/og.py` after changing the scene, palette or headline.
