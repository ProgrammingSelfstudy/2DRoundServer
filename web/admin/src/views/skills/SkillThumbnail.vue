<template>
  <span class="skill-thumbnail" :class="{ empty: index < 0 }" :style="style" aria-hidden="true">
    <el-icon v-if="index < 0"><Picture /></el-icon>
  </span>
</template>
<script setup lang="ts">
import { computed } from "vue";
import { Picture } from "@element-plus/icons-vue";
import heroes from "@/assets/skill-catalog/heroes.webp";
import skills from "@/assets/skill-catalog/skills.webp";
const props = defineProps<{ kind: "hero" | "skill"; index: number; columns: number; size: number }>();
const style = computed(() => {
  const { kind, index, columns, size } = props;
  const box = { width: size + "px", height: size + "px" };
  if (index < 0) return box;
  return {
    ...box,
    backgroundImage: `url("${kind === "hero" ? heroes : skills}")`,
    backgroundSize: `${columns * size}px auto`,
    backgroundPosition: `-${(index % columns) * size}px -${Math.floor(index / columns) * size}px`
  };
});
</script>
<style scoped>
.skill-thumbnail {
  display: inline-grid;
  place-items: center;
  flex: none;
  vertical-align: middle;
  background-repeat: no-repeat;
  border-radius: 5px;
}
.empty {
  color: var(--el-text-color-secondary);
  background-color: var(--el-fill-color);
}
</style>
