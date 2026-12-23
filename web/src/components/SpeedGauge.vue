<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { GaugeChart } from 'echarts/charts'
import { TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import type { EChartsType } from 'echarts/core'

echarts.use([GaugeChart, TooltipComponent, CanvasRenderer])

const props = defineProps<{
  value: number
  label: string
  color?: string
  max?: number
}>()

const el = ref<HTMLDivElement | null>(null)
let chart: EChartsType | null = null
let observer: ResizeObserver | null = null

const niceMax = computed(() => {
  if (props.max && props.max > 0) return props.max
  const v = Math.max(1, props.value || 0)
  const exp = Math.pow(10, Math.floor(Math.log10(v)))
  const candidates = [1, 2, 5, 10].map((n) => n * exp)
  const found = candidates.find((c) => c >= v * 1.15)
  return found ?? 10 * exp
})

function render() {
  if (!el.value) return
  if (!chart) chart = echarts.init(el.value)
  const color = props.color || '#1e5b4f'
  chart.setOption(
    {
      series: [
        {
          type: 'gauge',
          startAngle: 210,
          endAngle: -30,
          min: 0,
          max: niceMax.value,
          splitNumber: 4,
          radius: '96%',
          center: ['50%', '62%'],
          progress: { show: true, width: 10, itemStyle: { color } },
          axisLine: { lineStyle: { width: 10, color: [[1, '#e8e2d4']] } },
          pointer: { show: false },
          axisTick: { show: false },
          splitLine: { show: false },
          axisLabel: {
            distance: 14,
            color: '#7d8a84',
            fontSize: 10,
            formatter: (v: number) => (v >= 1000 ? `${(v / 1000).toFixed(1)}k` : `${Math.round(v)}`),
          },
          title: { offsetCenter: [0, '34%'], color: '#4b5b55', fontSize: 12 },
          detail: {
            valueAnimation: true,
            offsetCenter: [0, '-2%'],
            fontSize: 26,
            fontWeight: 700,
            color: '#1c2b27',
            fontFamily: 'IBM Plex Mono, SFMono-Regular, Consolas, monospace',
            formatter: (v: number) => `${v.toFixed(2)}`,
          },
          data: [{ value: Number((props.value || 0).toFixed(2)), name: `${props.label} (Mbps)` }],
        },
      ],
    },
    true,
  )
}

onMounted(() => {
  render()
  if (el.value && typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(() => chart?.resize())
    observer.observe(el.value)
  }
})

watch(() => [props.value, props.label, props.max], render)

onBeforeUnmount(() => {
  observer?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<template>
  <div ref="el" class="gauge-box"></div>
</template>
