#!/usr/bin/env python3
"""Extract equipped talent, engraving and guild duel rules from restored client tables.

Usage: python3 tools/extract_worn_skills.py LUA_DIR internal/game/data
"""
import ast
import json
import re
import sys
from decimal import Decimal
from pathlib import Path

root, data = map(Path, sys.argv[1:])
talents = json.loads((data / "talent.json").read_text())
artifacts = json.loads((data / "artifact.json").read_text())
guild = json.loads((data / "guild_skill.json").read_text())
wanted = set(talents["back"]) | {str(i) for pool in artifacts["skills"] for i in pool}
wanted.update(str(s["skill_id"]) for s in guild["pvp_skills"] if s["skill_id"])
rows = {}
# Only selected numeric-ID rows are parsed. Braces inside descriptions are literals.
quoted_or_brace = re.compile(r'''"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[{}]''')
for file in sorted(root.glob("skill_data[0-9].lua")):
    for line in file.read_text().splitlines():
        m = re.fullmatch(r'\s*\[(\d+)\]\s*=\s*("(?:\\.|[^"\\])*"),?\s*', line)
        if not m or m[1] not in wanted:
            continue
        literal = quoted_or_brace.sub(lambda b: {"{": "[", "}": "]"}.get(b[0], b[0]), json.loads(m[2]))
        v = ast.literal_eval(literal)
        row = {"group": v[3], "grade": v[5], "name": v[1], "description": v[16].replace("%%", "%")}
        # Some talent tables use internal levels 1,3,5,4. Their named tiers
        # drive duplicate selection across talents and confirmed artifacts.
        for grade, label in enumerate(("初级", "中级", "高级", "超级"), 1):
            if isinstance(v[1], str) and v[1].startswith(label):
                row["grade"] = grade
                break
        # The final cleanse row accidentally declares the adjacent control-resist group.
        # Its name, description and effect ID all identify group 70020.
        if m[1] == "700206":
            row.update(group=70020, grade=4)
        attrs = {pair[0]: pair[1] for pair in v[14] if len(pair) == 2}
        if attrs:
            row["attrs"] = attrs
        # Parameters are per mille. The two special descriptions contain a
        # range or a plain multiplier whose first value has no percent sign.
        nums = [int(Decimal(x) * 10) for x in re.findall(r'(\d+(?:\.\d+)?)%', v[16])]
        if v[3] == 70041:
            nums = [int(n)*10 for n in re.search(r'(\d+)-(\d+)%', v[16]).groups()]
        if v[3] == 10011:
            nums += [int(Decimal(re.search(r'([\d.]+)倍', v[16])[1]) * 1000)]
        if v[3] == 70006:
            nums = [int(Decimal(re.search(r'提高([\d.]+)%', v[16])[1]) * 1000)]
        if nums:
            row["rates"] = nums
        if v[13]:
            row["effect"] = v[13][0]
        rows[m[1]] = row

(data / "worn_skills.json").write_text(json.dumps(rows, sort_keys=True, separators=(",", ":")) + "\n")
