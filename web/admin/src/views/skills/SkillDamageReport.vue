<template>
  <section class="damage-report" aria-label="伤害统计">
    <header>
      <h4>伤害统计</h4>
      <span
        >技能伤害 <strong>{{ number.format(statistics.totalDamage) }}</strong></span
      >
      <span>实际扣血 {{ number.format(statistics.totalHpLoss ?? statistics.totalDamage) }}</span>
      <span>{{ statistics.damagedTargets }} 个目标受伤</span>
      <span v-if="statistics.totalHealing">总治疗 {{ number.format(statistics.totalHealing) }}</span>
    </header>
    <table v-if="statistics.rows.length">
      <thead>
        <tr>
          <th scope="col">目标</th>
          <th scope="col">技能伤害</th>
          <th scope="col">生命变化</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in statistics.rows" :key="row.pos" :data-position="row.pos">
          <th scope="row">
            <b>{{ row.pos }} 号位</b><small>{{ row.name }}</small>
          </th>
          <td>
            <b>{{ number.format(row.damage) }}</b>
            <small v-if="row.hpCost">消耗生命 {{ number.format(row.hpCost) }}</small>
            <small v-else-if="row.damageHits">{{ row.damageHits }} 段伤害</small>
            <small v-else-if="!row.selected">未选中</small>
            <small v-else-if="!row.healing && !row.misses">已选中</small>
            <small v-if="row.misses">{{ row.misses }} 次未命中</small>
            <small v-if="row.healing">治疗 +{{ number.format(row.healing) }}</small>
          </td>
          <td>
            <small v-if="row.after === 0" class="defeated">已阵亡</small
            ><span class="hp-values">{{ number.format(row.before) }} → {{ number.format(row.after) }}</span>
            <small v-if="row.hpLoss">实际扣血 {{ number.format(row.hpLoss) }}</small>
            <progress :value="row.after" :max="row.maxHP" :aria-label="row.pos + ' 号位剩余生命'" />
          </td>
        </tr>
      </tbody>
    </table>
    <p v-else>本次没有目标受到技能效果。</p>
  </section>
</template>
<script setup lang="ts">
import type { Replay } from "@/api/skills";
defineProps<{ statistics: Replay["statistics"] }>();
const number = new Intl.NumberFormat("zh-CN");
</script>
<style scoped>
.damage-report {
  margin-top: 18px;
  font-size: 14px;
  font-variant-numeric: tabular-nums;
}
header {
  display: flex;
  gap: 6px 16px;
  align-items: baseline;
  flex-wrap: wrap;
}
h4 {
  margin: 0;
  font-size: 16px;
}
header span,
small {
  color: var(--el-text-color-regular);
}
header strong {
  color: var(--el-text-color-primary);
}
table {
  margin-top: 10px;
  width: 100%;
  max-width: 740px;
  border-collapse: collapse;
}
th,
td {
  text-align: left;
  padding: 9px 6px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  vertical-align: top;
}
thead th {
  color: var(--el-text-color-regular);
  font-weight: 500;
  background: var(--el-fill-color-light);
}
tbody th {
  font-weight: 400;
}
small {
  display: block;
  font-size: 12px;
  margin-top: 2px;
}
.defeated {
  color: var(--el-color-danger-dark-2);
  font-weight: 600;
}
.hp-values {
  white-space: nowrap;
}
progress {
  display: block;
  margin-top: 6px;
  width: min(100%, 130px);
  height: 5px;
  border: 0;
  border-radius: 3px;
  overflow: hidden;
  background: var(--el-fill-color-dark);
  accent-color: var(--el-color-primary);
  appearance: none;
}
progress::-webkit-progress-bar {
  background: var(--el-fill-color-dark);
}
progress::-webkit-progress-value {
  background: var(--el-color-primary);
}
progress::-moz-progress-bar {
  background: var(--el-color-primary);
}
</style>
