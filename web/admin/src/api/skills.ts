import { api } from "@/auth/runtime";
import type { PassiveResult } from "@/domain/skillPassiveReport";

export type SkillKind = "normal" | "active" | "passive";
export interface TargetGroup {
  id: string;
  side: string;
  take: number | "all";
  takePercent?: number;
  order?: string;
  from?: string;
  range?: number;
  exclude?: string;
  area?: string;
  filter?: Record<string, unknown>;
}
export interface Effect {
  kind: string;
  group: string;
  pct?: number;
  targetHP?: number;
  hits?: number;
  chance?: number;
  status?: string;
}
export interface Skill {
  id: string;
  template?: string;
  name: string;
  kind: SkillKind;
  desc?: string;
  targets?: TargetGroup[];
  effects?: Effect[];
  cooldown?: number;
  firstRound?: number;
}
export interface Description {
  auto: string;
  text: string;
  mismatch: boolean;
}
export interface Slot {
  bid: number;
  name: string;
  kind: SkillKind;
  hero: number;
  star: number;
  heroName: string;
  icon: string;
  description: string;
  first: number;
  cooldown: number;
  side: number;
  splitDamage?: boolean;
  overflowShield?: boolean;
  native?: NativeTuning;
  statusNames?: Record<number, string>;
}
export interface NativeTuning {
  ruleVersion?: number;
  mode: "all" | "count" | "percent";
  order: string;
  count: number;
  percent: number;
  damage: number;
  heal: number;
  targetHP: number;
  cost: number;
  cap: number;
  chase: boolean;
  statusChance?: Record<number, number>;
}
export interface NativePublication {
  revision: number;
  native: Record<number, NativeTuning> | null;
  nativeDescriptions: Record<number, string>;
}
export interface SkillHero {
  bid: number;
  name: string;
  camp: number;
  initialStar: number;
  stars: Record<number, number[]>;
}
export interface SkillArtwork {
  columns: number;
  heroes: number[];
  icons: string[];
}
export interface SkillPresentation {
  icon?: string;
  description?: string;
}
export interface Library extends NativePublication {
  revision: number;
  skills: Skill[];
  slots: Slot[];
  bindings: Record<string, string>;
  statuses: { id: string; name: string }[];
  units: { name: string; skills: string[] }[];
  descriptions: Record<string, Description>;
  gameURL: string;
  frameOrigin?: string;
  heroes: SkillHero[];
  art: SkillArtwork;
  presentation: Record<number, SkillPresentation> | null;
}
export interface TrainingOptions {
  passives?: number[];
  hero?: number;
  star?: number;
  casterMaxHp?: number;
  targetCount: number;
  attribute: "atk" | "def" | "speed";
  bonus: number;
  health: Record<number, number>;
}
export interface Change {
  revision: number;
  template?: string;
  skill: Skill;
  bid: number;
  targets: number;
  seed: number;
}
export interface Replay {
  passives?: PassiveResult[] | null;
  name: string;
  targets: number[];
  sid: number;
  statistics: {
    totalDamage: number;
    totalHpLoss: number;
    totalHealing: number;
    damagedTargets: number;
    rows: {
      pos: number;
      name: string;
      before: number;
      after: number;
      maxHP: number;
      damage: number;
      hpLoss: number;
      healing: number;
      damageHits: number;
      hpCost?: number;
      misses: number;
      selected: boolean;
    }[];
  };
}
export const getLibrary = () => api<Library>("/skills");
export const checkSkill = (q: Change) => api<Description>("/skills/check", { method: "POST", body: q });
export interface RulePublication {
  revision: number;
  skill: Skill;
  description: Description;
}
export interface RuleDraft {
  template: string;
  skill?: Skill;
  tuning?: NativeTuning;
}
export const publishNative = (bid: number, revision: number, tuning: NativeTuning) =>
  api<NativePublication>(`/skills/slots/${bid}/native`, { method: "PUT", body: { revision, tuning } });
export const publishSkill = (q: Change) =>
  api<RulePublication>(q.template ? `/skills/slots/${q.bid}/rule` : `/skills/${encodeURIComponent(q.skill.id)}`, {
    method: "PUT",
    body: q
  });
export const restoreSkillRule = (bid: number, revision: number) =>
  api<{ revision: number }>(`/skills/slots/${bid}/rule`, { method: "DELETE", body: { revision } });
export const previewSkill = (
  q: (Change | (Pick<Change, "bid" | "targets" | "revision" | "seed"> & { native: true; tuning?: NativeTuning })) & {
    training?: TrainingOptions;
  }
) => api<Replay>("/skills/preview", { method: "POST", body: q });
export const publishPresentation = (bid: number, revision: number, display: SkillPresentation) =>
  api<{ revision: number; presentation: SkillPresentation }>(`/skills/slots/${bid}/presentation`, {
    method: "PUT",
    body: { revision, ...display }
  });
