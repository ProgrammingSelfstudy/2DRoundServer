<template>
  <el-dialog
    :model-value="true"
    :title="'编辑「' + name + '」'"
    width="min(600px, calc(100vw - 24px))"
    top="6vh"
    :close-on-click-modal="false"
    :close-on-press-escape="!saving"
    :show-close="!saving"
    @close="emit('close')"
  >
    <div class="field-heading"><h3>技能图标</h3></div>
    <div class="icon-preview">
      <SkillThumbnail kind="skill" :index="iconIndex" :columns="library.art.columns" :size="48" />
      <span>{{ iconIndex < 0 ? "原素材缺少图标" : "图标 " + icon }}</span>
      <el-button size="small" :disabled="saving" :aria-expanded="picking" @click="picking = !picking">{{
        picking ? "收起图标库" : "更换图标"
      }}</el-button>
      <el-button v-if="icon !== slot.icon" link :disabled="saving" @click="choose(slot.icon)">使用默认图标</el-button>
    </div>
    <section v-if="picking" class="picker" aria-label="技能图标库">
      <el-input v-model="search" :prefix-icon="Search" clearable placeholder="按技能名或图标编号搜索" aria-label="搜索技能图标" />
      <div v-if="options.length" class="choices">
        <button
          v-for="item in options"
          :key="item.id"
          type="button"
          :title="item.label"
          :aria-label="'选择图标 ' + item.label"
          :aria-pressed="item.id === icon"
          @click="choose(item.id)"
        >
          <SkillThumbnail kind="skill" :index="item.index" :columns="library.art.columns" :size="36" />
          <small>{{ item.id }}</small>
        </button>
      </div>
      <p v-else class="no-match">没有匹配的图标</p>
      <el-pagination
        v-if="filtered.length > pageSize"
        v-model:current-page="page"
        small
        :page-size="pageSize"
        :total="filtered.length"
        :pager-count="5"
        layout="prev, pager, next"
      />
    </section>
    <div class="field-heading description-heading">
      <label for="hero-skill-description">技能描述</label>
      <el-button v-if="description !== defaultDescription" link :disabled="saving" @click="description = defaultDescription"
        >使用默认描述</el-button
      >
    </div>
    <el-input
      id="hero-skill-description"
      v-model="description"
      type="textarea"
      :autosize="{ minRows: 4, maxRows: 8 }"
      :disabled="saving"
      placeholder="输入技能描述，留空使用默认描述"
    />
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon class="error" />
    <template #footer>
      <el-button :disabled="saving" @click="emit('close')">取消</el-button>
      <el-button type="primary" :loading="saving" :disabled="!changed" @click="publish">发布修改</el-button>
    </template>
  </el-dialog>
</template>
<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import { Search } from "@element-plus/icons-vue";
import { publishPresentation, type Library, type SkillPresentation, type Slot } from "@/api/skills";
import SkillThumbnail from "./SkillThumbnail.vue";

const props = defineProps<{ library: Library; slot: Slot; name: string; defaultDescription: string }>();
const emit = defineEmits<{ close: []; published: [bid: number, display: SkillPresentation, revision: number] }>();
const revision = props.library.revision;
const original = props.library.presentation?.[props.slot.bid] || {};
const icon = ref(original.icon || props.slot.icon);
const description = ref(original.description ?? props.defaultDescription);
const picking = ref(false),
  search = ref(""),
  page = ref(1),
  saving = ref(false),
  error = ref("");
const pageSize = 24;
const iconIndex = computed(() => props.library.art.icons.indexOf(icon.value));
const selection = computed(() => ({
  icon: icon.value === props.slot.icon ? "" : icon.value,
  description: description.value.trim() === props.defaultDescription.trim() ? "" : description.value.trim()
}));
const changed = computed(
  () => selection.value.icon !== (original.icon || "") || selection.value.description !== (original.description || "")
);

const catalog = computed(() => {
  const names = new Map<string, Set<string>>();
  const rules = new Map(props.library.skills.map(rule => [rule.id, rule.name]));
  for (const slot of props.library.slots) {
    for (const [id, name] of [
      [slot.icon, slot.name],
      [props.library.presentation?.[slot.bid]?.icon || slot.icon, rules.get(props.library.bindings[slot.bid]) || slot.name]
    ]) {
      if (!names.has(id)) names.set(id, new Set());
      names.get(id)!.add(name);
    }
  }
  return props.library.art.icons.map((id, index) => ({ id, index, label: [id, ...(names.get(id) || [])].join(" · ") }));
});
const filtered = computed(() => {
  const needle = search.value.trim().toLowerCase();
  return catalog.value.filter(item => item.label.toLowerCase().includes(needle));
});
const options = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize));
watch(search, () => {
  page.value = 1;
});
function choose(id: string) {
  icon.value = id;
  picking.value = false;
}
async function publish() {
  if (!changed.value || saving.value) return;
  error.value = "";
  saving.value = true;
  try {
    const result = await publishPresentation(props.slot.bid, revision, selection.value);
    emit("published", props.slot.bid, result.presentation, result.revision);
    ElMessage.success("技能图标和描述已发布");
  } catch (e) {
    error.value = e instanceof Error ? e.message : "发布失败，请重试";
  } finally {
    saving.value = false;
  }
}
</script>
<style scoped>
.field-heading,
.icon-preview {
  display: flex;
  align-items: center;
  gap: 10px;
}
.field-heading {
  justify-content: space-between;
  margin-bottom: 8px;
}
.field-heading h3,
.field-heading label {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}
.icon-preview {
  flex-wrap: wrap;
}
.icon-preview span,
.no-match {
  color: var(--el-text-color-regular);
}
.description-heading {
  margin-top: 22px;
}
.picker {
  margin-top: 12px;
  padding: 12px;
  border: 1px solid var(--el-border-color);
  border-radius: 5px;
}
.choices {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(53px, 1fr));
  max-height: min(36vh, 300px);
  overflow-y: auto;
  gap: 4px;
  margin: 10px 0;
}
.choices button {
  display: grid;
  justify-items: center;
  gap: 3px;
  padding: 4px 1px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: var(--el-text-color-regular);
  cursor: pointer;
}
.choices small {
  font-size: 11px;
}
.choices button:is(:hover, [aria-pressed="true"]) {
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary);
}
.choices button:focus-visible {
  outline: 2px solid var(--el-color-primary);
}
.error {
  margin-top: 12px;
}
</style>
