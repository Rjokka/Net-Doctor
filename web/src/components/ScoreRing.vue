<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ score: number }>()

const radius = 64
const circumference = 2 * Math.PI * radius
const clamped = computed(() => Math.max(0, Math.min(100, props.score || 0)))
const dashOffset = computed(() => circumference * (1 - clamped.value / 100))
const color = computed(() => {
  if (clamped.value >= 75) return '#1e5b4f'
  if (clamped.value >= 60) return '#b9552d'
  return '#a83226'
})
</script>

<template>
  <div class="score-ring" :aria-label="`总分 ${clamped} 分`">
    <svg width="156" height="156" viewBox="0 0 156 156">
      <circle cx="78" cy="78" :r="radius" fill="none" stroke="#e8e2d4" stroke-width="10" />
      <circle
        cx="78"
        cy="78"
        :r="radius"
        fill="none"
        :stroke="color"
        stroke-width="10"
        stroke-linecap="round"
        :stroke-dasharray="circumference"
        :stroke-dashoffset="dashOffset"
        style="transition: stroke-dashoffset 0.6s ease"
      />
    </svg>
    <div class="score-ring-center">
      <span class="score-num" :style="{ color }">{{ clamped }}</span>
      <span class="score-unit">/ 100</span>
    </div>
  </div>
</template>
