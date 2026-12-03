<template>
  <section v-if="reports.length" class="passive-report" aria-label="被动技能战报" data-testid="passive-report">
    <h4>被动技能战报</h4>
    <article v-for="{ passive, comparison } in reports" :key="passive.bid">
      <header>
        <h5>
          {{ passive.name }} <small>#{{ passive.bid }}</small>
        </h5>
        <span v-if="typeof passive.triggered === 'boolean'">{{ passive.triggered ? "本次已触发" : "本次未触发" }}</span>
      </header>
      <table v-if="comparison.changed.length">
        <caption>
          本次行动结束时的施法者属性
        </caption>
        <thead>
          <tr>
            <th scope="col">属性</th>
            <th scope="col">关闭被动</th>
            <th scope="col">启用被动</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="attribute in comparison.changed" :key="attribute.key">
            <th scope="row">{{ attribute.label }}</th>
            <td>{{ attribute.without }}</td>
            <td>
              <strong>{{ attribute.with }}</strong>
            </td>
          </tr>
        </tbody>
      </table>
      <p v-else-if="comparison.unchangedSummary" class="unchanged">{{ comparison.unchangedSummary }}</p>
      <div v-if="passive.triggered === false && !passive.checks?.length && passive.description" class="log-group">
        <h6>技能说明</h6>
        <p>{{ passive.description }}</p>
      </div>
      <template v-for="group in logGroups" :key="group.key">
        <div v-if="passive[group.key]?.length" class="log-group">
          <h6>{{ group.label }}</h6>
          <ul>
            <li v-for="(entry, index) in passive[group.key]" :key="index">
              {{ entry.event }}<span v-if="entry.pos"> · {{ entry.pos }} 号位</span> · {{ entry.detail }}
            </li>
          </ul>
        </div>
      </template>
    </article>
  </section>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { passiveComparison, type PassiveResult } from "@/domain/skillPassiveReport";
const props = defineProps<{ passives: PassiveResult[] }>();
const reports = computed(() => props.passives.map(passive => ({ passive, comparison: passiveComparison(passive) })));
const logGroups = [
  { key: "events", label: "触发事件" },
  { key: "checks", label: "条件判定记录" }
] as const;
</script>

<style scoped>
.passive-report {
  margin-top: 18px;
  font-size: 14px;
}
h4,
h5,
h6 {
  margin: 0;
}
h4 {
  font-size: 16px;
}
article {
  padding: 12px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}
header {
  display: flex;
  align-items: baseline;
  gap: 6px 16px;
  flex-wrap: wrap;
}
h5,
h6 {
  font-size: 14px;
}
small,
header span,
caption {
  color: var(--el-text-color-regular);
  font-weight: 400;
}
table {
  width: 100%;
  max-width: 520px;
  border-collapse: collapse;
  font-variant-numeric: tabular-nums;
}
caption {
  text-align: left;
  padding: 10px 0 6px;
}
th,
td {
  text-align: right;
  padding: 5px 8px;
}
th:first-child {
  text-align: left;
}
thead {
  background: var(--el-fill-color-light);
}
tbody th {
  font-weight: 400;
}
.log-group {
  margin-top: 12px;
}
.unchanged,
.log-group p {
  margin: 6px 0;
  color: var(--el-text-color-regular);
}
ul {
  margin: 5px 0 0;
  padding-left: 20px;
  overflow-wrap: anywhere;
}
</style>
