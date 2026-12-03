<template>
  <SkillScopeList v-if="!hero && route.query.view === 'scope'" :library="library" />
  <SkillSourceList v-else-if="!hero && route.query.view === 'sources'" @back="backToHeroes" />
  <section v-else-if="!hero" aria-label="英雄列表">
    <div class="list-tools">
      <el-input
        v-model="query"
        clearable
        :prefix-icon="Search"
        placeholder="搜索英雄或技能名称、编号"
        aria-label="搜索英雄或技能"
        class="search"
      />
      <el-select v-model="camp" aria-label="筛选阵营" class="camp-filter">
        <el-option label="全部阵营" :value="0" />
        <el-option v-for="(name, id) in camps" :key="id" :value="Number(id)" :label="name" />
      </el-select>
      <span class="count" aria-live="polite">{{ filtered.length }} 位英雄</span>
      <el-button @click="router.push({ query: { ...route.query, view: 'scope' } })">按目标范围查技能</el-button>
      <el-button @click="router.push({ query: { ...route.query, view: 'sources' } })">其他技能来源</el-button>
      <slot name="templates" />
    </div>
    <table class="hero-table">
      <thead>
        <tr>
          <th>英雄</th>
          <th class="camp-col">阵营</th>
          <th class="star-col">初始星级</th>
          <th>{{ query.trim() ? "技能" : "初始技能" }}</th>
          <th><span class="sr-only">详情</span></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in rows" :key="row.bid" @click="openHero(row)">
          <td>
            <button class="identity" type="button" :aria-label="'查看' + row.name + '的技能'" @click.stop="openHero(row)">
              <SkillThumbnail
                kind="hero"
                :index="library.art.heroes.indexOf(row.bid)"
                :columns="library.art.columns"
                :size="42"
              />
              <span
                ><strong>{{ row.name }}</strong
                ><small>{{ row.bid }}</small></span
              >
            </button>
          </td>
          <td class="camp-col">{{ camps[row.camp] || "—" }}</td>
          <td class="star-col">{{ row.initialStar }} 星</td>
          <td>
            <div class="icon-strip">
              <button
                v-for="id in visibleSkills(row)"
                :key="id"
                type="button"
                :title="skillName(id)"
                :aria-label="row.name + ' · ' + skillName(id) + ' · ' + id"
                @click.stop="openHero(row, id)"
              >
                <SkillThumbnail kind="skill" :index="iconIndex(id)" :columns="library.art.columns" :size="28" />
                <span v-if="query.trim()" class="match-detail"
                  >{{ skillName(id) }}<small>{{ id }} · {{ skillStar(row, id) }} 星</small></span
                >
              </button>
            </div>
          </td>
          <td class="arrow">
            <el-icon><ArrowRight /></el-icon>
          </td>
        </tr>
      </tbody>
    </table>
    <el-empty v-if="!rows.length" description="没有匹配的英雄或技能"
      ><el-button @click="router.replace({ query: {} })">清除筛选</el-button></el-empty
    >
    <el-pagination
      v-if="filtered.length > pageSize"
      v-model:current-page="page"
      :page-size="pageSize"
      :total="filtered.length"
      layout="prev, pager, next"
      :pager-count="5"
    />
  </section>
  <section v-else aria-label="英雄技能详情">
    <el-button link :icon="ArrowLeft" @click="backToHeroes">{{
      route.query.view === "scope" ? "返回目标范围列表" : "返回英雄列表"
    }}</el-button>
    <header class="hero-header">
      <SkillThumbnail kind="hero" :index="library.art.heroes.indexOf(hero.bid)" :columns="library.art.columns" :size="60" />
      <div class="hero-heading">
        <h2>{{ hero.name }}</h2>
        <p>{{ camps[hero.camp] }} · 编号 {{ hero.bid }}</p>
      </div>
      <label class="grade"
        >英雄星级
        <el-select :model-value="star" aria-label="英雄星级" @change="changeStar">
          <el-option v-for="n in grades" :key="n" :value="n" :label="n + ' 星'" />
        </el-select>
      </label>
    </header>
    <div v-if="slot" class="skill-layout">
      <nav class="slot-list" aria-label="该星级的技能">
        <h3>
          技能 <span>{{ skillIds.length }}</span>
        </h3>
        <button
          v-for="id in skillIds"
          :key="id"
          type="button"
          class="slot-row"
          :aria-current="slot.bid === id ? 'true' : undefined"
          @click="chooseSkill(id)"
        >
          <SkillThumbnail kind="skill" :index="iconIndex(id)" :columns="library.art.columns" :size="38" />
          <span
            ><strong>{{ skillName(id) }}</strong
            ><small>{{ kinds[slots.get(id)!.kind] }}</small></span
          >
        </button>
      </nav>
      <article class="skill-detail">
        <header class="detail-title">
          <SkillThumbnail kind="skill" :index="iconIndex(slot.bid)" :columns="library.art.columns" :size="52" />
          <div>
            <h3>{{ skillName(slot.bid) }}</h3>
            <small>{{ kinds[slot.kind] }}技能 · 编号 {{ slot.bid }}</small>
          </div>
          <el-button v-if="canWrite" :icon="EditPen" @click="editing = true">编辑图标和描述</el-button>
        </header>
        <p v-if="sharedStarRange" class="shared-stars">{{ sharedStarRange }} 星共用此技能，发布后同步生效。</p>
        <h4>技能描述</h4>
        <p class="skill-copy">{{ library.presentation?.[slot.bid]?.description || defaultDescription || "暂无技能描述" }}</p>
        <dl v-if="slot.kind === 'active'" class="timing">
          <div>
            <dt>首发回合</dt>
            <dd>第 {{ rule?.firstRound ?? slot.first }} 回合</dd>
          </div>
          <div>
            <dt>冷却时间</dt>
            <dd>{{ rule?.cooldown ?? slot.cooldown }} 回合</dd>
          </div>
        </dl>
        <div class="hero-rule"><slot name="rule" :slot="slot" :skill-ids="skillIds" :hero="hero?.bid" :star="star" /></div>
      </article>
    </div>
    <el-empty v-else description="此星级暂无技能数据" />
    <SkillDisplayEditor
      v-if="editing && slot && canWrite"
      :key="slot.bid"
      :library="library"
      :slot="slot"
      :name="skillName(slot.bid)"
      :default-description="defaultDescription"
      @close="editing = false"
      @published="displayPublished"
    />
  </section>
</template>
<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ArrowLeft, ArrowRight, EditPen, Search } from "@element-plus/icons-vue";
import type { Library, SkillHero, SkillPresentation } from "@/api/skills";
import { heroSkillGrades, searchHeroSkills } from "@/domain/heroSkillSearch";
import SkillSourceList from "./SkillSourceList.vue";
import SkillScopeList from "./SkillScopeList.vue";
import SkillThumbnail from "./SkillThumbnail.vue";
import SkillDisplayEditor from "./SkillDisplayEditor.vue";

const props = defineProps<{ library: Library; canWrite: boolean }>();
const emit = defineEmits<{
  published: [slot: number, display: SkillPresentation, revision: number];
}>();
const route = useRoute(),
  router = useRouter();
const camps: Record<number, string> = { 1: "海贼新星", 2: "草帽联盟", 3: "强者", 4: "海军", 5: "五皇团", 7: "传奇" };
const kinds = { normal: "普攻", active: "主动", passive: "被动" };
const editing = ref(false);
const query = computed({
  get: () => String(route.query.heroSearch || ""),
  set: (value: string) => {
    void router.replace({ query: { ...route.query, heroSearch: value || undefined, heroPage: undefined } });
  }
});
const camp = computed({
  get: () => Number(route.query.heroCamp) || 0,
  set: (value: number) => {
    void router.replace({ query: { ...route.query, heroCamp: value || undefined, heroPage: undefined } });
  }
});
const page = computed({
  get: () => Math.max(1, Number(route.query.heroPage) || 1),
  set: (value: number) => {
    void router.replace({ query: { ...route.query, heroPage: value > 1 ? value : undefined } });
  }
});
const pageSize = 12;
const slots = computed(() => new Map(props.library.slots.map(s => [s.bid, s])));
const rules = computed(() => new Map(props.library.skills.map(s => [s.id, s])));
const configured = computed(
  () =>
    new Set(
      [
        ...Object.keys(props.library.bindings),
        ...Object.keys(props.library.native || {}),
        ...Object.keys(props.library.presentation || {})
      ].map(Number)
    )
);
const heroGrades = computed(() => heroSkillGrades(props.library.heroes));
const matchedSkills = computed(() => searchHeroSkills(heroGrades.value, props.library.slots, skillName, query.value));
function visibleSkills(h: SkillHero) {
  return matchedSkills.value.get(h.bid) || h.stars[h.initialStar] || [];
}
function skillStar(h: SkillHero, id: number) {
  return heroGrades.value.get(h.bid)?.get(id);
}
const filtered = computed(() => {
  const needle = query.value.trim().toLowerCase();
  const editedHeroes = new Set(Array.from(configured.value, id => slots.value.get(id)?.hero));
  return props.library.heroes
    .filter(
      h =>
        (!camp.value || h.camp === camp.value) &&
        (h.name.toLowerCase().includes(needle) || String(h.bid).includes(needle) || matchedSkills.value.has(h.bid))
    )
    .sort(
      (a, b) =>
        Number(editedHeroes.has(b.bid)) - Number(editedHeroes.has(a.bid)) || b.initialStar - a.initialStar || a.bid - b.bid
    );
});
const rows = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize));
const hero = computed(() => props.library.heroes.find(h => h.bid === Number(route.query.hero)));
const grades = computed(() =>
  Object.keys(hero.value?.stars || {})
    .map(Number)
    .sort((a, b) => a - b)
);
const star = computed(() =>
  grades.value.includes(Number(route.query.star)) ? Number(route.query.star) : hero.value?.initialStar || 0
);
const skillIds = computed(() => hero.value?.stars[star.value] || []);
const slot = computed(() => {
  const ids = skillIds.value,
    wanted = Number(route.query.skill);
  return slots.value.get(ids.includes(wanted) ? wanted : (ids.find(id => configured.value.has(id)) ?? ids[0]));
});
const sharedStarRange = computed(() => {
  const currentHero = hero.value;
  const id = slot.value?.bid;
  if (!currentHero || !id) return "";
  const stars = grades.value.filter(n => currentHero.stars[n].includes(id));
  if (stars.length < 2) return "";
  const first = stars[0],
    last = stars[stars.length - 1];
  return last - first + 1 === stars.length ? `${first} 至 ${last}` : stars.join("、");
});
const rule = computed(() => (slot.value ? rules.value.get(props.library.bindings[slot.value.bid]) : undefined));
const defaultDescription = computed(() =>
  rule.value
    ? props.library.descriptions[rule.value.id]?.text || ""
    : props.library.nativeDescriptions?.[slot.value?.bid || 0] || slot.value?.description || ""
);
function skillName(id: number) {
  return rules.value.get(props.library.bindings[id])?.name || slots.value.get(id)?.name || String(id);
}
function iconIndex(id: number) {
  return props.library.art.icons.indexOf(props.library.presentation?.[id]?.icon || slots.value.get(id)?.icon || "");
}
function openHero(h: SkillHero, id?: number) {
  const skill = id ?? matchedSkills.value.get(h.bid)?.[0];
  void router.push({ query: { ...route.query, hero: h.bid, star: skill ? skillStar(h, skill) : undefined, skill } });
}
function backToHeroes() {
  void router.push({
    query:
      route.query.view === "scope"
        ? { ...route.query, hero: undefined, star: undefined, skill: undefined }
        : { heroSearch: route.query.heroSearch, heroCamp: route.query.heroCamp, heroPage: route.query.heroPage }
  });
}
function chooseSkill(id: number) {
  void router.replace({ query: { ...route.query, skill: id } });
}
function changeStar(n: number) {
  const oldIndex = skillIds.value.indexOf(slot.value?.bid || 0);
  void router.replace({ query: { ...route.query, star: n, skill: hero.value?.stars[n]?.[oldIndex] } });
}
watch(
  () => slot.value?.bid,
  () => {
    editing.value = false;
  }
);
function displayPublished(id: number, display: SkillPresentation, revision: number) {
  emit("published", id, display, revision);
  editing.value = false;
}
</script>
<style scoped>
.list-tools,
.hero-header,
.detail-title,
.identity,
.icon-strip,
.grade {
  display: flex;
  align-items: center;
}
.list-tools {
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}
.search {
  width: min(288px, 100%);
}
.camp-filter {
  width: 136px;
}
.count,
small,
.hero-heading p,
.grade,
dt {
  color: var(--el-text-color-regular);
  font-size: 13px;
}
.count {
  margin-left: auto;
}
.hero-table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
  font-size: 14px;
}
th {
  font-weight: 500;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-regular);
}
th,
td {
  padding: 9px 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
tbody tr {
  cursor: pointer;
}
tbody tr:hover {
  background: var(--el-fill-color-lighter);
}
.identity,
.icon-strip button,
.slot-row {
  font: inherit;
  color: inherit;
  border: 0;
  background: transparent;
  padding: 0;
  cursor: pointer;
  text-align: left;
}
.identity {
  gap: 12px;
}
strong,
small {
  display: block;
}
small {
  margin-top: 3px;
  font-weight: normal;
}
.icon-strip {
  gap: 5px;
  flex-wrap: wrap;
}
.icon-strip button {
  display: inline-flex;
}
.match-detail {
  margin: 0 6px;
  font-size: 13px;
}
.arrow {
  text-align: right;
  color: var(--el-text-color-secondary);
}
.hero-header {
  gap: 16px;
  flex-wrap: wrap;
  padding: 18px 0 22px;
  border-bottom: 1px solid var(--el-border-color);
}
h2,
h3,
h4,
p,
dd {
  margin: 0;
}
h2 {
  font-size: 22px;
}
.hero-heading p {
  margin-top: 5px;
}
.grade {
  gap: 10px;
  margin-left: auto;
}
.grade .el-select {
  width: 96px;
}
.skill-layout {
  display: grid;
  grid-template-columns: minmax(180px, 25%) minmax(0, 1fr);
  gap: 28px;
  margin-top: 22px;
}
.slot-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
  border-right: 1px solid var(--el-border-color-lighter);
  padding-right: 18px;
}
.slot-list h3 {
  font-size: 15px;
  margin: 0 0 10px;
}
.slot-list h3 span {
  margin-left: 3px;
  color: var(--el-text-color-regular);
  font-weight: normal;
  font-size: 13px;
}
.slot-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 10px;
  border-radius: 5px;
}
.slot-row:hover {
  background: var(--el-fill-color-light);
}
.slot-row[aria-current] {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}
.slot-row strong {
  font-size: 14px;
}
.detail-title {
  gap: 12px;
  flex-wrap: wrap;
}
.detail-title h3 {
  font-size: 19px;
}
.detail-title .el-button {
  margin-left: auto;
}
.skill-detail {
  min-width: 0;
}
.shared-stars {
  margin-top: 12px;
  color: var(--el-text-color-regular);
  font-size: 13px;
}
.skill-detail h4 {
  font-size: 14px;
  margin: 22px 0 7px;
}
.skill-copy {
  line-height: 1.8;
  max-width: 65ch;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.timing {
  display: flex;
  gap: 40px;
  margin: 20px 0;
}
dd {
  font-weight: 600;
  margin-top: 4px;
}
.hero-rule {
  border-top: 1px solid var(--el-border-color-lighter);
  margin-top: 20px;
  padding-top: 18px;
}
button:focus-visible {
  outline: 2px solid var(--el-color-primary);
  outline-offset: 2px;
}
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
}
@media (max-width: 780px) {
  .skill-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 18px;
  }
  .slot-list {
    flex-direction: row;
    overflow-x: auto;
    border-right: 0;
    border-bottom: 1px solid var(--el-border-color-lighter);
    padding: 0 0 9px;
  }
  .slot-list h3 {
    display: none;
  }
  .slot-row {
    flex: none;
  }
  .camp-col {
    display: none;
  }
}
@media (max-width: 560px) {
  .star-col,
  .arrow,
  .hero-table th:last-child {
    display: none;
  }
  .search {
    width: 100%;
  }
  th,
  td {
    padding: 8px 4px;
  }
  .identity {
    gap: 7px;
  }
  .icon-strip {
    gap: 3px;
  }
  .grade {
    margin-left: 0;
  }
  .detail-title .el-button {
    margin-left: 0;
  }
}
</style>
