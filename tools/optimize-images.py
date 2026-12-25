#!/usr/bin/env python3
"""Generate hero assets (HD for large or high-density screens, smaller for the rest) and 400w project thumbnails."""
import glob
import os
import subprocess
import tempfile

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ART = os.path.join(ROOT, "art")
STATIC = os.path.join(ROOT, "static")


def magick(*args):
    subprocess.run(["magick", *map(str, args)], check=True)


def avifenc(*args):
    subprocess.run(["avifenc", *map(str, args)], check=True)


def main():
    hero_master = os.path.join(ART, "hero.png")
    hero_hd = os.path.join(STATIC, "hero-hd.webp")
    hero_hd_avif = os.path.join(STATIC, "hero-hd.avif")

    hero = os.path.join(STATIC, "hero.webp")
    hero_sm = os.path.join(STATIC, "hero-sm.webp")
    hero_avif = os.path.join(STATIC, "hero.avif")
    hero_sm_avif = os.path.join(STATIC, "hero-sm.avif")

    with tempfile.TemporaryDirectory() as tmp:
        hd_16 = os.path.join(tmp, "hero-hd-16.png")
        mid_16 = os.path.join(tmp, "hero-16.png")
        sm_16 = os.path.join(tmp, "hero-sm-16.png")
        contrast = ("-sigmoidal-contrast", "2.5,45%")  # same on every size, so the color does not depend on the screen

        # HD tier (2560x1467 from a 16-bit master)
        magick(hero_master, "-depth", "16", "-filter", "Lanczos", "-resize", "2560x1467!", *contrast, hd_16)

        avifenc("-d", "10", "-y", "444", "-q", "96", "--speed", "4", hd_16, hero_hd_avif)
        magick(hd_16, "-depth", "8", "-define", "webp:lossless=true", "-define", "webp:method=6", hero_hd)

        # Smaller tiers (1920x1100 / 1440x825)
        magick(hero_master, "-depth", "16", *contrast, mid_16)
        magick(hero_master, "-depth", "16", "-resize", "1440x825!", *contrast, sm_16)

        avifenc("-d", "10", "-y", "444", "-q", "94", "--speed", "4", mid_16, hero_avif)
        avifenc("-d", "10", "-y", "444", "-q", "94", "--speed", "4", sm_16, hero_sm_avif)

        magick(mid_16, "-depth", "8", "-define", "webp:lossless=true", "-define", "webp:method=6", hero)
        magick(sm_16, "-depth", "8", "-define", "webp:lossless=true", "-define", "webp:method=6", hero_sm)

    # Project 400w thumbnails
    projects = sorted(glob.glob(os.path.join(STATIC, "projects", "*.webp")))
    for p in projects:
        if p.endswith("-400.webp"):
            continue
        thumb = p[:-5] + "-400.webp"
        magick(p, "-resize", "400x", "-quality", "76", "-define", "webp:method=6", thumb)

    # Print the sizes
    for p in [hero_hd_avif, hero_hd, hero_avif, hero_sm_avif, hero, hero_sm]:
        info = subprocess.check_output(["magick", "identify", "-format", "%wx%h", p], text=True).strip()
        print(f"{os.path.relpath(p, ROOT):35s} {info:10s} {os.path.getsize(p):7d} B")
    thumbs = sorted(glob.glob(os.path.join(STATIC, "projects", "*-400.webp")))
    orig_sum = sum(os.path.getsize(p[:-9] + ".webp") for p in thumbs)
    thumb_sum = sum(os.path.getsize(p) for p in thumbs)
    print(f"generated {len(thumbs)} project 400w thumbnails: {orig_sum // 1024} KB -> {thumb_sum // 1024} KB")

    icons_and_share_image()


def icons_and_share_image():
    """Favicons from the mascot's head on the site blue; link-preview image from art/preview.png."""
    art = os.path.join(ROOT, "art")
    with Image.open(os.path.join(art, "mascot", "reference.png")) as src:
        head = src.convert("RGBA").crop((120, 100, 1620, 1600))
        icon = Image.new("RGB", head.size, (58, 116, 190))
        icon.paste(head, mask=head.getchannel("A"))
        for size in (32, 180, 192, 512):
            out = os.path.join(STATIC, f"icon-{size}.png")
            icon.resize((size, size), Image.LANCZOS).save(out, optimize=True)
        icon.save(os.path.join(STATIC, "favicon.ico"), sizes=[(16, 16), (32, 32), (48, 48)])

    # 1200x675 JPG: keeps 16:9, stays under WhatsApp/Messenger's ~300 KB preview limit, and every scraper reads JPG.
    with Image.open(os.path.join(art, "preview.png")) as src:
        og = Image.new("RGB", src.size, (10, 10, 10))
        og.paste(src, mask=src.convert("RGBA").getchannel("A"))
        out = os.path.join(STATIC, "og.jpg")
        og.resize((1200, 675), Image.LANCZOS).save(out, quality=85, optimize=True, progressive=True)

    for name in ("icon-32.png", "icon-180.png", "icon-192.png", "icon-512.png", "favicon.ico", "og.jpg"):
        p = os.path.join(STATIC, name)
        print(f"{os.path.relpath(p, ROOT):35s} {os.path.getsize(p):7d} B")


if __name__ == "__main__":
    main()
