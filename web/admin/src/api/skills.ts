import { api } from "@/auth/runtime";

export type SkillKind = "normal" | "active" | "passive";
export interface TargetGroup {
  id: string;
  side: string;
  take: number | "all";
  order?: string;
  from?: string;
  area?: string;
}
export interface Effect {
  kind: string;
  group: string;
  pct?: number;
  hits?: number;
  chance?: number;
  status?: string;
}
export interface Skill {
  id: string;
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
}
export interface Library {
  revision: number;
  skills: Skill[];
  slots: Slot[];
  bindings: Record<string, string>;
  statuses: { id: string; name: string }[];
  units: { name: string; skills: string[] }[];
  descriptions: Record<string, Description>;
  gameURL: string;
}
export interface Change {
  revision: number;
  skill: Skill;
  bid: number;
  targets: number;
  seed: number;
}
export interface Replay {
  name: string;
  targets: number[];
  sid: number;
}
export const getLibrary = () => api<Library>("/skills");
export const checkSkill = (q: Change) => api<Description>("/skills/check", { method: "POST", body: q });
export const publishSkill = (q: Change) =>
  api<{ revision: number; description: Description }>(`/skills/${encodeURIComponent(q.skill.id)}`, { method: "PUT", body: q });
export const previewSkill = (q: Change) => api<Replay>("/skills/preview", { method: "POST", body: q });
