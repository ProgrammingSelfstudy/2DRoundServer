<template>
  <div class="management-page skill-editor" v-loading="loading">
    <div class="page-toolbar">
      <h1>技能配置</h1>
      <span v-if="library" class="muted">版本 {{ library.revision }}</span>
      <el-button class="reload" :disabled="loading" @click="load">重新载入</el-button>
    </div>
    <el-alert v-if="error" type="error" :title="error" :closable="false" />
    <HeroSkills v-if="library" :key="generation" :library="library" :can-write="canWrite" @published="updatePresentation">
      <template #templates><el-button @click="openTemplates">管理技能模板</el-button></template>
      <template #rule="{ slot, skillIds, hero, star }">
        <RuleEditor
          :key="slot.bid"
          :library="library"
          :can-write="canWrite"
          :slot="slot"
          :skill-ids="skillIds"
          :hero="hero"
          :star="star"
          :drafts="drafts"
          @published="updateRule"
          @restored="restoreBinding"
          @tuned="updateNative"
        />
      </template>
    </HeroSkills>
    <el-drawer
      v-if="library"
      v-model="templatesOpen"
      title="技能模板库"
      size="min(760px, 100%)"
      destroy-on-close
      @closed="closeTemplates"
    >
      <RuleEditor :key="generation" :library="library" :can-write="canWrite" :drafts="drafts" @published="updateRule" />
    </el-drawer>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useAuthStore } from "@/stores/modules/auth";
import { useGlobalStore } from "@/stores/modules/global";
import {
  getLibrary,
  type Library,
  type NativePublication,
  type RuleDraft,
  type RulePublication,
  type SkillPresentation
} from "@/api/skills";
import HeroSkills from "./HeroSkills.vue";
import RuleEditor from "./RuleEditor.vue";
const auth = useAuthStore(),
  layout = useGlobalStore(),
  route = useRoute(),
  router = useRouter();
const canWrite = computed(() => auth.hasPermission("write"));
const library = ref<Library>(),
  loading = ref(false),
  error = ref(""),
  generation = ref(0);
const templatesOpen = ref(route.query.view === "rules" && !route.query.hero);
const drafts = shallowRef(new Map<string, RuleDraft>());
function openTemplates() {
  templatesOpen.value = true;
}
function closeTemplates() {
  if (route.query.view === "rules") void router.replace({ query: { ...route.query, view: undefined } });
}
async function load() {
  loading.value = true;
  error.value = "";
  try {
    const result = await getLibrary();
    drafts.value = new Map();
    library.value = result;
    generation.value++;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
  }
}
function updateRule(bid: number, result: RulePublication) {
  const lib = library.value!;
  const i = lib.skills.findIndex(skill => skill.id === result.skill.id);
  if (i < 0) lib.skills.push(result.skill);
  else lib.skills[i] = result.skill;
  if (bid) lib.bindings[bid] = result.skill.id;
  lib.descriptions[result.skill.id] = result.description;
  lib.revision = result.revision;
}
function updateNative(result: NativePublication) {
  Object.assign(library.value!, result);
}
function restoreBinding(bid: number, revision: number) {
  delete library.value!.bindings[bid];
  library.value!.revision = revision;
}
function updatePresentation(bid: number, display: SkillPresentation, revision: number) {
  const lib = library.value!;
  const map = (lib.presentation ||= {});
  if (display.icon || display.description) map[bid] = display;
  else delete map[bid];
  lib.revision = revision;
}
onMounted(() => {
  if (window.matchMedia("(max-width: 600px)").matches) layout.setGlobalState("isCollapse", true);
  void load();
});
</script>
<style scoped>
.page-toolbar {
  justify-content: flex-start;
}
.muted {
  font-size: 13px;
  color: var(--el-text-color-regular);
}
.reload {
  margin-left: auto;
}
@media (max-width: 600px) {
  :global(.el-container.layout:has(.skill-editor)) {
    min-width: 0;
  }
  :global(.layout:has(.skill-editor) .tool-bar-ri .username) {
    display: none;
  }
  .skill-editor {
    padding: 12px;
  }
  .page-toolbar {
    gap: 8px;
  }
}
</style>
