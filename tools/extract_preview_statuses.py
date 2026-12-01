"""Export native status definitions used by the skill trainer, preserving rank-specific buff IDs."""
import json
import re
import sys
import subprocess
import tempfile
from pathlib import Path

source, destination = map(Path, sys.argv[1:])
text = (source / "skill_data.lua").read_text()
start = text.index("Config.SkillData.data_get_buff = {")
table = text[start:text.index("\nfunction", start)]
out = {}
for match in re.finditer(r"\n\t\[(\d+)\] = \{(.*?)\n\t\},?", table, re.S):
    fields = dict(re.findall(r'\b(\w+) = ("(?:[^"\\]|\\.)*"|-?\d+)', match[2]))
    name, desc = (fields.get(k, '""').strip('"') for k in ("name", "desc"))
    if not name:
        continue
    out[match[1]] = dict(name=name, label=fields.get("client_desc", '""').strip('"'), text=desc, rounds=int(fields["duration"]),
                         negative=int(fields["positive_or_negative"]) in (2, 3),
                         stack=int(fields["join_type"]) == 1,
                         keep=bool(re.search("不可驱散|无法驱散|不能驱散|不[会可]被驱散|无法被驱散", desc)))
destination.write_text(json.dumps(out, ensure_ascii=False, separators=(",", ":")))

# Transformed versions and follow-ups have native skill rows of their own. Some
# do not appear in partners.json because a hero cannot equip them directly.
groups = {52050, 52150, 54131, 54650, 55350, 76431, 77311}
variant_ids = set()
for file in sorted(source.glob("skill_data[0-9].lua")):
    for bid in re.findall(r'^\s*\[(\d+)\.0\] = "\{', file.read_text(), re.M):
        if int(bid) // 10 in groups:
            variant_ids.add(int(bid))
with tempfile.TemporaryDirectory() as temp:
    partners = Path(temp) / "partners.json"
    partners.write_text('{"partners":{}}')
    subprocess.run([sys.executable, str(Path(__file__).with_name("extract_skills.py")),
                    str(source), str(partners), str(destination.with_name("preview_variants.json")),
                    *map(str, sorted(variant_ids))], check=True)
