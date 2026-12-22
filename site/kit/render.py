"""Models and renders the isometric part kit for the landing page.

Site axes: x runs right-down, y runs left-down, z is up. Blender axes are (y, x, z),
which turns the site's projection into a right-handed isometric camera. Translating a
part never changes its image, so the page can move one sprite per part.

  uv venv --python 3.13 && uv pip install bpy pillow
  python render.py OUT_DIR [name ...]   render PNGs (SAMPLES=32 for drafts)
  python render.py OUT_DIR pack         write ../public/kit/*.webp and ../src/lib/kit.json
"""
import json, math, os, pathlib, sys
import bpy
from PIL import Image

C = math.cos(math.pi / 6)
K = math.sqrt(2 / 3)  # isometric foreshortening
PX = 96  # pixels per world unit, about 2x the size on the page
SAMPLES = int(os.environ.get("SAMPLES", 256))
OUT = pathlib.Path(sys.argv[1])
ONLY = sys.argv[2:]
OUT.mkdir(parents=True, exist_ok=True)


def rgb(h):
    v = [int(h[i : i + 2], 16) / 255 for i in (1, 3, 5)]
    return [c / 12.92 if c <= 0.04045 else ((c + 0.055) / 1.055) ** 2.4 for c in v] + [1]


# colour, roughness, metallic, clear coat
MATS = {
    "stone": ("#c0cfc7", 0.6, 0, 0.0),
    "stone-lo": ("#8fa39a", 0.7, 0, 0.0),
    "well": ("#4a6158", 0.8, 0, 0.0),
    "shell": ("#eeeee6", 0.42, 0, 0.25),
    "shell-lo": ("#c9cec4", 0.55, 0, 0.0),
    "green": ("#2f7257", 0.38, 0, 0.35),
    "green-lo": ("#1f4a3a", 0.5, 0, 0.1),
    "enamel": ("#1f4c3d", 0.34, 0, 0.4),
    "enamel-lo": ("#122f26", 0.5, 0, 0.1),
    "cream": ("#f3e8cc", 0.4, 0, 0.3),
    "cream-lo": ("#dccba0", 0.5, 0, 0.0),
    "brass": ("#efb64a", 0.34, 0.38, 0.3),
    "brass-lo": ("#b98326", 0.45, 0.3, 0.0),
    "steel": ("#c9d1cd", 0.24, 0.85, 0.0),
    "steel-lo": ("#7f8d86", 0.4, 0.6, 0.0),
    "glass": ("#0e231c", 0.18, 0, 0.6),
    "card": ("#efdcb4", 0.86, 0, 0.0),
    "card-in": ("#dcc391", 0.9, 0, 0.0),
    "tape": ("#d4a849", 0.45, 0.2, 0.1),
    "ghost": ("#cfd8d3", 0.7, 0, 0.0),
}


def material(name):
    m = bpy.data.materials.get(name)
    if m:
        return m
    col, rough, metal, coat = MATS[name]
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    nt = m.node_tree
    p = next(n for n in nt.nodes if n.type == "BSDF_PRINCIPLED")
    p.inputs["Base Color"].default_value = rgb(col)
    p.inputs["Roughness"].default_value = rough
    p.inputs["Metallic"].default_value = metal
    p.inputs["Coat Weight"].default_value = coat
    p.inputs["Coat Roughness"].default_value = 0.18
    bevel = nt.nodes.new("ShaderNodeBevel")
    bevel.samples = 8
    bevel.inputs["Radius"].default_value = 0.022
    nt.links.new(bevel.outputs["Normal"], p.inputs["Normal"])
    return m


def add(mesh, mat):
    mesh.materials.append(material(mat))
    ob = bpy.data.objects.new(mat, mesh)
    bpy.context.collection.objects.link(ob)
    return ob


def rbox(x, y, z, w, d, h, r=0.16, b=0.05, mat="stone", seg=14):
    """Box with rounded uprights (r) and softened top and bottom edges (b)."""
    r = min(r, w / 2, d / 2)
    b = min(b, r, h / 2) if r else 0
    rings = []
    arc = [i / 6 * math.pi / 2 for i in range(7)]
    prof = [(b * (1 - math.sin(a)), z + b * (1 - math.cos(a))) for a in arc]
    prof += [(b * (1 - math.cos(a)), z + h - b * (1 - math.sin(a))) for a in arc]
    for inset, zz in prof:
        ring = []
        for (cx, cy), a0 in (((x + w - r, y + d - r), 0), ((x + r, y + d - r), 1), ((x + r, y + r), 2), ((x + w - r, y + r), 3)):
            for i in range(seg + 1):
                a = (a0 + i / seg) * math.pi / 2
                rr = r - inset
                ring.append((cy + rr * math.sin(a), cx + rr * math.cos(a), zz))
        rings.append(ring)
    n = len(rings[0])
    verts = [v for ring in rings for v in ring]
    faces = [
        (j * n + i, j * n + (i + 1) % n, (j + 1) * n + (i + 1) % n, (j + 1) * n + i)
        for j in range(len(rings) - 1)
        for i in range(n)
    ]
    faces += [tuple(range(n))[::-1], tuple((len(rings) - 1) * n + i for i in range(n))]
    me = bpy.data.meshes.new("rbox")
    me.from_pydata(verts, [], faces)
    me.validate()
    import bmesh

    bm = bmesh.new()
    bm.from_mesh(me)
    bmesh.ops.remove_doubles(bm, verts=bm.verts, dist=1e-5)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    bm.to_mesh(me)
    bm.free()
    me.shade_smooth()
    me.set_sharp_from_angle(angle=math.radians(35))
    return add(me, mat)


def disc(cx, cy, z, r, h, b=0.04, mat="steel"):
    return rbox(cx - r, cy - r, z, 2 * r, 2 * r, h, r, b, mat, seg=20)


def cut(ob, cutters, inner=None):
    """Mill the cutters out of ob; the milled faces take the `inner` material."""
    if inner:
        ob.data.materials.append(material(inner))
    for c in cutters:
        if inner:
            c.data.materials[0] = material(inner)
        m = ob.modifiers.new("cut", "BOOLEAN")
        m.operation, m.object, m.solver = "DIFFERENCE", c, "EXACT"
        m.material_mode = "TRANSFER"
    dg = bpy.context.evaluated_depsgraph_get()
    me = bpy.data.meshes.new_from_object(ob.evaluated_get(dg))
    ob.modifiers.clear()
    ob.data = me
    for c in cutters:
        bpy.data.objects.remove(c)
    me.shade_smooth()
    me.set_sharp_from_angle(angle=math.radians(35))
    return ob


def plate_flat(pts, z, h, mat, bev=0.035, holes=()):
    """Extruded outline lying on the ground plane, for tools and keys."""
    cu = bpy.data.curves.new("flat", "CURVE")
    cu.dimensions, cu.fill_mode = "2D", "BOTH"
    cu.extrude, cu.bevel_depth, cu.bevel_resolution = h / 2 - bev, bev, 4
    cu.offset = -bev
    for loop in (pts, *holes):
        s = cu.splines.new("POLY")
        s.points.add(len(loop) - 1)
        for p, (x, y) in zip(s.points, loop):
            p.co = (y, x, 0, 1)
        s.use_cyclic_u = True
    cu.materials.append(material(mat))
    ob = bpy.data.objects.new("flat", cu)
    ob.location.z = z + h / 2
    bpy.context.collection.objects.link(ob)
    return ob


def circle(cx, cy, r, n=48, a0=0, a1=2 * math.pi):
    return [(cx + r * math.cos(a0 + (a1 - a0) * i / n), cy + r * math.sin(a0 + (a1 - a0) * i / n)) for i in range(n + (a1 - a0 < 6.28))]


# ---------------------------------------------------------------- parts

SLOT_Y, SLOT_W, SLOT_D = 1.75, 0.5, 0.42


def plate(slot):
    b = rbox(0, 0, -0.9, 5.6, 6, 0.9, 0.42, 0.07, "stone")
    slotcut = [rbox(slot[0], SLOT_Y, -SLOT_D, slot[1] - slot[0], SLOT_W, 1, 0.001, 0, "well")]
    cutters = []
    for i in range(9):
        for j in range(10):
            x, y = 0.4 + i * 0.6, 0.3 + j * 0.6
            if SLOT_Y - 0.2 < y < SLOT_Y + SLOT_W + 0.2 and slot[0] - 0.2 < x < slot[1] + 0.2:
                continue
            cutters.append(disc(x, y, -0.07, 0.07, 0.5, 0, "well"))
    # A shadow gap around the waist: the node sits on its kernel.
    cut(b, slotcut, "well")
    cut(b, cutters, "stone-lo")
    gap = rbox(-1, -1, -0.665, 7.6, 8, 0.035, 0.01, 0, "stone-lo")
    core = rbox(0.045, 0.045, -0.7, 5.51, 5.91, 0.1, 0.4, 0, "stone-lo")
    cut(b, [gap], "stone-lo")
    return [b, core]


def plate_s():
    plate((3.0, 6.2))


def plate_w():
    plate((-0.6, 3.45))


def pool_zfs():
    b = rbox(0, 0, 0, 2.8, 2.8, 1.35, 0.26, 0.07, "shell")
    wells, at = [], [(0.76, 0.76), (2.04, 0.76), (0.76, 2.04), (2.04, 2.04)]
    for cx, cy in at:
        wells.append(disc(cx, cy, 1.13, 0.55, 0.6, 0, "shell-lo"))
    cut(b, wells, "shell-lo")
    for cx, cy in at:
        disc(cx, cy, 1.12, 0.49, 0.14, 0.03, "steel")
        disc(cx, cy, 1.24, 0.19, 0.045, 0.02, "steel-lo")
        disc(cx, cy, 1.27, 0.085, 0.07, 0.02, "brass")


def pool_lvm():
    for i in range(3):
        b = rbox(0, 0, i * 0.47, 2.8, 2.8, 0.41, 0.26, 0.06, "shell")
        if i == 2:
            cut(b, [rbox(0.34, 0.34 + k * 0.76, 1.29, 2.12, 0.6, 0.4, 0.14, 0, "shell-lo") for k in range(3)], "shell-lo")
            for k in range(3):
                disc(0.62, 0.64 + k * 0.76, 1.28, 0.1, 0.06, 0.02, "brass" if k == 1 else "steel")
    rbox(0.12, 0.12, 0.1, 2.56, 2.56, 1.1, 0.2, 0, "stone-lo")


def agent():
    b = rbox(0, 0, 0, 1.9, 1.2, 0.86, 0.2, 0.06, "green")
    cut(b, [rbox(0.2, 0.2, 0.8, 0.86, 0.8, 0.4, 0.14, 0, "green-lo")], "green-lo")
    rbox(0.27, 0.27, 0.74, 0.72, 0.66, 0.24, 0.1, 0.05, "green")
    disc(1.48, 0.6, 0.85, 0.25, 0.05, 0.02, "green-lo")
    disc(1.48, 0.6, 0.88, 0.19, 0.17, 0.04, "green")


def controller():
    b = rbox(0, 0, 0, 2.1, 1.2, 0.8, 0.2, 0.06, "enamel")
    cut(b, [rbox(0.2, 0.28, 0.72, 1.7, 0.64, 0.4, 0.32, 0, "enamel-lo")], "enamel-lo")
    for k in range(3):
        disc(0.52 + k * 0.53, 0.6, 0.7, 0.2, 0.2, 0.05, "enamel")


def node():
    rbox(0, 0, 0, 1.9, 1.2, 0.72, 0.2, 0.06, "green")
    disc(0.95, 0.6, 0.7, 0.45, 0.06, 0.02, "green-lo")
    b = disc(0.95, 0.6, 0.72, 0.39, 0.16, 0.05, "green")
    cut(b, [disc(0.95, 0.6, 0.8, 0.2, 0.4, 0, "green-lo")], "green-lo")


def volume():
    b = rbox(0, 0, 0, 1.1, 1.4, 1.0, 0.12, 0.05, "brass")
    cut(b, [rbox(0.24, 0.24, 0.93, 0.62, 0.92, 0.3, 0.12, 0, "brass-lo")], "brass-lo")


def pod():
    b = rbox(0, 0, 0, 2, 2, 1.1, 0.34, 0.07, "cream")
    cut(b, [rbox(0.24, 0.24, 1.03, 1.52, 1.52, 0.4, 0.26, 0, "cream-lo")], "cream-lo")
    rbox(0.32, 0.32, 0.98, 1.36, 1.36, 0.3, 0.22, 0.07, "cream")


def channel():
    # Lies in both slots and bridges the gap between the nodes; origin at the store end.
    b = rbox(0, 0, -SLOT_D, 7.1, SLOT_W, SLOT_D, 0.05, 0.03, "brass")
    cut(b, [rbox(0.1, 0.1, -0.05, 6.9, 0.3, 0.3, 0.1, 0, "glass")], "glass")


def riser():
    # Same channel for stacked shelves: out of the upper slot, down, into the lower one.
    # One extruded outline, so the elbows are solid.
    h, t, w = TALL, SLOT_D, 3.1
    outline = [(0, 0), (w, 0), (w, -h - t), (0, -h - t), (0, -h), (w - 0.5, -h), (w - 0.5, -t), (0, -t)]
    cu = bpy.data.curves.new("riser", "CURVE")
    cu.dimensions, cu.fill_mode = "2D", "BOTH"
    cu.extrude, cu.bevel_depth, cu.bevel_resolution, cu.offset = SLOT_W / 2 - 0.03, 0.03, 4, -0.03
    sp = cu.splines.new("POLY")
    sp.points.add(len(outline) - 1)
    for q, (x, z) in zip(sp.points, outline):
        q.co = (x, z, 0, 1)
    sp.use_cyclic_u = True
    from mathutils import Matrix

    ob = bpy.data.objects.new("riser", cu)
    bpy.context.collection.objects.link(ob)
    me = bpy.data.meshes.new_from_object(ob.evaluated_get(bpy.context.evaluated_depsgraph_get()))
    bpy.data.objects.remove(ob)
    me.transform(Matrix(((0, 0, 1, SLOT_W / 2), (1, 0, 0, 0), (0, 1, 0, 0), (0, 0, 0, 1))))
    me.materials.clear()
    b = add(me, "brass")
    for c in (
        (0.1, 0.1, -0.05, 2.85, 0.3, 0.3),
        (2.7, 0.1, -0.05, 0.3, 0.6, 0.3),
        (2.7, 0.45, -h - 0.28, 0.3, 0.3, h + 0.5),
        (0.1, 0.1, -h - 0.05, 2.4, 0.3, 0.3),
    ):
        cut(b, [rbox(*c, 0.001, 0, "glass")], "glass")


TALL = 8.2


def ribs(n):
    # Collar around the bridge; the number of ribs tells the protocols apart.
    for k in range(n):
        rbox(0.62 - n * 0.17 + k * 0.34, -0.09, -SLOT_D - 0.06, 0.24, SLOT_W + 0.18, SLOT_D + 0.18, 0.07, 0.04, "brass")


def key_nvme():
    ribs(1)


def key_iscsi():
    ribs(2)


def key_nfs():
    rbox(0.2, -0.09, -SLOT_D - 0.06, 0.84, SLOT_W + 0.18, SLOT_D + 0.18, 0.3, 0.05, "brass")


def vribs(n):
    for k in range(n):
        rbox(-0.09, -0.09, 0.2 + k * 0.34, 0.68, 0.68, 0.24, 0.07, 0.04, "brass")


def vkey_nvme():
    vribs(1)


def vkey_iscsi():
    vribs(2)


def vkey_nfs():
    rbox(-0.09, -0.09, 0.1, 0.68, 0.68, 0.84, 0.3, 0.05, "brass")


# ---------------------------------------------------------------- carton

CW, CD, CH = 2.9, 2.3, 1.5


def wall(pts, mat="card"):
    t = 0.05
    me = bpy.data.meshes.new("wall")
    me.from_pydata([(y, x, z) for x, y, z in pts], [], [(0, 1, 2, 3)])
    ob = add(me, mat)
    m = ob.modifiers.new("s", "SOLIDIFY")
    m.thickness, m.offset = t, 0
    b = ob.modifiers.new("b", "BEVEL")
    b.width, b.segments = 0.018, 3
    return ob


def flap(a, b, up, length, angle):
    """Flap hinged on edge a-b, rotated `angle` degrees from closed (0) outwards."""
    ax, ay, az = a
    bx, by, bz = b
    t = math.radians(angle)
    ix, iy = up  # inward horizontal direction when closed
    dx, dy, dz = ix * math.cos(t) * length, iy * math.cos(t) * length, math.sin(t) * length
    e = 0.05
    tx, ty = (bx - ax), (by - ay)
    n = math.hypot(tx, ty)
    tx, ty = tx / n * e, ty / n * e
    return wall([(ax + tx, ay + ty, az), (bx - tx, by - ty, bz), (bx - 2 * tx + dx, by - 2 * ty + dy, bz + dz), (ax + 2 * tx + dx, ay + 2 * ty + dy, az + dz)])


def carton(side, t):
    """side: 'back' or 'front' half; t: 0 closed .. 1 open."""
    w, d, h = CW, CD, CH
    ease = lambda v: 1 - (1 - v) ** 3
    major = 128 * ease(min(1, t / 0.75))
    minor = 122 * ease(max(0, (t - 0.25) / 0.75))
    halves = {"back": [], "front": []}
    halves["back"] += [
        wall([(0, 0, 0.02), (w, 0, 0.02), (w, d, 0.02), (0, d, 0.02)], "card-in"),
        wall([(0, 0, 0), (w, 0, 0), (w, 0, h), (0, 0, h)]),
        wall([(0, 0, 0), (0, d, 0), (0, d, h), (0, 0, h)]),
        flap((0, 0, h), (w, 0, h), (0, 1), d / 2, major),
        flap((0, 0, h - 0.06), (0, d, h - 0.06), (1, 0), w * 0.36, minor),
    ]
    halves["front"] += [
        wall([(0, d, 0), (w, d, 0), (w, d, h), (0, d, h)]),
        wall([(w, 0, 0), (w, d, 0), (w, d, h), (w, 0, h)]),
        flap((0, d, h), (w, d, h), (0, -1), d / 2, major),
    ]
    # The near end flap starts under the far flap, so it belongs behind until it stands up.
    halves["front" if minor > 90 else "back"].append(flap((w, 0, h - 0.06), (w, d, h - 0.06), (-1, 0), w * 0.36, minor))
    if t == 0:  # sealed
        halves["front"].append(rbox(0.0, d / 2 - 0.16, h + 0.024, w, 0.32, 0.008, 0.01, 0, "tape"))
        halves["front"].append(rbox(w + 0.026, d / 2 - 0.16, h - 0.4, 0.008, 0.32, 0.42, 0.003, 0, "tape"))
    other = "front" if side == "back" else "back"
    for ob in halves[other]:
        ob.visible_camera = False


# ---------------------------------------------------------------- loose parts and tools

def l_zfs():
    for i in range(3):
        disc(1, 1, i * 0.42, 0.98, 0.3, 0.05, "steel")
        disc(1, 1, i * 0.42 + 0.26, 0.42, 0.18, 0.02, "steel-lo")
    disc(1, 1, 1.13, 0.4, 0.06, 0.03, "shell")
    disc(1, 1, 1.17, 0.16, 0.12, 0.04, "brass")


def l_lvm():
    for i in range(3):
        rbox(0, 0, i * 0.42, 2.1, 1.8, 0.34, 0.22, 0.06, "shell")
        rbox(0.1, 0.1, i * 0.42, 1.9, 1.6, 0.42, 0.18, 0, "stone-lo") if i < 2 else None
    disc(0.42, 0.9, 1.17, 0.12, 0.06, 0.02, "brass")


def l_target():
    b = rbox(0, 0, 0, 1.6, 1.7, 1.05, 0.22, 0.06, "green")
    cut(b, [rbox(1.2, 0.3 + k * 0.62, 0.3, 1, 0.48, 0.45, 0.08, 0, "glass") for k in range(2)], "glass")
    for k in range(2):
        rbox(1.3, 0.4 + k * 0.62, 0.42, 0.55, 0.28, 0.2, 0.04, 0.03, "brass")
    disc(0.5, 0.85, 1.03, 0.24, 0.07, 0.03, "green-lo")


def l_export():
    b = rbox(0, 0, 0, 2.1, 1.7, 0.42, 0.24, 0.06, "enamel")
    cut(b, [rbox(0.28 + k * 0.55, 0.2, 0.2, 0.36, 1.3, 0.5, 0.05, 0, "enamel-lo") for k in range(3)], "enamel-lo")
    for k, m in enumerate(("cream", "cream", "brass")):
        rbox(0.37 + k * 0.55, 0.28, 0.18, 0.17, 1.14, 1.12 - 0.14 * k, 0.05, 0.05, m)


def l_mkfs():
    b = rbox(0, 0, 0, 2.3, 1.8, 0.5, 0.24, 0.06, "cream")
    cells = [(i, j) for i in range(4) for j in range(3)]
    cut(b, [rbox(0.24 + i * 0.47, 0.24 + j * 0.47, 0.42, 0.38, 0.38, 0.4, 0.08, 0, "cream-lo") for i, j in cells], "cream-lo")
    for i, j in ((0, 0), (1, 0), (2, 0), (3, 0), (0, 1), (1, 1)):
        rbox(0.27 + i * 0.47, 0.27 + j * 0.47, 0.4, 0.32, 0.32, 0.17, 0.06, 0.04, "brass")


def l_mount():
    b = rbox(0, 0, 0, 1.9, 1.9, 0.4, 0.3, 0.06, "cream")
    cut(b, [disc(0.95, 0.95, 0.32, 0.72, 0.4, 0, "cream-lo")], "cream-lo")
    disc(0.95, 0.95, 0.3, 0.62, 0.22, 0.05, "brass")
    b = disc(0.95, 0.95, 0.5, 0.36, 0.62, 0.06, "brass")
    cut(b, [disc(0.95, 0.95, 0.95, 0.2, 0.6, 0, "brass-lo")], "brass-lo")


def l_connect():
    rbox(0, 0.1, 0.05, 0.9, 1.0, 0.8, 0.18, 0.06, "enamel")
    for k in range(3):
        rbox(0.98 + k * 0.2, 0.2, 0.14, 0.13, 0.8, 0.62, 0.12, 0.04, "enamel-lo")
    rbox(0.85, 0.32, 0.24, 0.95, 0.56, 0.42, 0.1, 0.02, "enamel")
    rbox(1.6, 0.14, 0.05, 0.75, 0.92, 0.8, 0.16, 0.06, "enamel")
    rbox(2.3, 0.3, 0.24, 0.5, 0.6, 0.42, 0.06, 0.03, "brass")


def l_login():
    ring = circle(0.75, 0.75, 0.75)
    plate_flat(ring, 0, 0.42, "green", 0.07, [circle(0.75, 0.75, 0.33)])
    shaft = [(1.35, 0.52), (3.0, 0.52), (3.0, 1.45), (2.72, 1.45), (2.72, 1.12), (2.5, 1.12), (2.5, 1.36), (2.2, 1.36), (2.2, 0.98), (1.35, 0.98)]
    plate_flat(shaft, 0.07, 0.28, "brass", 0.05)


def l_host():
    rbox(0, 0, 0, 4.0, 3.2, 0.62, 0.36, 0.07, "stone")
    b = rbox(0.5, 0.5, 0.6, 1.9, 1.9, 0.86, 0.22, 0.06, "shell")
    at = [(1.03, 1.03), (1.87, 1.03), (1.03, 1.87), (1.87, 1.87)]
    cut(b, [disc(x, y, 1.34, 0.36, 0.4, 0, "shell-lo") for x, y in at], "shell-lo")
    for x, y in at:
        disc(x, y, 1.32, 0.31, 0.1, 0.02, "steel")
        disc(x, y, 1.41, 0.07, 0.05, 0.02, "brass")


def t_wrench():
    head = circle(0, 0, 0.5, 40, math.radians(40), math.radians(320))
    jaw = [(0.02, -0.2), (-0.12, 0), (0.02, 0.2)]
    plate_flat([(-x, y) for x, y in head + jaw], 0, 0.24, "ghost")
    plate_flat([(0.35, -0.2), (2.4, -0.17), (2.4, 0.17), (0.35, 0.2)], 0.03, 0.18, "ghost")
    plate_flat(circle(2.65, 0, 0.4), 0, 0.24, "ghost", 0.035, [circle(2.65, 0, 0.2, 6)])


def t_hexkey():
    r, w = 0.55, 0.13
    outer = [(0, w), (2.4 - r, w)] + [(2.4 - r + (r) * math.sin(a), -(r - w) + (r) * math.cos(a)) for a in [i / 12 * math.pi / 2 for i in range(1, 13)]] + [(2.4, -1.3)]
    inner = [(2.4 - 2 * w, -1.3)] + [(2.4 - r + (r - 2 * w) * math.sin(a), -(r - w) + (r - 2 * w) * math.cos(a)) for a in [i / 12 * math.pi / 2 for i in range(12, -1, -1)]] + [(0, -w)]
    plate_flat(outer + inner, 0, 0.26, "ghost", 0.06)


def t_driver():
    rbox(0, -0.27, 0, 1.25, 0.54, 0.5, 0.25, 0.12, "ghost")
    for k in range(2):
        rbox(0.25, -0.17 + k * 0.22, 0.47, 0.8, 0.1, 0.05, 0.05, 0.02, "stone-lo")
    rbox(1.2, -0.1, 0.13, 1.4, 0.2, 0.2, 0.09, 0.06, "ghost")
    plate_flat([(2.5, -0.1), (2.75, -0.18), (3.0, -0.18), (3.0, 0.18), (2.75, 0.18), (2.5, 0.1)], 0.16, 0.12, "ghost", 0.02)


def t_pliers():
    for s in (1, -1):
        jaw = [(-0.05, 0.02), (-0.9, 0.05), (-1.0, 0.2), (-0.5, 0.42), (0.1, 0.36), (0.3, 0.0)]
        plate_flat([(x, s * y) for x, y in jaw], 0.04 if s > 0 else 0.06, 0.24, "ghost")
        n = 14
        top = [(0.1 + 2.0 * i / n, s * -(0.02 + 0.62 * math.sin(i / n * math.pi * 0.62))) for i in range(n + 1)]
        bot = [(x + 0.04, y - s * 0.26) for x, y in reversed(top)]
        plate_flat(top + bot, 0.04 if s > 0 else 0.06, 0.24, "ghost", 0.05)
    disc(0.06, 0, 0.05, 0.2, 0.32, 0.03, "stone-lo")


def t_hammer():
    rbox(0.3, -0.15, 0.08, 2.6, 0.3, 0.26, 0.12, 0.08, "ghost")
    rbox(-0.2, -0.95, 0, 0.55, 1.25, 0.46, 0.1, 0.06, "ghost")
    plate_flat([(-0.2, 0.25), (0.35, 0.25), (0.22, 0.95), (0.08, 0.95)], 0.05, 0.34, "ghost")


# name: (builder, bounding box, shadow plane or None)
FRAMES = 9
PARTS = {
    "plate-s": (plate_s, (0, 0, -0.9, 5.6, 6, 0.9), -1.15),
    "plate-w": (plate_w, (0, 0, -0.9, 5.6, 6, 0.9), None),
    "pool-zfs": (pool_zfs, (0, 0, 0, 2.8, 2.8, 1.35), 0),
    "pool-lvm": (pool_lvm, (0, 0, 0, 2.8, 2.8, 1.35), 0),
    "agent": (agent, (0, 0, 0, 1.9, 1.2, 1.06), 0),
    "controller": (controller, (0, 0, 0, 2.1, 1.2, 0.92), 0),
    "node": (node, (0, 0, 0, 1.9, 1.2, 0.9), 0),
    "volume": (volume, (0, 0, 0, 1.1, 1.4, 1.0), 0),
    "pod": (pod, (0, 0, 0, 2, 2, 1.3), 0),
    "channel": (channel, (0, 0, -0.42, 7.1, 0.5, 0.42), None),
    "riser": (riser, (0, 0, -TALL - 0.42, 3.1, 0.5, TALL + 0.42), None),
    "key-nvme": (key_nvme, (0, -0.1, -0.48, 1.24, 0.7, 0.6), None),
    "key-iscsi": (key_iscsi, (0, -0.1, -0.48, 1.24, 0.7, 0.6), None),
    "key-nfs": (key_nfs, (0, -0.1, -0.48, 1.24, 0.7, 0.6), None),
    "vkey-nvme": (vkey_nvme, (-0.1, -0.1, 0.1, 0.7, 0.7, 0.9), None),
    "vkey-iscsi": (vkey_iscsi, (-0.1, -0.1, 0.1, 0.7, 0.7, 0.9), None),
    "vkey-nfs": (vkey_nfs, (-0.1, -0.1, 0.1, 0.7, 0.7, 0.9), None),
    "l-zfs": (l_zfs, (0, 0, 0, 2, 2, 1.3), 0),
    "l-lvm": (l_lvm, (0, 0, 0, 2.1, 1.8, 1.25), 0),
    "l-target": (l_target, (0, 0, 0, 1.9, 1.7, 1.1), 0),
    "l-export": (l_export, (0, 0, 0, 2.1, 1.7, 1.3), 0),
    "l-mkfs": (l_mkfs, (0, 0, 0, 2.3, 1.8, 0.6), 0),
    "l-mount": (l_mount, (0, 0, 0, 1.9, 1.9, 1.12), 0),
    "l-connect": (l_connect, (0, 0.1, 0, 2.8, 1.0, 0.85), 0),
    "l-login": (l_login, (0, 0, 0, 3.0, 1.5, 0.42), 0),
    "l-host": (l_host, (0, 0, 0, 4.0, 3.2, 1.5), 0),
    "t-wrench": (t_wrench, (-0.5, -0.5, 0, 3.55, 1, 0.25), 0),
    "t-hexkey": (t_hexkey, (0, -1.3, 0, 2.4, 1.45, 0.26), 0),
    "t-driver": (t_driver, (0, -0.3, 0, 3.0, 0.6, 0.5), 0),
    "t-pliers": (t_pliers, (-1, -0.9, 0, 3.15, 1.8, 0.36), 0),
    "t-hammer": (t_hammer, (-0.2, -0.95, 0, 3.1, 1.9, 0.46), 0),
}
for f in range(FRAMES):
    for s in ("back", "front"):
        PARTS[f"carton-{s}-{f}"] = ((lambda s=s, f=f: carton(s, f / (FRAMES - 1))), (-1.0, -1.0, 0, CW + 2.0, CD + 2.0, CH + 1.0), 0 if (s, f) == ("back", 0) else None)


# ---------------------------------------------------------------- stage

def setup():
    sc = bpy.context.scene
    sc.render.engine = "CYCLES"
    prefs = bpy.context.preferences.addons["cycles"].preferences
    try:
        prefs.compute_device_type = "METAL"
        prefs.refresh_devices()
        for d in prefs.devices:
            d.use = True
        sc.cycles.device = "GPU"
    except Exception as e:
        print("CPU:", e)
    sc.cycles.samples = SAMPLES
    sc.cycles.use_denoising = True
    sc.cycles.max_bounces = 8
    sc.render.film_transparent = True
    sc.view_settings.view_transform = "Standard"
    sc.view_settings.look = "None"
    sc.render.image_settings.file_format = "PNG"
    sc.render.image_settings.color_mode = "RGBA"
    cam = bpy.data.objects.new("cam", bpy.data.cameras.new("cam"))
    cam.data.type = "ORTHO"
    cam.data.clip_end = 200
    sc.camera = cam
    w = bpy.data.worlds.new("w")
    sc.world = w
    w.use_nodes = True
    nt = w.node_tree
    # Sky dome, bright overhead and dim at the horizon, so faces separate by angle.
    tc = nt.nodes.new("ShaderNodeTexCoord")
    sep = nt.nodes.new("ShaderNodeSeparateXYZ")
    ramp = nt.nodes.new("ShaderNodeValToRGB")
    ramp.color_ramp.elements[0].color = (0.52, 0.5, 0.46, 1)
    ramp.color_ramp.elements[0].position = 0.0
    ramp.color_ramp.elements[1].color = (1, 0.99, 0.96, 1)
    ramp.color_ramp.elements[1].position = 0.75
    nt.links.new(tc.outputs["Generated"], sep.inputs[0])
    nt.links.new(sep.outputs["Z"], ramp.inputs[0])
    bg = next(n for n in nt.nodes if n.type == "BACKGROUND")
    nt.links.new(ramp.outputs[0], bg.inputs[0])
    bg.inputs[1].default_value = 0.62


def light(name, frm, size, energy, col=(1, 1, 1)):
    from mathutils import Vector

    l = bpy.data.lights.new(name, "SUN")
    l.energy, l.angle, l.color = energy, math.radians(size), col
    ob = bpy.data.objects.new(name, l)
    v = Vector((frm[1], frm[0], frm[2]))
    ob.rotation_euler = v.to_track_quat("Z", "Y").to_euler()
    bpy.context.collection.objects.link(ob)


def clear():
    for ob in list(bpy.data.objects):
        if ob.type != "CAMERA":
            bpy.data.objects.remove(ob)
    for coll in (bpy.data.meshes, bpy.data.curves, bpy.data.lights):
        for d in list(coll):
            coll.remove(d)


def aim(x0, y0, w, h):
    """Frame the site-space rectangle (in units of U) exactly."""
    from mathutils import Matrix, Vector

    sc = bpy.context.scene
    sc.render.resolution_x, sc.render.resolution_y = round(w * PX), round(h * PX)
    sc.render.resolution_percentage = 100
    cam = sc.camera
    cam.data.ortho_scale = max(w, h) * K
    right = Vector((-1, 1, 0)) / math.sqrt(2)
    up = Vector((-1, -1, 2)) / math.sqrt(6)
    back = Vector((1, 1, 1)) / math.sqrt(3)
    at = right * (x0 + w / 2) * K - up * (y0 + h / 2) * K + back * 60
    cam.matrix_world = Matrix(((right.x, up.x, back.x, at.x), (right.y, up.y, back.y, at.y), (right.z, up.z, back.z, at.z), (0, 0, 0, 1)))


def bounds(box, m):
    x, y, z, w, d, h = box
    snap = lambda v, f: f(v * 24) / 24  # whole pixels
    x0, x1 = snap((x - y - d) * C - m, math.floor), snap((x + w - y) * C + m, math.ceil)
    y0, y1 = snap((x + y) / 2 - z - h - m, math.floor), snap((x + w + y + d) / 2 - z + m, math.ceil)
    return x0, y0, x1 - x0, y1 - y0


def render(path):
    bpy.context.scene.render.filepath = str(path)
    bpy.ops.render.render(write_still=True)


def pack():
    """Tint shadows with the page ink, trim, join the carton frames and write the web assets."""
    here = pathlib.Path(__file__).resolve().parent
    web = here.parent / "public" / "kit"
    web.mkdir(parents=True, exist_ok=True)
    meta = json.loads((OUT / "sprites.json").read_text())
    out = {}

    def save(name, im, rect, quality=88):
        im.save(web / f"{name}.webp", quality=quality, alpha_quality=92, method=6)
        out[name] = [round(v, 4) for v in rect]

    strips = {}
    for name, (x, y, w, h) in meta.items():
        im = Image.open(OUT / f"{name}.png").convert("RGBA")
        if name.endswith("-shadow"):
            # The sky's own shadow never ends, so drop the faint tail before the frame edge.
            a = im.getchannel("A").point(lambda v: max(0, round((v - 14) * 0.86)))
            im = Image.merge("RGBA", (*Image.new("RGB", im.size, "#0c2a20").split(), a))
        if name.startswith("carton-") and not name.endswith("-shadow"):
            _, side, f = name.split("-")
            strips.setdefault(side, {})[int(f)] = (im, (x, y, w, h))
            continue
        l, t, r, b = im.getchannel("A").getbbox()
        save(name, im.crop((l, t, r, b)), (x + l / PX, y + t / PX, (r - l) / PX, (b - t) / PX), 60 if "shadow" in name else 88)
    for side, frames in strips.items():
        boxes = [im.getchannel("A").getbbox() for im, _ in frames.values()]
        l, t, r, b = min(q[0] for q in boxes), min(q[1] for q in boxes), max(q[2] for q in boxes), max(q[3] for q in boxes)
        strip = Image.new("RGBA", (r - l, (b - t) * len(frames)))
        for f, (im, _) in frames.items():
            strip.paste(im.crop((l, t, r, b)), (0, (b - t) * f))
        x, y = frames[0][1][:2]
        save(f"carton-{side}", strip, (x + l / PX, y + t / PX, (r - l) / PX, (b - t) / PX), 82)
    out["frames"] = FRAMES
    (here.parent / "src" / "lib" / "kit.json").write_text(json.dumps(out, indent=1) + "\n")


if ONLY == ["pack"]:
    pack()
    sys.exit()

setup()
meta_file = OUT / "sprites.json"
meta = json.loads(meta_file.read_text()) if meta_file.exists() else {}
for name, (build, box, ground) in PARTS.items():
    if ONLY and not any(name.startswith(o) for o in ONLY):
        continue
    clear()
    light("key", (-0.45, 0.62, 1.15), 14, 2.1, (1, 0.97, 0.92))
    light("fill", (1, -0.1, 0.5), 40, 0.35, (0.86, 0.95, 1))
    build()
    r = bounds(box, 0.1)
    aim(*r)
    render(OUT / f"{name}.png")
    meta[name] = [round(v, 4) for v in r]
    if ground is not None:
        solids = [o for o in bpy.data.objects if o.type in ("MESH", "CURVE")]
        for o in solids:
            o.visible_camera = False
        bpy.ops.mesh.primitive_plane_add(size=80, location=(0, 0, ground - 0.002))
        bpy.context.object.is_shadow_catcher = True
        r = bounds((box[0], box[1], ground, box[3], box[4], 0.1), 1.3)
        aim(*r)
        render(OUT / f"{name}-shadow.png")
        meta[f"{name}-shadow"] = [round(v, 4) for v in r]
    meta_file.write_text(json.dumps(meta, indent=1))
    print("done", name, flush=True)
meta_file.write_text(json.dumps(meta, indent=1))
