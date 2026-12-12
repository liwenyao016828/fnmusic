<template>
  <!-- 极简走势条：不引图表库（本项目零前端图表依赖），纯 div 高度百分比。
       每个点是一天的成功率（0-100），按 100 归一化；最低 8% 保证「几乎没成功」
       的那天也看得见，而不是缩成一条线。 -->
  <div class="flex items-end gap-[2px]" :style="{ height: `${height}px`, width: `${width}px` }" :title="summary">
    <div v-for="(bar, i) in bars" :key="bar.key ?? i" class="flex-1 rounded-[1px] transition-[height]"
      :class="bar.color || 'bg-[var(--ys-accent)]'" :style="{ height: `${bar.pct}%` }" :title="bar.title" />
  </div>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  points: { type: Array, default: () => [] },
  height: { type: Number, default: 16 },
  width: { type: Number, default: 56 },
})

const bars = computed(() => props.points.map((point) => {
  const value = Math.max(0, Math.min(100, Number(point.value) || 0))
  return { ...point, pct: Math.max(8, Math.round(value)) }
}))

const summary = computed(() => bars.value.map((bar) => bar.title).filter(Boolean).join('\n'))
</script>
