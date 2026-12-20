#!/usr/bin/env python3
"""Generate responsive mobile hero and 400w project thumbnails for low-end/lossy networks."""
import glob
import os
import subprocess

from PIL import Image

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
STATIC = os.path.join(ROOT, "static")


def magick(*args):
    subprocess.run(["magick", *map(str, args)], check=True)


def main():
    hero = os.path.join(STATIC, "hero.webp")
    hero_sm = os.path.join(STATIC, "hero-sm.webp")
    hero_blur = os.path.join(STATIC, "hero-blur.webp")

    # Mobile hero: 960x550 (4x less VRAM than 1920x1100)
    magick(hero, "-resize", "960x550!", "-quality", "90", "-define", "webp:method=6", hero_sm)

    # Blurred hero overlay: full 1920x1100 smooth Gaussian blur so desktop gradients stay banding-free
    magick(hero, "-blur", "0x24", "-quality", "92", "-define", "webp:method=6", hero_blur)

    # Project 400w thumbnails
    projects = sorted(glob.glob(os.path.join(STATIC, "projects", "*.webp")))
    for p in projects:
        if p.endswith("-400.webp"):
            continue
        thumb = p[:-5] + "-400.webp"
        magick(p, "-resize", "400x", "-quality", "76", "-define", "webp:method=6", thumb)

    # Report summary
    for p in [hero, hero_sm, hero_blur]:
        with Image.open(p) as im:
            print(f"{os.path.relpath(p, ROOT):35s} {im.size[0]:4d}x{im.size[1]:<4d} {os.path.getsize(p):7d} B")
    thumbs = sorted(glob.glob(os.path.join(STATIC, "projects", "*-400.webp")))
    orig_sum = sum(os.path.getsize(p[:-9] + ".webp") for p in thumbs)
    thumb_sum = sum(os.path.getsize(p) for p in thumbs)
    print(f"generated {len(thumbs)} project 400w thumbnails: {orig_sum // 1024} KB -> {thumb_sum // 1024} KB")


if __name__ == "__main__":
    main()
