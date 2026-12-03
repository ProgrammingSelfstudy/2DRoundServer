export interface PassiveStats {
  hp: number;
  maxHp: number;
  attack: number;
  defense: number;
  speed: number;
  crit: number;
  critDamage: number;
  damageBonus: number;
  mitigation: number;
  dodge: number;
}

export interface PassiveLog {
  event: string;
  pos?: number;
  detail: string;
}

export interface PassiveResult {
  bid: number;
  name: string;
  description?: string;
  triggered?: boolean;
  statsWithout?: Partial<PassiveStats>;
  statsWith?: Partial<PassiveStats>;
  events?: PassiveLog[];
  checks?: PassiveLog[];
}

const attributes: [keyof PassiveStats, string, number, string][] = [
  ["hp", "当前生命", 1, ""],
  ["maxHp", "生命上限", 1, ""],
  ["attack", "攻击力", 1, ""],
  ["defense", "防御力", 1, ""],
  ["speed", "速度", 1, ""],
  ["crit", "暴击率", 10, "%"],
  ["critDamage", "暴击伤害", 10, "%"],
  ["damageBonus", "伤害加成", 1, "%"],
  ["mitigation", "免伤", 1, "%"],
  ["dodge", "闪避", 1, "%"]
];

const format = new Intl.NumberFormat("zh-CN");

export function passiveAttributes(result: PassiveResult) {
  return attributes.flatMap(([key, label, divisor, suffix]) => {
    const before = result.statsWithout?.[key];
    const after = result.statsWith?.[key];
    if (typeof before !== "number" || typeof after !== "number") return [];
    return [
      {
        key,
        label,
        changed: before !== after,
        without: format.format(before / divisor) + suffix,
        with: format.format(after / divisor) + suffix
      }
    ];
  });
}

export function passiveComparison(passive: PassiveResult) {
  const paired = passiveAttributes(passive);
  return {
    changed: paired.filter(attribute => attribute.changed),
    unchangedSummary:
      paired.length === attributes.length ? "本次施法者属性无变化" : paired.length ? "本次有对照记录的施法者属性无变化" : ""
  };
}
