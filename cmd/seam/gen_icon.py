"""Generate Seam's obsidian hardware app icon and crisp tray icon using pure-Python SDF math."""
from math import hypot
from pathlib import Path
from struct import pack
from zlib import compress, crc32

HERE = Path(__file__).parent


def clamp(v: float, lo: float = 0.0, hi: float = 1.0) -> float:
    return lo if v < lo else hi if v > hi else v


def smoothstep(e0: float, e1: float, x: float) -> float:
    t = clamp((x - e0) / (e1 - e0))
    return t * t * (3.0 - 2.0 * t)


def mix(a: float, b: float, t: float) -> float:
    return a + (b - a) * t


def blend(bg: tuple[float, float, float, float], fg: tuple[float, float, float, float]) -> tuple[float, float, float, float]:
    br, bg_, bb, ba = bg
    fr, fg_, fb, fa = fg
    out_a = fa + ba * (1.0 - fa)
    if out_a <= 1e-6:
        return (0.0, 0.0, 0.0, 0.0)
    return (
        (fr * fa + br * ba * (1.0 - fa)) / out_a,
        (fg_ * fa + bg_ * ba * (1.0 - fa)) / out_a,
        (fb * fa + bb * ba * (1.0 - fa)) / out_a,
        out_a,
    )


def rbox_sdf(x: float, y: float, cx: float, cy: float, hw: float, hh: float, r: float) -> float:
    """Signed distance to an axis-aligned rounded rectangle."""
    dx = abs(x - cx) - (hw - r)
    dy = abs(y - cy) - (hh - r)
    return hypot(max(dx, 0.0), max(dy, 0.0)) + min(max(dx, dy), 0.0) - r


def capsule_v_sdf(x: float, y: float, cx: float, y0: float, y1: float, r: float) -> float:
    """Signed distance to a vertical capsule from (cx, y0) to (cx, y1) with radius r."""
    py = clamp(y, y0, y1)
    return hypot(x - cx, y - py) - r


def png_chunk(tag: bytes, data: bytes) -> bytes:
    return pack(">I", len(data)) + tag + data + pack(">I", crc32(tag + data) & 0xFFFFFFFF)


def write_png(path: Path, size: int, rows: bytearray) -> None:
    ihdr = png_chunk(b"IHDR", pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0))
    idat = png_chunk(b"IDAT", compress(rows, 9))
    iend = png_chunk(b"IEND", b"")
    path.write_bytes(b"\x89PNG\r\n\x1a\n" + ihdr + idat + iend)


def sample_app(x: float, y: float, bold: bool = False) -> tuple[float, float, float, float]:
    """Evaluate Seam's obsidian-and-coral icon at normalized coordinates [-0.5, 0.5]."""
    half_box = 0.445 if bold else 0.422
    corner_r = 0.205 if bold else 0.19
    px_edge = 0.0022 if not bold else 0.008

    d_base = rbox_sdf(x, y, 0.0, 0.0, half_box, half_box, corner_r)
    base_a = 1.0 - smoothstep(-px_edge, px_edge, d_base)
    if base_a <= 1e-4:
        return (0.0, 0.0, 0.0, 0.0)

    # Matte obsidian surface matching Seam UI (#181818 -> #1e1e21) with subtle studio top light
    vt = clamp((y + half_box) / (2.0 * half_box))
    bg_r = mix(0.145, 0.082, vt)
    bg_g = mix(0.145, 0.082, vt)
    bg_b = mix(0.160, 0.092, vt)

    # Subtle localized warm ambient glow behind the center seam (restrained, no neon)
    d_glow = hypot((x - 0.04) * 1.1, (y - 0.02) * 1.0)
    glow = (1.0 - smoothstep(0.0, 0.38, d_glow)) ** 2.4
    bg_r += glow * 0.070
    bg_g += glow * 0.015
    bg_b += glow * 0.018

    col = (bg_r, bg_g, bg_b, base_a)

    # Crisp hairline bevel rim around the obsidian squircle (stronger at top edge)
    rim_w = 0.010 if not bold else 0.016
    rim = (1.0 - smoothstep(0.0, rim_w, abs(d_base + rim_w * 0.55))) * base_a
    rim_light = mix(0.20, 0.055, vt)
    col = blend(col, (0.95, 0.96, 1.0, rim * rim_light))

    # Two landscape displays meeting along a machined vertical coral seam at x = seam_x:
    # Left display: primary widescreen monitor (landscape)
    # Right display: compact secondary laptop display (landscape, bottom-aligned)
    seam_x = 0.045
    gap = 0.032 if not bold else 0.038
    stroke = 0.028 if not bold else 0.040
    frame_r = 0.046 if not bold else 0.054

    l_x0, l_x1 = -0.305, seam_x - gap
    l_y0, l_y1 = -0.145, 0.130
    l_cx, l_cy = (l_x0 + l_x1) * 0.5, (l_y0 + l_y1) * 0.5
    l_hw, l_hh = (l_x1 - l_x0) * 0.5, (l_y1 - l_y0) * 0.5

    r_x0, r_x1 = seam_x + gap, 0.305
    r_y0, r_y1 = -0.045, 0.130
    r_cx, r_cy = (r_x0 + r_x1) * 0.5, (r_y0 + r_y1) * 0.5
    r_hw, r_hh = (r_x1 - r_x0) * 0.5, (r_y1 - r_y0) * 0.5

    d_left = rbox_sdf(x, y, l_cx, l_cy, l_hw, l_hh, frame_r)
    d_right = rbox_sdf(x, y, r_cx, r_cy, r_hw, r_hh, frame_r)
    d_frames = min(d_left, d_right)

    # Soft drop shadow under display frames for crisp hardware depth
    d_shadow = min(
        rbox_sdf(x, y - 0.016, l_cx, l_cy, l_hw, l_hh, frame_r),
        rbox_sdf(x, y - 0.016, r_cx, r_cy, r_hw, r_hh, frame_r),
    )
    sh_a = (1.0 - smoothstep(-0.004, 0.036, d_shadow)) * 0.40 * base_a
    col = blend(col, (0.02, 0.02, 0.03, sh_a))

    # Translucent dark glass interior of both screens
    in_fill_a = (1.0 - smoothstep(-px_edge, px_edge, d_frames)) * base_a
    if in_fill_a > 1e-4:
        glass_t = clamp((y + 0.15) / 0.30)
        gr = mix(0.175, 0.115, glass_t)
        gg = mix(0.178, 0.116, glass_t)
        gb = mix(0.196, 0.130, glass_t)
        col = blend(col, (gr, gg, gb, in_fill_a * 0.94))

    # Brushed silver-white precision frame borders
    d_left_in = rbox_sdf(x, y, l_cx, l_cy, l_hw - stroke, l_hh - stroke, max(0.012, frame_r - stroke * 0.7))
    d_right_in = rbox_sdf(x, y, r_cx, r_cy, r_hw - stroke, r_hh - stroke, max(0.012, frame_r - stroke * 0.7))
    d_ring_l = max(d_left, -d_left_in)
    d_ring_r = max(d_right, -d_right_in)
    d_ring = min(d_ring_l, d_ring_r)
    ring_a = (1.0 - smoothstep(-px_edge, px_edge, d_ring)) * base_a
    if ring_a > 1e-4:
        ft = clamp((y + 0.15) / 0.30)
        fr = mix(0.95, 0.81, ft)
        fg = mix(0.96, 0.83, ft)
        fb = mix(0.98, 0.87, ft)
        col = blend(col, (fr, fg, fb, ring_a))

    # Precision machined Coral Seam bar along the exact shared contact segment
    seam_r = 0.014 if not bold else 0.020
    seam_y0 = r_y0 + 0.012
    seam_y1 = r_y1 - 0.012
    d_seam = capsule_v_sdf(x, y, seam_x, seam_y0, seam_y1, seam_r)

    # Restrained tight ambient reflection (no neon glow)
    seam_bloom = (1.0 - smoothstep(0.0, 0.055, max(d_seam, 0.0))) ** 2.2 * 0.24 * base_a
    col = blend(col, (1.0, 0.38, 0.38, seam_bloom))

    seam_a = (1.0 - smoothstep(-px_edge, px_edge, d_seam)) * base_a
    if seam_a > 1e-4:
        st = clamp((y - seam_y0) / max(1e-4, seam_y1 - seam_y0))
        sr = 1.0
        sg = mix(0.43, 0.35, st)
        sb = mix(0.43, 0.36, st)
        col = blend(col, (sr, sg, sb, seam_a))

    return col


def render(path: Path, size: int, bold: bool = False) -> None:
    aa = 2 if size >= 512 else 4
    inv_aa2 = 1.0 / (aa * aa)
    rows = bytearray()
    for py in range(size):
        rows.append(0)
        for px in range(size):
            r = g = b = a = 0.0
            for sy in range(aa):
                ny = ((py + (sy + 0.5) / aa) / size) - 0.5
                for sx in range(aa):
                    nx = ((px + (sx + 0.5) / aa) / size) - 0.5
                    cr, cg, cb, ca = sample_app(nx, ny, bold=bold)
                    r += cr * ca
                    g += cg * ca
                    b += cb * ca
                    a += ca
            a *= inv_aa2
            if a > 1e-6:
                r = clamp((r * inv_aa2) / a)
                g = clamp((g * inv_aa2) / a)
                b = clamp((b * inv_aa2) / a)
            else:
                r = g = b = 0.0
            rows.extend((
                int(round(r * 255.0)),
                int(round(g * 255.0)),
                int(round(b * 255.0)),
                int(round(clamp(a) * 255.0)),
            ))
    write_png(path, size, rows)
    print(f"wrote {path} ({size}x{size})")


if __name__ == "__main__":
    render(HERE / "icon.png", 512, bold=False)
    render(HERE / "tray.png", 64, bold=True)
