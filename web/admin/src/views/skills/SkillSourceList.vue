<template>
  <section aria-label="其他技能来源" v-loading="loading">
    <el-button link :icon="ArrowLeft" @click="emit('back')">返回英雄列表</el-button>
    <h2>其他技能来源</h2>
    <div class="source-filters">
      <el-input v-model="query" clearable :prefix-icon="Search" placeholder="搜索技能名称或编号" aria-label="搜索其他来源技能" />
      <el-select v-model="source" aria-label="技能来源">
        <el-option label="全部来源" value="" />
        <el-option v-for="option in sources" :key="option" :value="option" :label="option" />
      </el-select>
      <span v-if="!loading && !error" role="status">{{ filtered.length }} 条技能记录</span>
    </div>
    <template v-if="error">
      <el-alert type="error" :title="error" :closable="false" />
      <el-button @click="load">重新加载</el-button>
    </template>
    <template v-else-if="!loading">
      <div v-if="filtered.length" class="source-table">
        <table>
          <thead>
            <tr>
              <th>来源</th>
              <th>技能 / 编号</th>
              <th>使用条件</th>
              <th>效果说明</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, index) in pageRows" :key="index">
              <td>{{ row.source }}</td>
              <td>
                {{ row.name }}<small>{{ row.bid }}</small>
              </td>
              <td>{{ row.requirement || "—" }}</td>
              <td>{{ row.description || "—" }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <el-empty v-else description="没有匹配的技能" />
      <el-pagination
        v-if="filtered.length > size"
        v-model:current-page="page"
        :page-size="size"
        :total="filtered.length"
        layout="prev, pager, next"
        :pager-count="5"
      />
    </template>
  </section>
</template>
<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { ArrowLeft, Search } from "@element-plus/icons-vue";
import { getSkillSources, type SkillSource } from "@/api/skillSources";

const emit = defineEmits<{ back: [] }>();
const items = ref<SkillSource[]>([]);
const loading = ref(false),
  error = ref("");
const source = ref(""),
  query = ref(""),
  page = ref(1);
const size = 15;
const sources = computed(() => [...new Set(items.value.map(row => row.source))]);
const filtered = computed(() => {
  const text = query.value.trim().toLowerCase();
  return items.value.filter(
    row =>
      (!source.value || row.source === source.value) && (row.name.toLowerCase().includes(text) || String(row.bid).includes(text))
  );
});
const pageRows = computed(() => filtered.value.slice((page.value - 1) * size, page.value * size));
watch([source, query], () => {
  page.value = 1;
});
async function load() {
  loading.value = true;
  error.value = "";
  try {
    items.value = (await getSkillSources()).items;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "无法加载技能来源";
  } finally {
    loading.value = false;
  }
}
onMounted(load);
</script>
<style scoped>
h2 {
  font-size: 20px;
  margin: 16px 0;
}
.source-filters {
  display: flex;
  gap: 10px;
  align-items: center;
  flex-wrap: wrap;
  margin-bottom: 14px;
}
.source-filters .el-input {
  width: min(260px, 100%);
}
.source-filters .el-select {
  width: 145px;
}
.source-filters span,
small {
  color: var(--el-text-color-regular);
  font-size: 13px;
}
.source-filters span {
  margin-left: auto;
}
.source-table {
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
  padding: 10px 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  vertical-align: top;
}
th {
  font-weight: 500;
  background: var(--el-fill-color-light);
  white-space: nowrap;
}
td:first-child {
  white-space: nowrap;
}
td:last-child {
  min-width: 18em;
  white-space: pre-line;
}
small {
  display: block;
  margin-top: 3px;
}
.el-pagination,
.el-alert + .el-button {
  margin-top: 12px;
}
</style>
