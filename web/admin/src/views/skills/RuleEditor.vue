<template>
  <section class="rule-editor" :aria-label="slot ? '战斗规则' : '技能模板管理'">
    <header v-if="slot" class="rule-heading">
      <h4>战斗规则</h4>
      <small v-if="dirty">有未发布修改</small>
    </header>
    <label class="template-label" :for="slot ? 'hero-rule-template' : 'library-template'">{{
      slot ? "使用模板" : "技能模板"
    }}</label>
    <el-select
      :id="slot ? 'hero-rule-template' : 'library-template'"
      class="template-select"
      :model-value="selected"
      filterable
      :disabled="busy || (slot && !canWrite)"
      aria-label="技能模板"
      @change="selectTemplate"
    >
      <el-option v-if="slot" label="英雄原有规则" :value="NATIVE" />
      <el-option
        v-for="item in templates"
        :key="item.id"
        :value="item.id"
        :label="slot ? item.name : item.name + ' · ' + kinds[item.kind]"
      />
    </el-select>
    <template v-if="slot && selected === NATIVE">
      <p v-if="bound" class="muted">发布后恢复此技能编号的原有战斗规则。</p>
      <NativeSkillFields v-else-if="nativeDraft" v-model="nativeDraft" :slot="slot" :disabled="!canWrite || busy" />
      <p v-else class="muted">可选用同类型模板来调整此技能。</p>
      <el-button
        v-if="!bound && canWrite && library.native?.[slot.bid] && slot.native"
        link
        type="primary"
        @click="nativeDraft = JSON.parse(JSON.stringify(slot.native))"
        >载入默认数值</el-button
      >
    </template>
    <template v-if="draft">
      <div class="rule-columns">
        <div class="panel">
          <el-form label-position="top">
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
        </div>
        <div class="panel">
          <h4>目标与效果</h4>
          <div v-if="!draft.targets?.length" class="muted">此技能通过属性加成生效。</div>
          <div v-for="g in draft.targets" :key="g.id" class="group">
            <strong>{{ g.id }}</strong>
            <span>{{ sides[g.side] || g.side }}{{ g.from ? " · 从 " + g.from + " 中选取" : "" }}</span>
            <el-select
              :model-value="g.takePercent ? 'percent' : g.take"
              @change="n => setGroupTake(g, n)"
              :aria-label="g.id + ' 目标人数'"
              :disabled="!canWrite"
            >
              <el-option label="全体" value="all" /><el-option label="按符合条件人数比例" value="percent" /><el-option
                v-for="n in 9"
                :key="n"
                :value="n"
                :label="'最多 ' + n + ' 人'"
              />
            </el-select>
            <label v-if="g.takePercent !== undefined"
              >人数比例 %
              <el-input-number
                v-model="g.takePercent"
                :min="1"
                :max="100"
                :precision="0"
                :disabled="!canWrite"
                :aria-label="g.id + ' 人数比例'"
            /></label>
            <el-select v-model="g.order" :aria-label="g.id + ' 选取顺序'" :disabled="!canWrite">
              <el-option v-for="(label, key) in orders" :key="key" :value="key" :label="label" />
            </el-select>
          </div>
          <div v-for="(e, i) in draft.effects" :key="i" class="effect">
            <span>{{ effects[e.kind] || e.kind }} · {{ e.group }}</span>
            <label v-if="['damage', 'heal', 'shield'].includes(e.kind)"
              >攻击力 % <el-input-number v-model="e.pct" :min="0" :disabled="!canWrite" :aria-label="'效果 ' + (i + 1) + ' 倍率'"
            /></label>
            <label v-if="e.kind === 'damage'"
              >附加目标生命上限 %
              <el-input-number
                :model-value="(e.targetHP || 0) / 10"
                :min="0"
                :max="100"
                :precision="1"
                :disabled="!canWrite"
                :aria-label="'效果 ' + (i + 1) + ' 生命比例'"
                @update:model-value="n => (e.targetHP = Math.round((n || 0) * 10))"
              />
            </label>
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
            <label v-if="e.kind === 'status'"
              >触发概率 %
              <el-input-number
                :model-value="e.chance || 100"
                :min="1"
                :max="100"
                :precision="0"
                :disabled="!canWrite"
                :aria-label="'效果 ' + (i + 1) + ' 触发概率'"
                @update:model-value="n => (e.chance = n || 100)"
              />
            </label>
            <span v-if="e.status">{{ library.statuses.find(s => s.id === e.status)?.name }}</span>
          </div>
          <details @toggle="openRaw">
            <summary>完整技能配置</summary>
            <el-input v-model="raw" type="textarea" :rows="12" aria-label="完整技能 JSON" :disabled="!canWrite" />
            <el-button v-if="canWrite" @click="applyRaw">应用 JSON 到草稿</el-button>
          </details>
          <el-alert v-if="validation" :title="validation" type="error" :closable="false" />
        </div>
      </div>
    </template>
    <details v-if="slot || draft" class="preview-settings">
      <summary>预览设置</summary>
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
    </details>
    <el-alert v-if="error" :title="error" type="error" :closable="false" />
    <div v-if="slot || draft" class="rule-actions">
      <el-button :loading="simulating" :disabled="!!validation || checking || busy" @click="simulate">测试预览</el-button>
      <el-button :disabled="!!validation || checking || busy || simulating" @click="playReplay">进入互动预览</el-button>
      <el-button v-if="canWrite && dirty" :disabled="busy" @click="discard">撤销修改</el-button>
      <el-button
        v-if="canWrite && (draft || dirty)"
        type="primary"
        :disabled="!dirty || !!validation || checking"
        :loading="busy"
        @click="publish"
        >{{ slot ? "发布到当前技能" : "保存模板" }}</el-button
      >
    </div>
    <p v-if="previewStatus" role="status" data-testid="preview-result">{{ previewStatus }}</p>
    <SkillPassiveReport v-if="replay?.passives?.length && displayStats === replay.statistics" :passives="replay.passives" />
    <SkillDamageReport v-if="displayStats || replay?.statistics" :statistics="displayStats || replay!.statistics" />
    <el-dialog
      v-model="trainerOpen"
      title="技能互动预览"
      width="min(520px, 100%)"
      top="2dvh"
      append-to-body
      destroy-on-close
      @close="closeTrainer"
    >
      <iframe v-if="trainerURL" ref="trainerFrame" class="training-frame" title="技能训练场" :src="trainerURL" />
    </el-dialog>
  </section>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from "vue";
import { ElMessage } from "element-plus";
import NativeSkillFields from "./NativeSkillFields.vue";
import SkillDamageReport from "./SkillDamageReport.vue";
import SkillPassiveReport from "./SkillPassiveReport.vue";
import {
  checkSkill,
  previewSkill,
  publishSkill,
  publishNative,
  type TargetGroup,
  type NativeTuning,
  type NativePublication,
  restoreSkillRule,
  type Change,
  type Description,
  type Library,
  type Replay,
  type RuleDraft,
  type TrainingOptions,
  type RulePublication,
  type Slot,
  type Skill
} from "@/api/skills";
const props = defineProps<{
  library: Library;
  canWrite: boolean;
  slot?: Slot;
  skillIds?: number[];
  hero?: number;
  star?: number;
  drafts: Map<string, RuleDraft>;
}>();
const emit = defineEmits<{
  published: [bid: number, result: RulePublication];
  tuned: [result: NativePublication];
  restored: [bid: number, revision: number];
}>();
const NATIVE = "@native";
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

const templates = computed(() => props.library.skills.filter(s => !s.template && (!props.slot || s.kind === props.slot.kind)));
const selected = ref("");
const draft = ref<Skill>();
const nativeDraft = ref<NativeTuning>();
const savedNative = computed(() => props.slot && (props.library.native?.[props.slot.bid] ?? props.slot.native));
function setGroupTake(g: TargetGroup, n: number | "all" | "percent") {
  if (n === "percent") {
    g.take = "all";
    g.takePercent = g.takePercent || 50;
  } else {
    g.take = n;
    delete g.takePercent;
  }
}
const raw = ref("");
const replay = shallowRef<Replay>();
const simulating = ref(false);
const trainerOpen = ref(false),
  trainerURL = ref(""),
  trainerFrame = ref<HTMLIFrameElement>();
const displayStats = shallowRef<Replay["statistics"]>();
function closeTrainer() {
  closePreview();
  trainerURL.value = "";
  trainerOpen.value = false;
}
let previewRequest = 0;
const description = ref<Description>();
const busy = ref(false),
  checking = ref(false),
  error = ref(""),
  validation = ref(""),
  previewStatus = ref("");
const gameURL = ref(props.library.gameURL || sessionStorage.getItem("skill-h5-url") || "");
const targets = ref(6),
  seed = ref(17);
const bound = computed(() =>
  props.slot ? props.library.skills.find(s => s.id === props.library.bindings[props.slot!.bid]) : undefined
);
const original = computed(() => (props.slot ? bound.value : templates.value.find(s => s.id === selected.value)));
const dirty = computed(() =>
  selected.value === NATIVE
    ? !!bound.value || JSON.stringify(nativeDraft.value) !== JSON.stringify(savedNative.value)
    : !!draft.value && JSON.stringify(draft.value) !== JSON.stringify(original.value)
);
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
const copy = (s: Skill) => JSON.parse(JSON.stringify(s)) as Skill;
let epoch = 0,
  timer: ReturnType<typeof setTimeout>,
  closePreview = () => {};
function draftKey(id: string) {
  return props.slot ? "slot:" + props.slot.bid : "template:" + id;
}
function remember() {
  const key = draftKey(selected.value);
  if (dirty.value)
    props.drafts.set(key, {
      template: selected.value,
      skill: draft.value ? copy(draft.value) : undefined,
      tuning: nativeDraft.value && { ...nativeDraft.value }
    });
  else props.drafts.delete(key);
}
function choose(id: string, saved?: RuleDraft) {
  selected.value = saved?.template ?? id;
  const template = templates.value.find(s => s.id === selected.value);
  const existing = bound.value;
  const source = saved?.skill || (existing && (existing.template || existing.id) === selected.value ? existing : template);
  draft.value = selected.value === NATIVE || !source ? undefined : copy(source);
  const tuning = saved?.tuning || savedNative.value;
  nativeDraft.value = selected.value === NATIVE && tuning ? JSON.parse(JSON.stringify(tuning)) : undefined;
  raw.value = JSON.stringify(draft.value, null, 2) || "";
  description.value = source ? props.library.descriptions[source.id] : undefined;
  error.value = "";
  previewStatus.value = "";
  closePreview();
}
function selectTemplate(id: string) {
  if (!props.slot) remember();
  choose(id, props.slot ? undefined : props.drafts.get(draftKey(id)));
}
function discard() {
  const id = props.slot ? bound.value?.template || bound.value?.id || NATIVE : selected.value;
  props.drafts.delete(draftKey(selected.value));
  choose(id);
}
const initial = props.slot
  ? bound.value?.template || bound.value?.id || NATIVE
  : templates.value.find(s => s.id === "storm")?.id || templates.value[0]?.id || "";
choose(initial, props.drafts.get(draftKey(initial)));
function change(): Change {
  const templateBinding = Object.entries(props.library.bindings).find(([, v]) => v === selected.value);
  return {
    revision: props.library.revision,
    bid: props.slot?.bid ?? Number(templateBinding?.[0] || 0),
    template: props.slot ? selected.value : undefined,
    skill: copy(draft.value!),
    targets: targets.value,
    seed: seed.value
  };
}
watch(
  () => JSON.stringify([draft.value, selected.value, props.library.revision]),
  () => {
    const id = ++epoch;
    clearTimeout(timer);
    validation.value = "";
    checking.value = false;
    if (!draft.value) return;
    if (!dirty.value) {
      description.value = props.library.descriptions[draft.value.id];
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
  },
  { immediate: true }
);
async function publish() {
  if (busy.value || !dirty.value || checking.value || validation.value) return;
  busy.value = true;
  error.value = "";
  try {
    if (props.slot && selected.value === NATIVE && !bound.value && nativeDraft.value) {
      emit("tuned", await publishNative(props.slot.bid, props.library.revision, nativeDraft.value));
    } else if (props.slot && selected.value === NATIVE) {
      const result = await restoreSkillRule(props.slot.bid, props.library.revision);
      emit("restored", props.slot.bid, result.revision);
    } else {
      const q = change(),
        result = await publishSkill(q);
      emit("published", q.bid, result);
      draft.value = copy(result.skill);
      description.value = result.description;
    }
    props.drafts.delete(draftKey(selected.value));
    ElMessage.success(props.slot ? "当前技能已发布，新对局生效" : "技能模板已保存");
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
    if (value.id !== draft.value?.id || value.kind !== draft.value?.kind) throw Error("技能编号和类型须与当前技能一致");
    draft.value = value;
    error.value = "";
  } catch (e) {
    error.value = message(e);
  }
}
watch(
  () => JSON.stringify([draft.value, selected.value, props.library.revision, nativeDraft.value, targets.value, seed.value]),
  () => {
    previewRequest++;
    simulating.value = false;
    replay.value = undefined;
    displayStats.value = undefined;
    closeTrainer();
    previewStatus.value = "";
    closePreview();
  }
);
async function simulate() {
  const request = ++previewRequest;
  closePreview();
  error.value = "";
  simulating.value = true;
  try {
    const result = await previewSkill(
      !draft.value && props.slot
        ? {
            native: true,
            tuning: nativeDraft.value,
            revision: props.library.revision,
            bid: props.slot.bid,
            targets: targets.value,
            seed: seed.value
          }
        : change()
    );
    if (request !== previewRequest) return;
    replay.value = result;
    displayStats.value = result.statistics;
    previewStatus.value =
      "本次选中 " + result.targets.length + " 个目标" + (result.targets.length ? " · 站位 " + result.targets.join("、") : "");
  } catch (e) {
    if (request === previewRequest) error.value = message(e);
  } finally {
    if (request === previewRequest) simulating.value = false;
  }
}
async function playReplay() {
  error.value = "";
  closeTrainer();
  let popup: Window | null = null;
  try {
    const url = new URL(gameURL.value);
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password)
      throw Error("请输入正式 H5 的 HTTP 或 HTTPS 地址");
    const embedded =
      url.origin === location.origin || url.origin === new URL(props.library.frameOrigin || location.origin).origin;
    if (!embedded) {
      popup = window.open("about:blank", "_blank");
      if (!popup) throw Error("请允许打开 H5 预览窗口");
    }
    if (!replay.value) await simulate();
    const packet = replay.value;
    if (!packet) {
      popup?.close();
      return;
    }
    sessionStorage.setItem("skill-h5-url", url.href);
    const channel = Array.from(crypto.getRandomValues(new Uint32Array(4)), v => v.toString(16).padStart(8, "0")).join("");
    url.searchParams.set("skillpreview", "admin");
    url.hash = new URLSearchParams({ channel, admin: location.origin }).toString();
    const ids = props.skillIds?.length ? props.skillIds : [packet.sid];
    const roster = ids.map(id => {
      const slot = props.library.slots.find(s => s.bid === id);
      const rule = props.library.skills.find(s => s.id === props.library.bindings[id]);
      return {
        id,
        name: id === packet.sid ? packet.name : rule?.name || slot?.name || String(id),
        icon: props.library.presentation?.[id]?.icon || slot?.icon,
        passive: slot?.kind === "passive",
        description:
          props.library.presentation?.[id]?.description ||
          (rule ? props.library.descriptions[rule.id]?.text : props.library.nativeDescriptions?.[id]) ||
          slot?.description
      };
    });
    let active = true,
      sent = false;
    const listen = async (event: MessageEvent) => {
      const target = popup ?? trainerFrame.value?.contentWindow,
        m = event.data;
      if (!active || !target || event.source !== target || event.origin !== url.origin || m?.channel !== channel) return;
      if (m.type === "skill-preview:ready" && !sent) {
        sent = true;
        clearTimeout(wait);
        target.postMessage({ type: "skill-preview:play", channel, replay: packet, skills: roster }, url.origin);
      }
      if (m.type === "skill-preview:request" && ids.includes(m.bid)) {
        const training = m.training as TrainingOptions;
        try {
          const passiveDrafts = (training.passives ?? []).flatMap(bid => {
            const d =
              bid === props.slot?.bid ? { template: selected.value, skill: draft.value } : props.drafts.get("slot:" + bid);
            return d ? [{ bid, template: d.template, skill: d.template === NATIVE ? undefined : d.skill }] : [];
          });
          const common = {
            revision: props.library.revision,
            targets: Math.max(targets.value, training.targetCount),
            seed: seed.value,
            training: { ...training, hero: props.hero, star: props.star },
            passiveDrafts
          };
          let result: Replay;
          if (m.bid === packet.sid && draft.value) result = await previewSkill({ ...change(), ...common });
          else {
            const saved = m.bid === packet.sid ? undefined : props.drafts.get("slot:" + m.bid);
            const rule =
              m.bid === packet.sid || saved?.template === NATIVE
                ? undefined
                : saved?.skill || props.library.skills.find(sk => sk.id === props.library.bindings[m.bid]);
            result = rule
              ? await previewSkill({
                  ...common,
                  bid: m.bid,
                  skill: copy(rule),
                  template: saved?.template || rule.template || rule.id
                })
              : await previewSkill({
                  ...common,
                  bid: m.bid,
                  native: true,
                  tuning: m.bid === packet.sid ? nativeDraft.value : saved?.tuning
                });
          }
          if (active) target.postMessage({ type: "skill-preview:report", channel, id: m.id, replay: result }, url.origin);
        } catch (e) {
          if (active) target.postMessage({ type: "skill-preview:report", channel, id: m.id, error: message(e) }, url.origin);
        }
      }
      if (m.type === "skill-preview:error") {
        error.value = "H5 预览失败：" + m.reason;
        closeTrainer();
      }
      if (m.type === "skill-preview:done") {
        const stats: Replay["statistics"] = m.statistics || packet.statistics;
        const mismatch = stats.rows.find(row => m.hp?.[row.pos] !== row.after);
        if (mismatch) {
          error.value = mismatch.pos + " 号位的回放生命与战报不一致";
          return;
        }
        displayStats.value = stats;
        const dead = stats.rows.filter(row => row.before > 0 && row.after === 0).length;
        previewStatus.value =
          "本次伤害 " +
          stats.totalDamage.toLocaleString("zh-CN") +
          " · 实际扣血 " +
          (stats.totalHpLoss ?? stats.totalDamage).toLocaleString("zh-CN") +
          " · " +
          stats.damagedTargets +
          " 个目标掉血 · " +
          dead +
          " 个目标阵亡";
      }
    };
    const wait = setTimeout(() => {
      error.value = "H5 未能打开战场，请检查预览地址后重试。";
      closeTrainer();
    }, 90000);
    closePreview = () => {
      active = false;
      clearTimeout(wait);
      window.removeEventListener("message", listen);
      popup?.close();
      closePreview = () => {};
    };
    window.addEventListener("message", listen);
    if (popup) popup.location.replace(url.href);
    else {
      trainerURL.value = url.href;
      trainerOpen.value = true;
    }
  } catch (e) {
    popup?.close();
    error.value = message(e);
    closeTrainer();
  }
}

onBeforeUnmount(() => {
  remember();
  previewRequest++;
  epoch++;
  clearTimeout(timer);
  closePreview();
});
</script>
<style scoped>
.training-frame {
  display: block;
  width: 100%;
  height: min(79dvh, 820px);
  border: 0;
  background: #191511;
}
.rule-editor {
  min-width: 0;
  container-type: inline-size;
}
.rule-heading,
.rule-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.rule-heading h4,
.panel h4 {
  font-size: 15px;
  margin: 0 0 10px;
}
.rule-heading small,
.muted {
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.rule-heading small {
  margin-bottom: 10px;
}
.template-label {
  display: block;
  font-size: 14px;
  margin-bottom: 7px;
}
.template-select {
  max-width: 330px;
}
.rule-columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr);
  gap: 22px;
  margin-top: 20px;
}
.panel {
  min-width: 0;
}
.panel :deep(.el-form-item) {
  margin-bottom: 12px;
}
.rule-actions {
  border-top: 1px solid var(--el-border-color-lighter);
  padding: 12px 0 0;
  margin-top: 12px;
}
.rule-actions .el-button {
  margin-left: 0;
}
.muted {
  line-height: 1.6;
  margin: 9px 0;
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

@container (max-width: 660px) {
  .rule-columns {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
}
@media (max-width: 600px) {
  .group {
    gap: 8px;
  }
  .group .el-select {
    max-width: 100%;
  }
  .rule-actions .el-button {
    padding-inline: 10px;
  }
}
</style>
