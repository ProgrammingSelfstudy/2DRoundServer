import { api } from "@/auth/runtime";

export interface SkillSource {
  source: string;
  bid: number;
  name: string;
  requirement: string;
  description: string;
}

export const getSkillSources = () => api<{ items: SkillSource[] }>("/skills/sources");
