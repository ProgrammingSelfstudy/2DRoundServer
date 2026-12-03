"""Extract supplementary campaign sprite formulas. Percentages use tenths of one percent."""
import re
from decimal import Decimal

def sprite_formula(skill_id, row):
    group = skill_id // 10
    if group not in {*range(2201, 2205), *range(2301, 2310), *range(2401, 2410)}:
        return {}
    text = row["des"]
    def pct(pattern):
        match = re.search(pattern, text)
        return int(Decimal(match[1])*10) if match else 0
    def count(pattern):
        match = re.search(pattern, text)
        return int(match[1]) if match else 0
    result = {
        "caster_hp":pct(r"(?:佩罗娜|通灵法阵)生命值([\d.]+)%"),
        "target_hp":pct(r"目标生命值([\d.]+)%"),
        "cap":count(r"不超过佩罗娜攻击力的(\d+)倍"),
        "chance":pct(r"^(\d+)%概率对敌方"),
        "def_ignore":pct(r"无视目标(\d+)%防御"),
        "bleed_bonus":pct(r"受到的伤害提升([\d.]+)%"),
        "bleed":pct(r"(\d+)%概率对目标附加【大出血】"),
        "slow":pct(r"(\d+)%对目标附加【减速】"),
        "stun":pct(r"(\d+)%概率对目标附加【(?:晕眩|迟缓)】"),
        "seal":pct(r"(\d+)%概率附加【封印】"),
        "anti_crit":pct(r"(\d+)%抗暴"),
        "reduction":pct(r"(\d+)%免伤"),
        "speed":pct(r"佩罗娜速度(\d+)%"),
        "accuracy_down":pct(r"命中下降(\d+)%"),
        "crit_down":pct(r"单位(\d+)%暴击率"),
        "caster_atk":pct(r"佩罗娜(\d+)%攻击"),
        "magic":pct(r"(\d+)%魔法伤害"),
        "armor":pct(r"提升(\d+)%防御"),
        "retaliate":pct(r"物理攻击时(\d+)%概率"),
        "block_targets":count(r"为随机(\d+)个己方单位附加"),
        "block_rounds":count(r"附加(\d+)回合的【控制格挡】"),
        "shock":pct(r"(\d+)%概率附加【感电】"),
        "guard":pct(r"有(\d+)%概率为己方"),
        "guard_targets":99 if "为己方全体单位附加【雷霆守护】" in text else count(r"为己方攻击最高(\d+)个"),
    }
    return {k:v for k,v in result.items() if v}
