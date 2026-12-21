#!/usr/bin/env python3
"""Build the mascot's single sprite atlas & vector eye clipPaths from art/mascot.

Writes static/mascot/atlas.webp and static/mascot/rig.css. Run it again after changing art or numbers:
  python3 tools/mascot.py
(needs ImageMagick 7, Pillow, NumPy).

Every position below is in "rig units": 1 unit = 1 px of art/mascot/reference.png, the finished character
the parts must add up to. body-stand.png and body-crouch.png match it at scale 1. Change coordinates here
and sync the printed SVG viewBox boxes and clipPaths to templates/mascot.html.
"""
import os
import subprocess
import tempfile

import numpy as np
from PIL import Image, ImageDraw

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ART = os.path.join(ROOT, "art", "mascot")
OUT = os.path.join(ROOT, "static", "mascot")

K = 0.72  # output px per rig unit: HD 2048px-wide atlas for normal/fast networks
STAGE = (140, 120, 1400, 2120)  # x, y, w, h of the stage in rig units
ATLAS_PAD = 4  # transparent gutter around sprites (even, keeps 50% low-net atlas pixel-aligned)


def even(v):
    return max(2, int(round(v / 2.0)) * 2)

# Head: head.png at 0.83, placed at (172,152); its nose (937,1135) and mouth (877,1229) then land on the
# reference's (950,1094) and (900,1172).
HEAD_CROP = (189, 163, 1607, 1382)
HEAD_S, HEAD_AT = 0.83, (172, 152)
EYE_S = 1.05  # eye-frames.png px -> rig units
SOCK_S = 0.352 * EYE_S  # eye-parts.png px -> rig units (matched eye-white widths: 213/605)
GLASS_S = 0.49  # reference glasses are 834 px wide

# Eye-white centres in the reference: (700,994) and (1137,1006); used symmetric about the face.
FACE_CX = 918
EYE_DX = 218
EYE_Y = 1000
GLASS_Y = 987  # lens centre height

# Eye frame windows (330x410 px) are cut from the 448x756 cells of eye-frames.png; left eyes sit in the even
# columns, right eyes in the odd ones. WHITE is the eye-white centre inside a window.
WIN = (330, 410)
WIN_OX = {"l": 45, "r": 80}
WHITE = {"l": (183.5, 317.5), "r": (140, 318)}
SOCK_CROP = {"l": "797x558+285+124", "r": "798x558+1605+124"}
SOCK_WHITE = {"l": (454.5, 356), "r": (342.5, 356)}  # eye-white centre inside the socket crop
IRIS_CROP = {"l": "442x506+551+882", "r": "442x506+1694+882"}
LIDS = {"half": (0, 2), "closed": (0, 4), "wide": (1, 2), "happy": (1, 4)}  # left column; right is col + 1
BROW = {"l": (0, 0), "r": (0, 1)}  # open frame; its brow ends at window row 142, lashes start below 160
BROW_H = 160

# Body: stand + crouch (both hands in pockets, full tall neck up to y=1221, feet planted at y=2228).
BODY_BOX = (570, 1220, 550, 1008)
NECK = (578 + 270, 1300)  # head turns around this point
CROUCH = 46  # how far the upper body/neck drops in the knee-bend frame

# For mascot.js, in stage fractions: hitbox rectangles (head, body) as x0 y0 x1 y1, and the point between the eyes.
HIT = [(230, 160, 1460, 1290), (570, 1240, 1120, 2228)]

LEGACY_FILES = (
    "arm.webp", "body.webp", "lids-l.webp", "lids-r.webp",
    "body-stand.webp", "body-crouch.webp", "head.webp", "glasses.webp",
    "white-l.webp", "white-r.webp", "iris-l.webp", "iris-r.webp",
    "lash-l.webp", "lash-r.webp", "mask-l.webp", "mask-r.webp",
    "brow-l.webp", "brow-r.webp",
    "lids-l-half.webp", "lids-r-half.webp", "lids-l-closed.webp", "lids-r-closed.webp",
)


def magick(*args):
    subprocess.run(["magick", *map(str, args)], check=True)


def render_png(src_args, tmp, name):
    out = os.path.join(tmp, f"{name}.png")
    magick(*src_args, out)
    return out


def single(src, crop, scale, tmp, name, extra=()):
    w, h = map(int, crop.split("+")[0].split("x"))
    tw, th = even(w * scale * K), even(h * scale * K)
    return render_png([
        os.path.join(ART, src), "-crop", crop, "+repage", *extra,
        "-filter", "Lanczos", "-resize", f"{tw}x{th}!",
    ], tmp, name)


def body_pose(src, tmp, name):
    """Tight-crop a wider body pose sprite within stage bounds so outstretched arms aren't clipped."""
    arr = np.array(Image.open(os.path.join(ART, src)).convert("RGBA"))
    ys, xs = np.where(arr[:, :, 3] > 10)
    pad = 8
    sx0, sy0, sw, sh = STAGE
    x0 = max(sx0, int(xs.min()) - pad)
    y0 = max(sy0, int(ys.min()) - pad)
    x1 = min(sx0 + sw, int(xs.max()) + 1 + pad)
    y1 = min(sy0 + sh, int(ys.max()) + 1 + pad)
    box = (x0, y0, x1 - x0, y1 - y0)
    crop = f"{box[2]}x{box[3]}+{box[0]}+{box[1]}"
    return single(src, crop, 1, tmp, name), box


def inpaint_head(tmp):
    """Remove the statically painted mouth from head.png so SVG mouth expressions take over cleanly."""
    cx, cy, cw, ch = HEAD_CROP
    im = Image.open(os.path.join(ART, "head.png")).convert("RGBA").crop((cx, cy, cx + cw, cy + ch))
    arr = np.array(im).astype(float)
    x0, x1 = 772, 982
    y0, y1 = 1206, 1248
    top_row = arr[y0 - 1, x0:x1]
    bot_row = arr[y1 + 1, x0:x1]
    t_y = np.linspace(0.0, 1.0, y1 - y0 + 1)[:, None, None]
    fill = top_row[None, :, :] * (1.0 - t_y) + bot_row[None, :, :] * t_y

    # 6px horizontal feather on left and right edges
    mx = np.ones(x1 - x0, dtype=float)
    mx[:6] = np.linspace(0.0, 1.0, 6)
    mx[-6:] = np.linspace(1.0, 0.0, 6)
    my = np.ones(y1 - y0 + 1, dtype=float)
    my[:4] = np.linspace(0.0, 1.0, 4)
    my[-4:] = np.linspace(1.0, 0.0, 4)
    m = (my[:, None] * mx[None, :])[:, :, None]

    arr[y0:y1 + 1, x0:x1] = arr[y0:y1 + 1, x0:x1] * (1.0 - m) + fill * m
    p = os.path.join(tmp, "head-nomouth.png")
    Image.fromarray(np.clip(arr, 0, 255).astype(np.uint8), "RGBA").save(p)
    tw, th = even(cw * HEAD_S * K), even(ch * HEAD_S * K)
    return render_png([p, "-filter", "Lanczos", "-resize", f"{tw}x{th}!"], tmp, "head")


def svg_box(box):
    x, y, w, h = box
    sx, sy = STAGE[0], STAGE[1]
    return f'x="{x - sx:.2f}" y="{y - sy:.2f}" width="{w:.2f}" height="{h:.2f}"'


def extract_mask_polygon(mask_path, box):
    """Trace largest connected mask contour, simplify via Douglas-Peucker, and verify IoU > 0.96."""
    im = Image.open(mask_path).convert("L")
    arr = np.array(im) > 127
    h, w = arr.shape

    # Keep only the largest connected component via BFS so tiny noise specks don't break tracing.
    visited = np.zeros_like(arr, dtype=bool)
    best_comp = []
    for r in range(h):
        for c in range(w):
            if arr[r, c] and not visited[r, c]:
                comp = []
                stack = [(r, c)]
                visited[r, c] = True
                while stack:
                    cr, cc = stack.pop()
                    comp.append((cr, cc))
                    for dr, dc in ((-1, 0), (1, 0), (0, -1), (0, 1)):
                        nr, nc = cr + dr, cc + dc
                        if 0 <= nr < h and 0 <= nc < w and arr[nr, nc] and not visited[nr, nc]:
                            visited[nr, nc] = True
                            stack.append((nr, nc))
                if len(comp) > len(best_comp):
                    best_comp = comp

    clean = np.zeros_like(arr, dtype=bool)
    for r, c in best_comp:
        clean[r, c] = True

    # Find topmost-leftmost pixel on the boundary and Moore-neighbor trace clockwise.
    padded = np.pad(clean, 1, constant_values=False)
    sr, sc = next((r, c) for r in range(1, h + 1) for c in range(1, w + 1) if padded[r, c])
    # Clockwise 8-neighborhood starting from West
    dirs = [(0, -1), (-1, -1), (-1, 0), (-1, 1), (0, 1), (1, 1), (1, 0), (1, -1)]
    contour = [(sr, sc)]
    cr, cc = sr, sc
    back_dir = 0  # came from West (padded[sr, sc-1] is False)
    for _ in range(w * h * 4):
        found = False
        for step in range(8):
            d = (back_dir + step) % 8
            nr, nc = cr + dirs[d][0], cc + dirs[d][1]
            if padded[nr, nc]:
                prev_d = (d - 1) % 8
                # Backtrack direction from (nr, nc) to the empty neighbor just before (nr, nc)
                br, bc = cr + dirs[prev_d][0], cc + dirs[prev_d][1]
                back_dir = dirs.index((br - nr, bc - nc))
                cr, cc = nr, nc
                if (cr, cc) == (sr, sc):
                    found = True
                    break
                contour.append((cr, cc))
                found = True
                break
        if not found or (cr, cc) == (sr, sc):
            break

    # Convert back to unpadded pixel center coordinates
    pts = [(c - 0.5, r - 0.5) for r, c in contour]

    def dp(seq, eps):
        if len(seq) <= 3:
            return seq
        ax, ay = seq[0]
        bx, by = seq[-1]
        dx, dy = bx - ax, by - ay
        denom = (dx * dx + dy * dy) ** 0.5
        best_i, best_d = 0, -1.0
        for i in range(1, len(seq) - 1):
            px, py = seq[i]
            dist = abs(dy * px - dx * py + bx * ay - by * ax) / denom if denom > 0 else ((px - ax) ** 2 + (py - ay) ** 2) ** 0.5
            if dist > best_d:
                best_d = dist
                best_i = i
        if best_d > eps:
            return dp(seq[:best_i + 1], eps)[:-1] + dp(seq[best_i:], eps)
        return [seq[0], seq[-1]]

    # Split closed contour into two halves at farthest vertex from pts[0] so DP simplifies cleanly.
    p0 = pts[0]
    far_i = max(range(1, len(pts)), key=lambda i: (pts[i][0] - p0[0]) ** 2 + (pts[i][1] - p0[1]) ** 2)
    eps = 2.5
    simp = dp(pts[:far_i + 1], eps)[:-1] + dp(pts[far_i:] + [pts[0]], eps)[:-1]

    # Verify IoU against clean raster mask
    poly_img = Image.new("L", (w, h), 0)
    ImageDraw.Draw(poly_img).polygon(simp, fill=255)
    poly_arr = np.array(poly_img) > 127
    inter = np.logical_and(clean, poly_arr).sum()
    union = np.logical_or(clean, poly_arr).sum()
    iou = float(inter) / float(union) if union else 0.0
    if iou < 0.96:
        raise RuntimeError(f"mask polygon IoU too low: {iou:.4f} (vertices={len(simp)})")

    bx, by, bw, bh = box
    sx, sy = STAGE[0], STAGE[1]
    stage_pts = [((px / w) * bw + (bx - sx), (py / h) * bh + (by - sy)) for px, py in simp]
    d = "M " + " L ".join(f"{x:.1f} {y:.1f}" for x, y in stage_pts) + " Z"
    return d, len(simp), iou


def pack_atlas(sprites, tmp):
    """Shelf-pack sprites (sorted tallest-first) with ATLAS_PAD transparent margin."""
    items = []
    for name, path, box in sprites:
        im = Image.open(path).convert("RGBA")
        items.append((name, im, im.width, im.height, box))
    items.sort(key=lambda it: (-it[3], -it[2]))

    # Choose compact HD atlas width (~2048px at K=0.72 fits head + body + parts cleanly)
    max_w = max(w + 2 * ATLAS_PAD for _, _, w, _, _ in items)
    atlas_w = even(max(2048, max_w))
    x, y, row_h = ATLAS_PAD, ATLAS_PAD, 0
    placed = []
    for name, im, w, h, box in items:
        if x + w + ATLAS_PAD > atlas_w:
            x = ATLAS_PAD
            y += row_h + ATLAS_PAD
            row_h = 0
        placed.append((name, im, x, y, w, h, box))
        x += w + ATLAS_PAD
        row_h = max(row_h, h)
    atlas_h = even(y + row_h + ATLAS_PAD)
    assert atlas_w % 2 == 0 and atlas_h % 2 == 0
    for name, _, px, py, w, h, _ in placed:
        assert px % 2 == 0 and py % 2 == 0 and w % 2 == 0 and h % 2 == 0, f"odd sprite bounds for {name}"

    canvas = Image.new("RGBA", (atlas_w, atlas_h), (0, 0, 0, 0))
    for _, im, px, py, _, _, _ in placed:
        canvas.paste(im, (px, py))

    atlas_png = os.path.join(tmp, "atlas.png")
    canvas.save(atlas_png)
    atlas_hd_webp = os.path.join(OUT, "atlas-hd.webp")
    atlas_webp = os.path.join(OUT, "atlas.webp")
    magick(atlas_png, "-quality", 98, "-define", "webp:method=6", "-define", "webp:alpha-quality=100", atlas_hd_webp)
    magick(atlas_png, "-filter", "Lanczos", "-resize", f"{atlas_w // 2}x{atlas_h // 2}!",
           "-quality", 82, "-define", "webp:method=6", "-define", "webp:alpha-quality=85", atlas_webp)
    return (atlas_w, atlas_h), placed


def main():
    os.makedirs(OUT, exist_ok=True)
    for old in LEGACY_FILES:
        p = os.path.join(OUT, old)
        if os.path.exists(p):
            os.remove(p)

    sx, sy, sw, sh = STAGE
    hit = ", ".join(" ".join(f"{v:.3f}" for v in ((a - sx) / sw, (b - sy) / sh, (c - sx) / sw, (d - sy) / sh))
                    for a, b, c, d in HIT)
    css = [
        "/* Generated by tools/mascot.py: SVG stage geometry & hitboxes. Do not edit. */",
        f".mascot{{aspect-ratio:{sw}/{sh};--crouch:{CROUCH:.2f}px;--hit:{hit};"
        f"--eyes:{(FACE_CX - sx) / sw:.3f} {(EYE_Y - sy) / sh:.3f};"
        f"--neck:{NECK[0] - sx:.2f} {NECK[1] - sy:.2f}}}",
    ]

    sprites = []
    clip_paths = {}
    with tempfile.TemporaryDirectory() as tmp:
        bx, by, bw, bh = BODY_BOX
        body_crop = f"{bw}x{bh}+{bx}+{by}"
        sprites.append(("body-stand", single("body-stand.png", body_crop, 1, tmp, "body-stand"), BODY_BOX))
        sprites.append(("body-crouch", single("body-crouch.png", body_crop, 1, tmp, "body-crouch"), BODY_BOX))
        for pose in ("body-wave", "body-startled", "body-dangle"):
            p, box = body_pose(f"{pose}.png", tmp, pose)
            sprites.append((pose, p, box))

        head_box = (*HEAD_AT, HEAD_CROP[2] * HEAD_S, HEAD_CROP[3] * HEAD_S)
        sprites.append(("head", inpaint_head(tmp), head_box))

        glass_box = (FACE_CX - 850 * GLASS_S, GLASS_Y - 275 * GLASS_S, 1700 * GLASS_S, 550 * GLASS_S)
        sprites.append(("glasses", single("glasses.png", "1700x550+174+749", GLASS_S, tmp, "glasses"), glass_box))

        for side, sign in (("l", -1), ("r", 1)):
            wx, wy = WHITE[side]
            win_x, win_y = FACE_CX + sign * EYE_DX - wx * EYE_S, EYE_Y - wy * EYE_S
            win_box = (win_x, win_y, WIN[0] * EYE_S, WIN[1] * EYE_S)

            def cell(r, c):
                return f"{WIN[0]}x{WIN[1]}+{c * 448 + WIN_OX[side]}+{r * 756 + 150}"

            for state, (r, base_c) in LIDS.items():
                c = base_c + (0 if side == "l" else 1)
                name = f"lids-{side}-{state}"
                sprites.append((name, single("eye-frames.png", cell(r, c), EYE_S, tmp, name), win_box))

            r, c = BROW[side]
            brow_name = f"brow-{side}"
            sprites.append((brow_name, single("eye-frames.png", cell(r, c), EYE_S, tmp, brow_name, [
                "-gravity", "north", "-crop", f"{WIN[0]}x{BROW_H}+0+0", "+repage", "-gravity", "northwest",
                "-background", "none", "-extent", f"{WIN[0]}x{WIN[1]}",
            ]), win_box))

            sw_, sh_ = map(int, SOCK_CROP[side].split("+")[0].split("x"))
            scx, scy = SOCK_WHITE[side]
            sock_box = (win_x + wx * EYE_S - scx * SOCK_S, win_y + wy * EYE_S - scy * SOCK_S, sw_ * SOCK_S, sh_ * SOCK_S)

            sock = os.path.join(tmp, f"sock-{side}.png")
            magick(os.path.join(ART, "eye-parts.png"), "-crop", SOCK_CROP[side], "+repage", sock)
            mask = os.path.join(tmp, f"mask-{side}.png")
            magick(sock, "(", "+clone", "-alpha", "extract", ")", "-alpha", "off", "-colorspace", "HSL", "-channel", "B",
                   "-separate", "+channel", "-threshold", "55%", "-compose", "multiply", "-composite",
                   "-morphology", "Open", "Disk:5", "-morphology", "Close", "Disk:9", mask)

            clip_paths[side] = extract_mask_polygon(mask, sock_box)

            size = f"{even(sw_ * SOCK_S * K)}x{even(sh_ * SOCK_S * K)}!"
            sprites.append((f"white-{side}", render_png([sock, "-filter", "Lanczos", "-resize", size], tmp, f"white-{side}"), sock_box))
            sprites.append((f"lash-{side}", render_png([
                sock, "(", sock, "-alpha", "extract", "(", mask, "-negate", ")", "-compose", "multiply", "-composite", ")",
                "-alpha", "off", "-compose", "copy-opacity", "-composite", "-filter", "Lanczos", "-resize", size,
            ], tmp, f"lash-{side}"), sock_box))

            iw, ih = map(int, IRIS_CROP[side].split("+")[0].split("x"))
            iris_box = (sock_box[0] + scx * SOCK_S - iw * SOCK_S / 2,
                        sock_box[1] + scy * SOCK_S - ih * SOCK_S / 2,
                        iw * SOCK_S, ih * SOCK_S)
            sprites.append((f"iris-{side}", single("eye-parts.png", IRIS_CROP[side], SOCK_S, tmp, f"iris-{side}"), iris_box))

        (atlas_w, atlas_h), placed = pack_atlas(sprites, tmp)

    with open(os.path.join(OUT, "rig.css"), "w") as f:
        f.write("\n".join(css) + "\n")

    atlas_hd_size = os.path.getsize(os.path.join(OUT, "atlas-hd.webp"))
    atlas_size = os.path.getsize(os.path.join(OUT, "atlas.webp"))
    print(f"wrote atlas-hd.webp ({atlas_w}x{atlas_h}, {atlas_hd_size} B), atlas.webp ({atlas_w // 2}x{atlas_h // 2}, {atlas_size} B), and rig.css to static/mascot")
    for name, _, px, py, w, h, box in sorted(placed):
        print(f'  {name:14s}: {svg_box(box)} viewBox="{px} {py} {w} {h}"')
    for side, (d, verts, iou) in clip_paths.items():
        print(f'  clip-{side} ({verts} verts, IoU={iou:.4f}): {d}')


if __name__ == "__main__":
    main()
