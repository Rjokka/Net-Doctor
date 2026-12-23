<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import type { EChartsType } from 'echarts/core'
import type { Sample } from '../types'

echarts.use([LineChart, GridComponent, TooltipComponent, LegendComponent, CanvasRenderer])

const props = defineProps<{
  downloadMulti?: Sample[]
  downloadSingle?: Sample[]
  upload?: Sample[]
}>()

const el = ref<HTMLDivElement | null>(null)
let chart: EChartsType | null = null
let observer: ResizeObserver | null = null

const hasData = computed(
  () =>
    (props.downloadMulti?.length ?? 0) > 0 ||
    (props.downloadSingle?.length ?? 0) > 0 ||
    (props.upload?.length ?? 0) > 0,
)

function render() {
  if (!el.value) return
  if (!chart) {
    chart = echarts.init(el.value)
  }
  const series: Record<string, unknown>[] = []
  const addSeries = (name: string, samples: Sample[] | undefined, color: string, area: boolean) => {
    if (!samples || samples.length === 0) return
    series.push({
      name,
      type: 'line',
      showSymbol: false,
      smooth: false,
      data: samples.map((s) => [s.t_ms, s.mbps]),
      lineStyle: { width: 2.2, color },
      itemStyle: { color },
      areaStyle: area ? { color, opacity: 0.1 } : undefined,
    })
  }
  addSeries('下载 · 多连接', props.downloadMulti, '#1e5b4f', true)
  addSeries('下载 · 单连接', props.downloadSingle, '#b9552d', false)
  addSeries('上传', props.upload, '#2b5f78', false)

  chart.setOption(
    {
      animationDuration: 350,
      grid: { left: 52, right: 18, top: 42, bottom: 42 },
      legend: {
        top: 4,
        left: 'center',
        icon: 'roundRect',
        itemWidth: 12,
        itemHeight: 4,
        textStyle: { color: '#4b5b55', fontSize: 12 },
      },
      tooltip: {
        trigger: 'axis',
        backgroundColor: '#1c2b27',
        borderColor: '#1c2b27',
        textStyle: { color: '#f5f2e9', fontSize: 12 },
        formatter: (params: unknown) => {
          const list = params as { axisValue: number; seriesName: string; value: number[]; color: string }[]
          if (!Array.isArray(list) || list.length === 0) return ''
          const head = `稳态时间 ${(list[0].value[0] / 1000).toFixed(2)} s`
          const rows = list
            .map(
              (p) =>
                `<div style="display:flex;gap:8px;justify-content:space-between;min-width:160px"><span><i style="display:inline-block;width:8px;height:8px;border-radius:50%;background:${p.color};margin-right:5px"></i>${p.seriesName}</span><b>${Number(p.value[1]).toFixed(2)} Mbps</b></div>`,
            )
            .join('')
          return `<div style="font-family:monospace;text-align:center">${head}</div>${rows}`
        },
      },
      xAxis: {
        type: 'value',
        name: 'ms',
        nameTextStyle: { color: '#7d8a84', fontSize: 11 },
        axisLine: { lineStyle: { color: '#d7d1c2' } },
        axisLabel: { color: '#7d8a84', fontSize: 11 },
        splitLine: { lineStyle: { color: '#ece8dc' } },
      },
      yAxis: {
        type: 'value',
        name: 'Mbps',
        nameTextStyle: { color: '#7d8a84', fontSize: 11 },
        axisLine: { show: false },
        axisLabel: { color: '#7d8a84', fontSize: 11 },
        splitLine: { lineStyle: { color: '#ece8dc' } },
      },
      series,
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

watch(() => [props.downloadMulti, props.downloadSingle, props.upload], render, { deep: true })

onBeforeUnmount(() => {
  observer?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<template>
  <div>
    <div v-show="hasData" ref="el" class="chart-box"></div>
    <div v-if="!hasData" class="empty-state" style="padding: 34px 10px">
      暂无速率采样点（未测速或测速被取消）。
    </div>
  </div>
</template>
