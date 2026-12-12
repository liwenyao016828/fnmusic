<template>
  <!-- 极简柱状图：不引图表库（本项目零前端图表依赖），纯 div 高度百分比。
       柱高按 value 归一化到最大值，最小 3% 保证「有数据但很小」也看得见。 -->
  <div class="flex items-end gap-1" :style="{ height: `${height}px` }">
    <div v-for="(bar, i) in bars" :key="bar.key ?? i" class="flex-1 rounded-t-[3px] transition-[height]"
      :class="bar.color || 'bg-[var(--ys-accent)]'" :style="{ height: `${bar.pct}%` }" :title="bar.title" />
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  items: { type: Array, default: () => [] },
  height: { type: Number, default: 96 },
})

const max = computed(() => Math.max(1, ...props.items.map((item) => Number(item.value) || 0)))
const bars = computed(() => props.items.map((item) => ({
  ...item,
  pct: Math.max(3, Math.round(((Number(item.value) || 0) / max.value) * 100)),
})))
</script>