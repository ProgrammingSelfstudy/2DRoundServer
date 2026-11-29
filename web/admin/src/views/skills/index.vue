<template>
  <div class="management-page skill-editor" v-loading="loading">
    <div class="page-toolbar">
      <h1>技能配置</h1>
      <span v-if="library" class="muted">版本 {{ library.revision }}{{ dirty ? " · 有未发布修改" : "" }}</span>
      <div class="actions">
        <el-button @click="load">重新载入</el-button>
        <el-button :disabled="!draft || !!validation || checking || busy" @click="preview">测试预览</el-button>
        <el-button
          v-if="canWrite"
          type="primary"
          :disabled="!dirty || !!validation || checking"
          :loading="busy"
          @click="publish"
          >{{ bid ? "发布到实战" : bound(selected) ? "解除实战绑定" : "保存到技能库" }}</el-button
        >
      </div>
    </div>
    <el-alert v-if="error" type="error" :title="error" :closable="false" />
    <template v-if="library && draft">
      <div class="columns">
        <section class="panel">
          <h2>技能与游戏角色</h2>
          <el-form label-position="top">
            <el-form-item label="技能库">
              <el-select v-model="selected" aria-label="技能库" filterable @change="select">
                <el-option v-for="s in library.skills" :key="s.id" :value="s.id" :label="s.name + ' · ' + kinds[s.kind]" />
              </el-select>
            </el-form-item>
            <el-form-item label="游戏技能槽">
              <el-select
                v-model="bid"
                aria-label="游戏技能槽"
                clearable
                filterable
                :disabled="!canWrite"
                placeholder="选择英雄和技能等级以应用到实战"
              >
                <el-option
                  v-for="slot in slots"
                  :key="slot.bid"
                  :value="slot.bid"
                  :label="slot.heroName + ' · ' + slot.name + ' (' + slot.bid + ')'"
                />
              </el-select>
            </el-form-item>
            <p class="muted">
              {{ bid ? "发布后，持有此技能编号的角色在新对局中使用这份配置。" : "当前只在技能库中，可用测试预览试放。" }}
            </p>
            <el-form-item label="技能名称"
              ><el-input v-model="draft.name" aria-label="技能名称" :disabled="!canWrite"
            /></el-form-item>
            <div v-if="draft.kind === 'active'" class="pair">
              <el-form-item label="首发回合"
                ><el-input-number v-model="draft.firstRound" :min="1" :max="100" :disabled="!canWrite" aria-label="首发回合"
              /></el-form-item>
              <el-form-item label="冷却回合"
                ><el-input-number v-model="draft.cooldown" :min="0" :max="100" :disabled="!canWrite" aria-label="冷却回合"
              /></el-form-item>
            </div>
            <el-form-item label="自动说明"
              ><p class="description" data-testid="auto-description">
                {{ checking ? "正在按配置生成…" : validation || description?.auto }}
              </p></el-form-item
            >
            <el-form-item label="手写说明（可选）"
              ><el-input
                v-model="draft.desc"
                type="textarea"
                :rows="2"
                aria-label="手写说明"
                :disabled="!canWrite"
                placeholder="留空时使用自动说明"
            /></el-form-item>
          </el-form>
          <el-alert v-if="description?.mismatch" title="手写说明中的数字与配置不一致" type="warning" :closable="false" />
          <p v-if="owners" class="muted">技能库中的英雄：{{ owners }}</p>
        </section>
        <section class="panel">
          <h2>目标与效果</h2>
          <div v-if="!draft.targets?.length" class="muted">此技能通过属性加成生效。</div>
          <div v-for="g in draft.targets" :key="g.id" class="group">
            <strong>{{ g.id }}</strong>
            <span>{{ sides[g.side] || g.side }}{{ g.from ? " · 从 " + g.from + " 中选取" : "" }}</span>
            <el-select v-model="g.take" :aria-label="g.id + ' 目标人数'" :disabled="!canWrite">
              <el-option label="全体" value="all" /><el-option v-for="n in 9" :key="n" :value="n" :label="'最多 ' + n + ' 人'" />
            </el-select>
            <el-select v-model="g.order" :aria-label="g.id + ' 选取顺序'" :disabled="!canWrite">
              <el-option v-for="(label, key) in orders" :key="key" :value="key" :label="label" />
            </el-select>
          </div>
          <div v-for="(e, i) in draft.effects" :key="i" class="effect">
            <span>{{ effects[e.kind] || e.kind }} · {{ e.group }}</span>
            <label v-if="e.pct !== undefined"
              >攻击力 % <el-input-number v-model="e.pct" :min="0" :disabled="!canWrite" :aria-label="'效果 ' + (i + 1) + ' 倍率'"
            /></label>
            <label v-if="e.kind === 'damage'"
              >每人段数
              <el-input-number
                :model-value="e.hits || 1"
                :min="1"
                :max="30"
                :disabled="!canWrite"
                :aria-label="'效果 ' + (i + 1) + ' 每人段数'"
                @update:model-value="n => (e.hits = n)"
            /></label>
            <span v-if="e.status">{{ library.statuses.find(s => s.id === e.status)?.name }}</span>
          </div>
          <details @toggle="openRaw">
            <summary>完整技能配置</summary>
            <el-input v-model="raw" type="textarea" :rows="12" aria-label="完整技能 JSON" :disabled="!canWrite" />
            <el-button v-if="canWrite" @click="applyRaw">应用 JSON 到草稿</el-button>
          </details>
          <el-alert v-if="validation" :title="validation" type="error" :closable="false" />
          <h2>正式 H5 测试预览</h2>
          <el-form label-position="top">
            <el-form-item label="正式 H5 入口"
              ><el-input v-model="gameURL" aria-label="正式 H5 入口" placeholder="https://game.example.com/"
            /></el-form-item>
            <div class="pair">
              <el-form-item label="敌方木桩数"
                ><el-input-number v-model="targets" :min="0" :max="9" aria-label="敌方木桩数"
              /></el-form-item>
              <el-form-item label="随机种子"
                ><el-input-number v-model="seed" :min="0" :max="2147483647" aria-label="随机种子"
              /></el-form-item>
            </div>
          </el-form>
          <p v-if="previewStatus" role="status" data-testid="preview-result">{{ previewStatus }}</p>
        </section>
      </div>
    </template>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import { useAuthStore } from "@/stores/modules/auth";
import {
  checkSkill,
  getLibrary,
  previewSkill,
  publishSkill,
  type Change,
  type Description,
  type Library,
  type Skill
} from "@/api/skills";

const kinds = { normal: "普攻", active: "主动", passive: "被动" };
const sides: Record<string, string> = { enemy: "敌方", ally: "我方", self: "自身", victim: "受击者", attacker: "攻击者" };
const orders = {
  "": "按站位",
  position: "按站位排序",
  random: "随机",
  nearest: "距离最近",
  lowestHP: "生命比例最低",
  highestAtk: "攻击最高",
  highestSpeed: "速度最高",
  lowestDef: "防御最低"
};
const effects: Record<string, string> = {
  damage: "伤害",
  heal: "治疗",
  status: "施加状态",
  shield: "护盾",
  revive: "复活",
  dispel: "驱散",
  cast: "追加技能"
};
const auth = useAuthStore(),
  canWrite = computed(() => auth.hasPermission("write"));
const library = ref<Library>(),
  draft = ref<Skill>(),
  selected = ref("storm"),
  bid = ref<number>(),
  raw = ref(""),
  description = ref<Description>();
const loading = ref(false),
  busy = ref(false),
  checking = ref(false),
  error = ref(""),
  validation = ref(""),
  previewStatus = ref(""),
  gameURL = ref(""),
  targets = ref(6),
  seed = ref(17);
const originals = computed(() => library.value?.skills.find(x => x.id === selected.value));
const dirty = computed(
  () =>
    !!draft.value &&
    (JSON.stringify(draft.value) !== JSON.stringify(originals.value) || (bid.value || 0) !== bound(selected.value))
);
const slots = computed(() => library.value?.slots.filter(s => s.kind === draft.value?.kind) || []);
const owners = computed(() =>
  library.value?.units
    .filter(u => u.skills.includes(selected.value))
    .map(u => u.name)
    .join("、")
);
const drafts = new Map<string, { skill: Skill; bid?: number }>();
let active = "",
  epoch = 0,
  timer: ReturnType<typeof setTimeout>,
  closePreview = () => {};
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
function bound(id: string) {
  return Number(Object.entries(library.value?.bindings || {}).find(([, v]) => v === id)?.[0]) || 0;
}
function select(id: string) {
  if (active && draft.value) drafts.set(active, { skill: JSON.parse(JSON.stringify(draft.value)), bid: bid.value });
  const saved = drafts.get(id),
    source = saved?.skill || library.value?.skills.find(s => s.id === id);
  active = id;
  selected.value = id;
  draft.value = source ? JSON.parse(JSON.stringify(source)) : undefined;
  bid.value = saved ? saved.bid : bound(id) || undefined;
  previewStatus.value = "";
  raw.value = JSON.stringify(draft.value, null, 2);
  description.value = library.value?.descriptions[id];
}
async function load() {
  loading.value = true;
  error.value = "";
  try {
    const data = await getLibrary();
    library.value = data;
    drafts.clear();
    active = "";
    if (!gameURL.value) gameURL.value = data.gameURL || sessionStorage.getItem("skill-h5-url") || "";
    select(data.skills.some(s => s.id === selected.value) ? selected.value : data.skills[0].id);
  } catch (e) {
    error.value = message(e);
  } finally {
    loading.value = false;
  }
}
function change(): Change {
  return {
    revision: library.value!.revision,
    bid: bid.value || 0,
    skill: JSON.parse(JSON.stringify(draft.value)),
    targets: targets.value,
    seed: seed.value
  };
}
watch(
  () => JSON.stringify([draft.value, bid.value]),
  () => {
    const id = ++epoch;
    clearTimeout(timer);
    validation.value = "";
    if (!draft.value) return;
    if (!dirty.value) {
      checking.value = false;
      description.value = library.value?.descriptions[selected.value];
      return;
    }
    checking.value = true;
    const q = change();
    timer = setTimeout(async () => {
      try {
        const result = await checkSkill(q);
        if (epoch === id) description.value = result;
      } catch (e) {
        if (epoch === id) validation.value = message(e);
      } finally {
        if (epoch === id) checking.value = false;
      }
    }, 150);
  }
);
async function publish() {
  busy.value = true;
  error.value = "";
  try {
    const q = change(),
      result = await publishSkill(q);
    library.value!.revision = result.revision;
    library.value!.skills[library.value!.skills.findIndex(s => s.id === q.skill.id)] = q.skill;
    const bindings = library.value!.bindings;
    for (const k of Object.keys(bindings)) if (bindings[k] === q.skill.id) delete bindings[k];
    if (q.bid) bindings[q.bid] = q.skill.id;
    library.value!.descriptions[q.skill.id] = result.description;
    drafts.delete(q.skill.id);
    ElMessage.success(q.bid ? "已发布，新对局生效" : "技能库已保存");
  } catch (e) {
    error.value = message(e);
  } finally {
    busy.value = false;
  }
}
function openRaw(e: Event) {
  if ((e.currentTarget as HTMLDetailsElement).open) raw.value = JSON.stringify(draft.value, null, 2);
}
function applyRaw() {
  try {
    const value = JSON.parse(raw.value);
    if (value.id !== selected.value) throw Error("技能 ID 必须与所选技能一致");
    draft.value = value;
    error.value = "";
  } catch (e) {
    error.value = message(e);
  }
}
async function preview() {
  error.value = "";
  closePreview();
  try {
    const url = new URL(gameURL.value);
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password)
      throw Error("请输入正式 H5 的 HTTP 或 HTTPS 地址");
    sessionStorage.setItem("skill-h5-url", url.href);
    const channel = Array.from(crypto.getRandomValues(new Uint32Array(4)), v => v.toString(16).padStart(8, "0")).join("");
    url.searchParams.set("skillpreview", "admin");
    url.hash = new URLSearchParams({ channel, admin: location.origin }).toString();
    const target = window.open(url, "_blank");
    if (!target) throw Error("请允许打开 H5 预览窗口");
    previewStatus.value = "正在加载正式 H5 战场…";
    let ready = false,
      sent = false,
      packet: Awaited<ReturnType<typeof previewSkill>> | undefined;
    const send = () => {
      if (ready && packet && !sent) {
        sent = true;
        target.postMessage({ type: "skill-preview:play", channel, replay: packet }, url.origin);
      }
    };
    const listen = (event: MessageEvent) => {
      if (event.source !== target || event.origin !== url.origin || event.data?.channel !== channel) return;
      if (event.data.type === "skill-preview:ready") {
        ready = true;
        send();
      }
      if (event.data.type === "skill-preview:error") {
        error.value = "H5 预览失败：" + event.data.reason;
        previewStatus.value = "";
        closePreview();
      }
      if (event.data.type === "skill-preview:done" && packet) {
        previewStatus.value =
          "选中 " +
          packet.targets.length +
          " 人（" +
          (packet.targets.join("、") || "无") +
          "） · 画面中掉血 " +
          event.data.damaged.length +
          " 人（" +
          (event.data.damaged.join("、") || "无") +
          "）";
        closePreview();
      }
    };
    window.addEventListener("message", listen);
    const wait = setTimeout(() => {
      previewStatus.value = "H5 未返回播放结果，请核对入口地址及客户端版本。";
      closePreview();
    }, 90000);
    const stop = () => {
      clearTimeout(wait);
      window.removeEventListener("message", listen);
      if (closePreview === stop) closePreview = () => {};
    };
    closePreview = stop;
    try {
      packet = await previewSkill(change());
      send();
    } catch (e) {
      stop();
      target.close();
      throw e;
    }
  } catch (e) {
    error.value = message(e);
    previewStatus.value = "";
  }
}
onMounted(load);
onBeforeUnmount(() => {
  epoch++;
  clearTimeout(timer);
  closePreview();
});
</script>
<style scoped>
.skill-editor .actions {
  margin-left: auto;
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.columns {
  display: grid;
  grid-template-columns: minmax(260px, 0.8fr) minmax(340px, 1.2fr);
  gap: 24px;
}
.panel {
  min-width: 0;
}
.panel h2 {
  margin: 16px 0 12px;
}
.muted {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.description {
  margin: 0;
  line-height: 1.7;
  white-space: pre-wrap;
}
.pair,
.effect,
.group {
  display: flex;
  gap: 12px;
  align-items: center;
  flex-wrap: wrap;
}
.group,
.effect {
  padding: 10px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
.group .el-select {
  width: 130px;
}
.effect label {
  font-size: 13px;
}
.effect .el-input-number {
  width: 102px;
}
details {
  margin: 16px 0;
}
summary {
  cursor: pointer;
  margin-bottom: 8px;
}
@media (max-width: 900px) {
  .columns {
    grid-template-columns: 1fr;
    gap: 0;
  }
  .skill-editor .actions {
    margin-left: 0;
  }
}
</style>
