import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from skill_capture import scan


class SkillCaptureTest(unittest.TestCase):
    def test_damage_requires_opposing_groups_and_actual_hp_loss(self):
        objects = [
            {"pos": 1, "group": 1, "object_type": 2, "camp_type": 1, "hp": 20},
            {"pos": 2, "group": 1, "object_type": 2, "camp_type": 2, "hp": 20},
            {"pos": 10, "group": 2, "object_type": 2, "camp_type": 1, "hp": 20},
            {"pos": 18, "group": 2, "object_type": 3, "camp_type": 2, "hp": 20},
        ]
        frames = [{"cmd": 20027, "msg": {"combat_type": 1, "objects": objects}}]
        # Opposing heroes can have the same camp. A monster also has a group.
        for cmd, target, delta, flag in [(20002, 10, -1, 0), (20004, 18, -1, 1),
                                         (20004, 2, -1, 1), (20004, 18, 0, 0),
                                         (20004, 18, 1, 0), (20004, 1, -1, 0)]:
            effect = dict(order=1, actor=1, target=target, skill_bid_of_effect=1, effect_bid=1,
                          hp_changed=delta, actor_hp_changed=0, hp=10, is_dead=0,
                          camp_restrain=flag, buff_list=[], sub_effect_play_list=[])
            play = dict(order=1, actor=1, target=target, skill_bid=1, effect_play=[effect])
            frames.append({"cmd": cmd, "msg": {"combat_type": 1, "action_count": 1, "skill_plays": [play]}})
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "example.jsonl").write_text("".join(
                json.dumps(dict(frame, dir="s2c", t=i)) + "\n" for i, frame in enumerate(frames)))
            data = scan(root)
        self.assertEqual(data["opposing_damage_camps"], [
            dict(attacker=1, defender=1, zero=1, one=0), dict(attacker=1, defender=2, zero=0, one=1)])
        self.assertEqual(sum(x["zero"] + x["one"] for x in data["camps"]), 6)
        self.assertEqual(data["opposing_hero_positions"], [dict(pos=10, count=1, source="example.jsonl:1")])


if __name__ == "__main__":
    unittest.main()
