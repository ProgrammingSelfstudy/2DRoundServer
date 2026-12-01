"""Build the admin's same-origin thumbnail sheets and icon index from a published H5 CDN."""
import argparse
import json
from pathlib import Path

from PIL import Image, ImageOps


ROOT = Path(__file__).resolve().parents[1]
COLUMNS = 16
TILE = 64


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cdn", type=Path)
    root = parser.parse_args().cdn
    files = json.loads((root / "manifest.web.json").read_bytes())["files"]
    output = ROOT / "web/admin/src/assets/skill-catalog"
    output.mkdir(parents=True, exist_ok=True)

    def asset(key):
        entry = files[key]
        digest = entry["hash"]
        return root / "f" / digest[:2] / (digest + "." + entry["ext"])

    def sheet(name, keys):
        rows = (len(keys) + COLUMNS - 1) // COLUMNS
        image = Image.new("RGBA", (COLUMNS * TILE, rows * TILE))
        for i, key in enumerate(keys):
            with Image.open(asset(key)) as original:
                tile = ImageOps.contain(original.convert("RGBA"), (TILE, TILE), Image.Resampling.LANCZOS)
            x, y = i % COLUMNS * TILE, i // COLUMNS * TILE
            image.paste(tile, (x + (TILE - tile.width) // 2, y + (TILE - tile.height) // 2))
        image.save(output / (name + ".webp"), quality=84, method=6)

    partners = json.loads(asset("tables/partners.json").read_bytes())
    metadata = json.loads(asset("tables/hero_skill_info.json").read_bytes())
    heads = {}
    for bid, hero in partners["base"].items():
        head = partners["head"].get(f"{bid}_{hero[2]}", bid)
        key = f"icons/head/{head}.webp"
        if key in files:
            heads[int(bid)] = key
    heroes = sorted(heads)
    icons = sorted(key.removeprefix("icons/skill/").removesuffix(".webp") for key in files
                   if key.startswith("icons/skill/") and key.endswith(".webp"))
    sheet("heroes", [heads[bid] for bid in heroes])
    sheet("skills", [f"icons/skill/{icon}.webp" for icon in icons])
    # Older CDN tables can omit a star even when the server has distinct skills for it.
    native = json.loads((ROOT / "internal/game/data/partners.json").read_bytes())["partners"]
    hero_stars = {}
    for bid, hero in native.items():
        for star, row in hero["stars"].items():
            key = f"{bid}_{star}"
            ids = [sid for _, sid in row["skills"] if str(sid) in metadata["k"]]
            packaged = [sid for sid in metadata["h"].get(key, []) if str(sid) in metadata["k"]]
            if ids != packaged:
                hero_stars[key] = ids
    data = {"columns": COLUMNS, "heroes": heroes, "icons": icons,
            "defaults": {bid: row[2] for bid, row in metadata["k"].items() if row[2]},
            "heroStars": hero_stars}
    target = ROOT / "internal/game/data/skill_art.json"
    target.write_text(json.dumps(data, separators=(",", ":"), sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
