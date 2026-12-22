# Design: "Assembly sheet"
The site is the wordless instruction booklet that comes in the box. Its story is zero-install: every
userspace tool ships inside one Helm release, and the host brings only a kernel and a pool.

## World
- Keylined isometric parts: ink silhouette, thin inner edges, three flat enamel tones per part.
- Names are moulded into the faces of the parts. Only the protocol gets a callout with a leader.
- **The newest part is brass.** Older parts settle to green, enamel or steel. In docs, brass marks
  the seated thing: current page, chosen tab, numbered step, reading-position peg.
- The connection lives in a slot inside the kernel plates, never through a driver part.
- Protocol connectors have different ribs. A pair that cannot work hangs above its slot.

## Colour
| Token | Hex | Role |
|---|---|---|
| `--bg` | #D9E4DE | Page ground, a pale tint of brand steel |
| `--surface` | #F7FAF8 | Reading sheet, inventory sheet |
| `--enamel` / `--green` | #15352B / #2D5F4C | Dark band, driver parts, main button; dark-theme ground |
| `--cream` | #F1EAD6 | Pod, carton, text on enamel |
| `--steel` | #AFBAB2 | Family for host plates (#C6D2CB / #A3B4AB / #8B9E94) |
| `--brass` | #D4A849 | Newest part, data path, selected state, star |
| `--ink` | #112A23 | Keylines and text |

Each part adds a lighter top and a darker right face of its own hue. The only added hue is the
danger red #9B3B2A (dark theme #E28A72), used by docs danger notes.

## Type
- Rubik Variable: squared, softly rounded, sturdy. Display 700-750, tracking -0.025 to -0.035em;
  body 17px/1.6, measure under 75ch; labels 550-650. No uppercase labels.
- Red Hat Mono Variable: code, module names, ports.

## Shape
Keyline 2px. Radius 8px controls, 12px code and notes, 16px sheets. No box shadows; depth belongs to
the parts. Controls are at least 44px tall, except the 36px docs copy button.

## Motion
- Focal: the five-step build. Scroll or Previous/Next picks a pose; nothing is scrubbed.
- Supporting: the backend/protocol swap (old part out, new part in), and I/O dashes in the channel.
- Parts move only along their dashed guide and settle with a decelerating curve. No overshoot.
- Drivers leave the carton once, in step 2. In step 5 they lift off while the I/O keeps moving.
- I/O dashes are the only loop. They stop off screen, in hidden tabs, on Pause, and under reduced motion.
- Reduced motion: every pose changes instantly and the hero starts assembled.
- Docs: the active nav item slides to its next seat between pages, the TOC peg follows the heading,
  details open by height. Nothing loops beside prose.

## Composition
- 900px and up: nodes side by side. Below: a rack, storage node over worker, joined by a cable.
- The figure starts from one geometry source, `src/lib/scene.ts`; poses live in `src/scripts/assembly.ts`.
