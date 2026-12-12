#!/usr/bin/env python3
"""Rebuild the compact skill evidence from a read-only tree of decoded captures."""

import argparse
from collections import Counter
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
FIXTURE = ROOT / "internal/game/testdata/skill_capture.json"
NOTES = ROOT / "docs/SKILL_CAPTURE_NOTES.md"
BEGIN = "<!-- skill_capture.py begin -->"
END = "<!-- skill_capture.py end -->"


def projection(effect, index):
    return {
        "index": index,
        **{k: effect[k] for k in ("order", "actor", "target", "skill_bid_of_effect",
                                  "effect_bid", "hp_changed", "hp", "is_dead")},
    }


def camp_rows(counts):
    pairs = sorted({(a, b) for a, b, _ in counts}, key=lambda p: tuple(-1 if x is None else x for x in p))
    return [dict(attacker=a, defender=b, zero=counts[a, b, 0], one=counts[a, b, 1]) for a, b in pairs]


def scan(root, source_id=None):
    frames, omitted, camps, subs, nested = (Counter() for _ in range(5))
    sub_hp_changes = Counter()
    damage_camps, hero_positions = Counter(), Counter()
    hero_sources = {}
    events, sub_examples, shadows = {}, {}, []
    distinct = set()
    unique_fx = unique_ones = 0
    files = sorted(root.rglob("*.jsonl"), key=lambda p: (len(p.parts), p))
    for path in files:
        rosters, health = {}, {}
        with path.open() as f:
            for line, raw in enumerate(f, 1):
                r = json.loads(raw)
                cmd, msg = r.get("cmd"), r.get("msg")
                if r.get("dir") != "s2c" or cmd not in (20027, 20002, 20004):
                    continue
                if not isinstance(msg, dict):
                    omitted[cmd] += 1
                    continue
                key = r.get("stream", r.get("connection_alias")), msg["combat_type"]
                if cmd == 20027:
                    health[key] = {o["pos"]: o.get("hp") for o in msg.get("objects", [])}
                    rosters[key] = {o["pos"]: o for o in msg.get("objects", [])}
                    for o in rosters[key].values():
                        if o.get("group") == 2 and o.get("object_type") == 2:
                            hero_positions[o["pos"]] += 1
                            hero_sources.setdefault(o["pos"], f"{path.relative_to(root)}:{line}")
                    continue
                if "skill_plays" not in msg:
                    omitted[cmd] += 1
                    continue
                frames[cmd] += 1
                identity = (r["t"], cmd, json.dumps(msg, sort_keys=True, separators=(",", ":")))
                new = identity not in distinct
                distinct.add(identity)
                plays = msg["skill_plays"]
                roster = rosters.get(key, {})
                for pi, p in enumerate(plays):
                    sid = p["skill_bid"]
                    location = dict(source=f"{path.relative_to(root)}:{line}", cmd=cmd,
                                    round=msg["action_count"], play=pi, order=p["order"],
                                    skill_bid=sid, actor=p["actor"], target=p["target"])
                    effects = p["effect_play"]
                    shadow = None
                    if sid == 517301 and cmd == 20004 and new:
                        shadow = dict(**location, effects=[])
                        shadows.append(shadow)
                    hp = health.setdefault(key, {})
                    for ei, e in enumerate(effects):
                        if shadow is not None:
                            shadow["effects"].append(dict(**projection(e, ei), hp_before=hp.get(e["target"]),
                                                          buff_count=len(e["buff_list"])))
                        if e["actor"] != e["target"] and hp.get(e["actor"]) is not None:
                            hp[e["actor"]] += e["actor_hp_changed"]
                        hp[e["target"]] = e["hp"]
                        src, flag = e["skill_bid_of_effect"], e["camp_restrain"]
                        if flag not in (0, 1):
                            raise ValueError(f"{location}: camp_restrain={flag}")
                        actor, target = roster.get(e["actor"], {}), roster.get(e["target"], {})
                        pair = actor.get("camp_type"), target.get("camp_type"), flag
                        camps[pair] += 1
                        if e["hp_changed"] < 0 and {actor.get("group"), target.get("group")} == {1, 2}:
                            damage_camps[pair] += 1
                        if new:
                            unique_fx += 1
                            unique_ones += flag
                        record = dict(**location, effect=projection(e, ei))

                        if src == source_id:
                            print(json.dumps(record, ensure_ascii=False))

                        def witness(name):
                            events.setdefault(name, record)

                        if cmd == 20002:
                            if src == 757402 and msg["action_count"] == 1:
                                witness("开场")
                            if src == 553204 and msg["action_count"] > 1:
                                witness("回合开始")
                            if src == 700901 and e["hp_changed"] > 0:
                                witness("跨回复活")
                        else:
                            if src == 776202 and pi == len(plays) - 1:
                                witness("回合结束")
                            if src == 213401:
                                witness("受击")
                            if src == 757202:
                                witness("见闻色反击标记")
                            if (src == 509402 and pi+1 < len(plays) and plays[pi+1]["skill_bid"] == 509021 and
                                    any(x["hp_changed"] < 0 for x in plays[pi+1]["effect_play"])):
                                witness("贝基反击标记")
                            if (sid == 509021 and pi and e["hp_changed"] < 0 and
                                    any(x["skill_bid_of_effect"] == 509402 for x in plays[pi-1]["effect_play"])):
                                witness("贝基反击出手")
                            if src == 214401 and any(x["is_dead"] for x in effects[:ei]):
                                witness("死亡")
                            if src == 773201 and e["hp_changed"] > 0 and any(
                                    x["is_dead"] and x["target"] == e["target"] for x in effects[:ei]):
                                witness("立即复活")
                            if src == 541104 and e["hp_changed"] < 0 and e["is_dead"]:
                                witness("击杀")
                            if (pi and ei == 0 and sid == src == 541104 and
                                    (plays[pi-1]["skill_bid"], plays[pi-1]["actor"]) == (sid, p["actor"]) and
                                    any(x["is_dead"] and x["hp_changed"] < 0 for x in plays[pi-1]["effect_play"])):
                                witness("击杀追施")
                            if src == 750203 and pi+1 < len(plays) and (
                                    plays[pi+1]["skill_bid"], plays[pi+1]["actor"]) == (sid, p["actor"]):
                                witness("连击标记")
                        children = e["sub_effect_play_list"]
                        if children:
                            nested[cmd] += 1
                        for si, sub in enumerate(children):
                            sub_id = sub["sub_skill_id"]
                            subs[sub_id] += 1
                            sub_hp_changes[sub_id] += int(sub["sub_hp_changed"] != 0)
                            sub_record = dict(**record, sub_index=si, sub=sub)
                            sub_examples.setdefault(sub_id, sub_record)
                            if sub_id == source_id:
                                print(json.dumps(sub_record, ensure_ascii=False))
    if not distinct:
        raise ValueError(f"No decoded 20002/20004 in {root}")
    return dict(scanned_jsonl=len(files), frames=dict(frames), omitted=dict(omitted),
                distinct_frames=len(distinct), distinct_effects=unique_fx, distinct_ones=unique_ones,
                camps=camp_rows(camps), opposing_damage_camps=camp_rows(damage_camps),
                opposing_hero_positions=[dict(pos=p, count=hero_positions[p], source=hero_sources[p])
                                         for p in sorted(hero_positions)],
                events=events, nested_parents=dict(nested),
                sub_sources=[dict(sub_skill_id=k, count=subs[k], nonzero_hp=sub_hp_changes[k], example=sub_examples[k]) for k in sorted(subs)],
                shadow=shadows)


def camp_table(counts):
    pairs = {(x["attacker"], x["defender"]): x for x in counts}
    camps = sorted({c for pair in pairs for c in pair if c is not None})
    rows = ["| 攻方 ＼ 守方 | " + " | ".join(map(str, camps)) + " |", "|---" + "|---:" * len(camps) + "|"]
    for a in camps:
        cells = [f"{x['zero']} / {x['one']}" if (x := pairs.get((a, b))) else "—" for b in camps]
        rows.append(f"| {a} | " + " | ".join(cells) + " |")
    unknown = [x for x in counts if x["attacker"] is None or x["defender"] is None]
    rows += ["", f"阵营缺失的记录中，0 有 {sum(x['zero'] for x in unknown)} 条，1 有 {sum(x['one'] for x in unknown)} 条。"]
    return rows


def tables(data):
    rows = ["| 触发 | 消息 / 回合 | play / effect 下标 | 外层技能 → 效果来源 | 效果施放 → 承受站位 | 抓包文件与行 |",
            "|---|---:|---:|---|---|---|"]
    for name in ("开场", "回合开始", "回合结束", "受击", "见闻色反击标记", "贝基反击标记", "贝基反击出手", "死亡", "立即复活", "跨回复活", "击杀", "击杀追施", "连击标记"):
        ex = data["events"].get(name)
        if ex is None:
            rows.append(f"| {name} | — | — | — | — | 无样本 |")
            continue
        e = ex["effect"]
        rows.append(f"| {name} | {ex['cmd']} / {ex['round']} | {ex['play']} / {e['index']} | "
                    f"{ex['skill_bid']} → {e['skill_bid_of_effect']} | {e['actor']} → {e['target']} | `{ex['source']}` |")
    rows += ["", "### 全部外层效果", "", "每格为原始记录数，按 `0 / 1` 计。横轴是守方，纵轴是攻方，「—」表示无样本。", ""]
    rows += camp_table(data["camps"])
    rows += ["", f"按相同时间戳、指令号和完整消息体去重后，共 {data['distinct_frames']} 帧、"
             f"{data['distinct_effects']} 条外层效果，其中 {data['distinct_ones']} 条为 1。"]
    rows += ["", "### 敌我之间的实际扣血", "", "只计内层 actor、target 分属 20027 的 group 1 和 2 且 hp_changed < 0 的外层效果。同阵营编号也可能分属敌我双方。", ""]
    rows += camp_table(data["opposing_damage_camps"])
    heroes = data["opposing_hero_positions"]
    if heroes:
        rows += ["", f"20027 中 group=2 且 object_type=2 的英雄共出现 {sum(h['count'] for h in heroes)} 次，"
                 f"站位覆盖 {', '.join(str(h['pos']) for h in heroes)}。两端样本见 `{heroes[0]['source']}`、`{heroes[-1]['source']}`。"]
    return "\n".join(rows)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("captures", type=Path)
    action = parser.add_mutually_exclusive_group()
    action.add_argument("--source", type=int, help="print each matching effect or sub-effect with its indices")
    action.add_argument("--check", action="store_true", help="compare both checked-in outputs")
    args = parser.parse_args()
    data = scan(args.captures, args.source)
    if args.source is not None:
        return
    before, rest = NOTES.read_text().split(BEGIN)
    _, after = rest.split(END)
    outputs = {FIXTURE: json.dumps(data, ensure_ascii=False, indent=2) + "\n",
               NOTES: before + BEGIN + "\n\n" + tables(data) + "\n\n" + END + after}
    for path, body in outputs.items():
        if args.check:
            if path.read_text() != body:
                raise SystemExit(f"out of date: {path}")
        else:
            path.write_text(body)


if __name__ == "__main__":
    main()
