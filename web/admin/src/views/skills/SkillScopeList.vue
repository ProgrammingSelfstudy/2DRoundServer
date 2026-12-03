<template>
  <section aria-label="按目标范围查技能">
    <el-button
      link
      :icon="ArrowLeft"
      @click="
        router.push({
          query: { heroSearch: route.query.heroSearch, heroCamp: route.query.heroCamp, heroPage: route.query.heroPage }
        })
      "
      >返回英雄列表</el-button
    >
    <h2>按目标范围查技能</h2>
    <div class="filters">
      <el-input
        v-model="search"
        clearable
        :prefix-icon="Search"
        placeholder="搜索英雄、技能或编号"
        aria-label="搜索目标范围列表"
      />
      <el-select v-model="mode" aria-label="命中范围">
        <el-option label="全体" value="all" />
        <el-option label="限定范围内全体" value="area" /><el-option label="按人数比例" value="percent" /><el-option
          label="固定人数"
          value="count"
        />
      </el-select>
      <el-select v-model="side" aria-label="目标阵营">
        <el-option label="敌方与友方" value="" /><el-option label="敌方" value="enemy" /><el-option label="友方" value="ally" />
      </el-select>
      <span role="status">{{ filtered.length }} 条技能配置</span>
    </div>
    <div class="scroll-table">
      <table>
        <thead>
          <tr>
            <th>英雄 / 星级</th>
            <th>技能 / 编号</th>
            <th>目标范围</th>
            <th>主效果倍率</th>
            <th>战斗规则</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in pageRows" :key="row.key">
            <td>
              {{ row.hero.name }}<small>{{ starLabel(row.stars) }}</small>
            </td>
            <td>
              <button type="button" @click="open(row)">{{ row.name }}</button><small>{{ row.bid }}</small>
            </td>
            <td>{{ row.scope }}</td>
            <td>{{ row.percentages }}</td>
            <td>{{ row.source }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <el-empty v-if="!filtered.length" description="没有匹配的技能配置" />
    <el-pagination
      v-if="filtered.length > size"
      v-model:current-page="page"
      :page-size="size"
      :total="filtered.length"
      layout="prev, pager, next"
      :pager-count="5"
    />
  </section>
</template>
<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ArrowLeft, Search } from "@element-plus/icons-vue";
import type { Library, SkillHero } from "@/api/skills";
const props = defineProps<{ library: Library }>();
const router = useRouter(),
  route = useRoute();
const search = ref(String(route.query.q || "")),
  mode = ref(String(route.query.scope || "all")),
  side = ref(String(route.query.side || "")),
  page = ref(Number(route.query.page) || 1);
const size = 15;
type Scope = {
  key: string;
  hero: SkillHero;
  stars: number[];
  bid: number;
  name: string;
  mode: string;
  side: string;
  scope: string;
  percentages: string;
  source: string;
};
const orderText: Record<string, string> = {
  front: "前排优先",
  front_middle: "仅前中排",
  random: "随机",
  max_atk: "攻击最高优先",
  min_hp: "生命比例最低优先"
};
const areaText: Record<string, string> = {
  front: "前排",
  middle: "中排",
  back: "后排",
  frontMiddle: "前中排",
  middleBack: "中后排",
  sameLane: "同列",
  sameRow: "同行",
  mostLane: "人数最多的列",
  mostRow: "人数最多的行"
};
const rows = computed(() => {
  const lib = props.library,
    out: Scope[] = [];
  const slots = new Map(lib.slots.map(s => [s.bid, s])),
    rules = new Map(lib.skills.map(s => [s.id, s]));
  for (const hero of lib.heroes) {
    const grades = new Map<number, number[]>();
    for (const [star, ids] of Object.entries(hero.stars))
      for (const id of new Set(ids)) {
        if (!grades.has(id)) grades.set(id, []);
        grades.get(id)!.push(Number(star));
      }
    for (const [id, stars] of grades) {
      const slot = slots.get(id);
      if (!slot) continue;
      const rule = rules.get(lib.bindings[id]),
        base = { hero, stars, bid: id, name: rule?.name || slot.name };
      if (rule) {
        for (const g of rule.targets || []) {
          if (g.from || !["enemy", "ally"].includes(g.side)) continue;
          const groupEffects = rule.effects?.filter(e => e.group === g.id) || [];
          const rates = groupEffects.map(e => {
            const effect =
              (
                {
                  damage: "伤害",
                  heal: "治疗",
                  shield: "护盾",
                  status: "附加状态",
                  dispel: "驱散",
                  revive: "复活",
                  cast: "追加技能"
                } as Record<string, string>
              )[e.kind] || e.kind;
            return [e.pct ? effect + " " + e.pct + "% 攻击力" : effect, e.targetHP ? e.targetHP / 10 + "% 目标生命上限" : ""]
              .filter(Boolean)
              .join(" + ");
          });
          const number = g.takePercent ? "存活目标的 " + g.takePercent + "%" : g.take === "all" ? "全体" : g.take + " 人";
          const limited = g.filter && Object.keys(g.filter).length ? "符合条件的" : "";
          const restricted = limited || areaText[g.area || ""] || g.exclude || g.range;
          out.push({
            ...base,
            key: hero.bid + "/" + id + "/" + g.id,
            mode: g.takePercent ? "percent" : g.take === "all" ? (restricted ? "area" : "all") : "count",
            side: g.side,
            scope: (g.side === "enemy" ? "敌方" : "友方") + (areaText[g.area || ""] || "") + limited + number,
            percentages: rates.join("、") || "—",
            source: "模板 · " + (rules.get(rule.template || "")?.name || rule.name)
          });
        }
        continue;
      }
      const n = lib.native?.[id] || slot.native;
      if (!n) continue;
      const faction = slot.side === 1 ? "敌方" : "友方",
        ranks: string[] = [];
      if (n.damage) ranks.push("伤害 " + n.damage + "% 攻击力");
      if (n.targetHP) ranks.push("附加 " + n.targetHP + "% 目标生命上限");
      if (n.heal) ranks.push("治疗 " + n.heal + "% 攻击力");
      for (const [bid, chance] of Object.entries(n.statusChance || {}))
        ranks.push((slot.statusNames?.[Number(bid)] || bid) + " " + chance + "%");
      const number = n.mode === "all" ? "全体" : n.mode === "percent" ? "存活人数的 " + n.percent + "%" : n.count + " 人";
      out.push({
        ...base,
        key: hero.bid + "/" + id,
        mode: n.mode === "all" && n.order === "front_middle" ? "area" : n.mode,
        side: slot.side === 1 ? "enemy" : "ally",
        scope: faction + number + (n.mode !== "all" || n.order === "front_middle" ? " · " + orderText[n.order] : ""),
        percentages: ranks.join("、") || "状态效果",
        source: lib.native?.[id] ? "已调数值" : "英雄原有规则"
      });
    }
  }
  return out;
});
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase();
  return rows.value.filter(
    r =>
      r.mode === mode.value &&
      (!side.value || side.value === r.side) &&
      [r.hero.name, r.name, r.bid, r.hero.bid].some(v => String(v).toLowerCase().includes(q))
  );
});
const pageRows = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size));
watch([mode, side, search], () => {
  page.value = 1;
});
function starLabel(stars: number[]) {
  const a = [...stars].sort((a, b) => a - b);
  return (a.length > 1 && a[a.length - 1] - a[0] + 1 === a.length ? a[0] + "–" + a[a.length - 1] : a.join("、")) + " 星";
}
function open(row: Scope) {
  void router.push({
    query: {
      ...route.query,
      view: "scope",
      scope: mode.value,
      side: side.value || undefined,
      q: search.value || undefined,
      page: page.value,
      hero: row.hero.bid,
      star: Math.min(...row.stars),
      skill: row.bid
    }
  });
}
</script>
<style scoped>
h2 {
  font-size: 20px;
  margin: 16px 0;
}
.filters {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  margin-bottom: 14px;
}
.filters .el-input {
  width: min(250px, 100%);
}
.filters .el-select {
  width: 144px;
}
.filters span,
small {
  color: var(--el-text-color-regular);
  font-size: 13px;
}
.filters span {
  margin-left: auto;
}
.scroll-table {
  overflow-x: auto;
}
table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
  font-size: 14px;
}
th,
td {
  border-bottom: 1px solid var(--el-border-color-lighter);
  padding: 10px 12px;
}
th {
  background: var(--el-fill-color-light);
  font-weight: 500;
  white-space: nowrap;
}
small {
  display: block;
  margin-top: 3px;
}
button {
  background: transparent;
  border: 0;
  color: var(--el-color-primary);
  font: inherit;
  text-align: left;
  cursor: pointer;
  padding: 0;
}
button:hover {
  text-decoration: underline;
}
.el-pagination {
  margin-top: 12px;
}
@media (max-width: 650px) {
  .filters .el-input {
    width: 100%;
  }
  th,
  td {
    padding: 8px;
  }
  table {
    min-width: 610px;
  }
}
</style>
