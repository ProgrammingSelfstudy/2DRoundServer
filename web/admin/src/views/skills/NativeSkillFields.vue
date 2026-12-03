<template>
  <el-form class="native-fields" label-position="top" :disabled="disabled" aria-label="原有技能主效果">
    <el-form-item :label="slot.side === 1 ? '敌方目标人数' : '友方目标人数'">
      <el-select :model-value="value.mode" aria-label="目标人数模式" @change="setMode">
        <el-option label="全体" value="all" />
        <el-option label="固定人数" value="count" />
        <el-option label="按存活人数比例" value="percent" />
      </el-select>
    </el-form-item>
    <el-form-item v-if="value.mode === 'count'" label="每次最多命中">
      <el-input-number
        v-model="value.count"
        :min="1"
        :max="9"
        :precision="0"
        aria-label="每次最多命中"
        @change="clearChase"
      /><span>人</span>
    </el-form-item>
    <el-form-item v-if="value.mode === 'percent'" label="存活目标比例">
      <el-input-number v-model="value.percent" :min="1" :max="100" :precision="0" aria-label="存活目标比例" /><span>%</span>
      <small>人数向上取整，5 人存活时命中 {{ Math.ceil((5 * value.percent) / 100) }} 人。</small>
    </el-form-item>
    <el-form-item label="选取顺序">
      <el-select v-model="value.order" aria-label="选取顺序">
        <el-option v-for="(label, key) in orders" :key="key" :value="key" :label="label" />
      </el-select>
    </el-form-item>
    <template v-if="slot.side === 1">
      <el-form-item :label="slot.splitDamage ? '分摊前总伤害 · 自身攻击力' : '基础伤害 · 自身攻击力'">
        <el-input-number v-model="value.damage" :min="0" :max="10000" :precision="0" aria-label="基础伤害倍率" /><span>%</span>
      </el-form-item>
      <el-form-item label="额外伤害 · 目标最大生命值">
        <el-input-number v-model="value.targetHP" :min="0" :max="100" :precision="0" aria-label="目标生命伤害比例" /><span
          >%</span
        >
      </el-form-item>
    </template>
    <el-form-item v-else label="基础治疗 · 自身攻击力">
      <el-input-number v-model="value.heal" :min="0" :max="10000" :precision="0" aria-label="基础治疗倍率" /><span>%</span>
    </el-form-item>
    <small v-if="slot.overflowShield">溢出治疗转为等量护盾，持续 2 回合。</small>
    <template v-if="value.statusChance">
      <el-form-item v-for="(_, id) in value.statusChance" :key="id" :label="(slot.statusNames?.[id] || id) + ' · 附加概率'">
        <el-input-number
          v-model="value.statusChance[id]"
          :min="0"
          :max="100"
          :precision="0"
          :aria-label="(slot.statusNames?.[id] || id) + '附加概率'"
        /><span>%</span>
      </el-form-item>
    </template>
    <template v-if="slot.native?.cap">
      <el-form-item v-if="slot.native?.cost" label="每次施放消耗 · 自身最大生命值">
        <el-input-number v-model="value.cost" :min="0" :max="100" :precision="0" aria-label="施放耗血比例" /><span>%</span>
      </el-form-item>
      <el-form-item label="单次伤害上限 · 自身攻击力">
        <el-input-number v-model="value.cap" :min="0" :max="100" :precision="0" aria-label="伤害上限倍数" /><span>倍</span>
        <small v-if="!value.cap">0 表示不设上限。</small>
      </el-form-item>
    </template>
    <el-form-item v-if="slot.side === 1 && value.mode === 'count' && value.count === 1" label="击杀当前目标后">
      <el-switch v-model="value.chase" active-text="继续追击" aria-label="击杀后继续追击" />
    </el-form-item>
  </el-form>
</template>
<script setup lang="ts">
import type { NativeTuning, Slot } from "@/api/skills";
defineProps<{ slot: Slot; disabled: boolean }>();
const value = defineModel<NativeTuning>({ required: true });
const orders = {
  front: "前排优先",
  random: "随机",
  max_atk: "攻击最高优先",
  min_hp: "生命比例最低优先",
  rear: "后排优先",
  front_middle: "仅前中排，前排优先"
};
function clearChase() {
  if (value.value.mode !== "count" || value.value.count !== 1) value.value.chase = false;
}
function setMode(mode: NativeTuning["mode"]) {
  const n = value.value;
  n.mode = mode;
  n.count = mode === "count" ? n.count || 1 : 0;
  n.percent = mode === "percent" ? n.percent || 50 : 0;
  clearChase();
}
</script>
<style scoped>
.native-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(205px, 100%), 1fr));
  gap: 4px 20px;
  max-width: 840px;
  margin-top: 18px;
}
.native-fields :deep(.el-form-item) {
  margin-bottom: 10px;
}
.native-fields span {
  margin-left: 6px;
}
.native-fields small {
  flex-basis: 100%;
  line-height: 1.6;
  margin-top: 5px;
  color: var(--el-text-color-regular);
}
</style>
