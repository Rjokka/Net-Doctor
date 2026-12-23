<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { compareReports, deleteReport, getHistory } from '../api'
import type { Comparison, HistorySummary } from '../types'

const items = ref<HistorySummary[]>([])
const loading = ref(true)
const errorMsg = ref('')
const selected = ref<string[]>([])
const comparison = ref<Comparison | null>(null)
const compareError = ref('')
const comparing = ref(false)

const ruleLabels: Record<string, string> = {
  wifi_weak: 'Wi-Fi 信号弱/协商速率低',
  wired_100m: '有线百兆瓶颈',
  dns_slow: 'DNS 慢/超时',
  proxy_vpn: '使用代理/VPN',
  bufferbloat: 'Bufferbloat',
  packet_loss_local: '本地链路丢包',
  packet_loss_isp: '运营商方向丢包',
  single_vs_multi: '单连接 vs 多连接差异',
  public_latency_high: '公网延迟高',
  high_connections: '连接数异常偏高',
  speed_failed: '测速失败',
}

function ruleLabel(id: string): string {
  return ruleLabels[id] || id
}

function formatTime(t: string): string {
  const d = new Date(t)
  if (Number.isNaN(d.getTime())) return t
  return d.toLocaleString('zh-CN', { hour12: false })
}

function scoreColor(score: number): string {
  if (score >= 75) return 'var(--ok)'
  if (score >= 60) return 'var(--warn)'
  return 'var(--crit)'
}

function toggleSelect(id: string) {
  if (selected.value.includes(id)) {
    selected.value = selected.value.filter((x) => x !== id)
    comparison.value = null
    return
  }
  if (selected.value.length >= 2) return
  selected.value = [...selected.value, id]
  comparison.value = null
}

const canCompare = computed(() => selected.value.length === 2)

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await getHistory()
    items.value = res.items
    selected.value = selected.value.filter((id) => res.items.some((it) => it.id === id))
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : '加载历史失败'
  } finally {
    loading.value = false
  }
}

async function runCompare() {
  if (selected.value.length !== 2) return
  comparing.value = true
  compareError.value = ''
  comparison.value = null
  try {
    // 按开始时间从早到晚排列
    const ordered = [...selected.value].sort((a, b) => {
      const ia = items.value.find((x) => x.id === a)
      const ib = items.value.find((x) => x.id === b)
      return (ia?.started_at || '').localeCompare(ib?.started_at || '')
    })
    comparison.value = await compareReports(ordered[0], ordered[1])
  } catch (e) {
    compareError.value = e instanceof Error ? e.message : '对比失败'
  } finally {
    comparing.value = false
  }
}

async function remove(id: string) {
  if (!window.confirm('确定删除这条历史报告吗？删除后不可恢复。')) return
  try {
    await deleteReport(id)
    selected.value = selected.value.filter((x) => x !== id)
    if (comparison.value && (comparison.value.from_id === id || comparison.value.to_id === id)) {
      comparison.value = null
    }
    await load()
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : '删除失败'
  }
}

function deltaClass(v: number, invert = false): string {
  if (v === 0) return ''
  const positive = invert ? v < 0 : v > 0
  return positive ? 'delta-up' : 'delta-down'
}

onMounted(load)
</script>

<template>
  <div class="fade-up page">
    <div class="page-head centered">
      <div>
        <div class="eyebrow">HISTORY</div>
        <h1>历史记录</h1>
        <p>所有报告仅保存在本机；勾选两条记录可对比分数、速率与结论变化。</p>
      </div>
      <div class="history-actions centered-actions">
        <button class="btn btn-ghost btn-sm" :disabled="loading" @click="load">刷新</button>
        <button class="btn btn-primary btn-sm" :disabled="!canCompare || comparing" @click="runCompare">
          {{ comparing ? '对比中…' : canCompare ? '对比所选两次体检' : '请勾选两条记录' }}
        </button>
      </div>
    </div>

    <div class="notice-banner" role="note">
      <span class="mark" aria-hidden="true">!</span>
      <div>历史报告保存在本地用户目录，无云端上传；默认查看与导出均脱敏 MAC 与公网 IP。</div>
    </div>

    <div v-if="errorMsg" class="error-box" role="alert">
      <b>加载或删除失败：</b>{{ errorMsg }}
      <div class="box-hint">请确认本地服务仍在运行后点击「刷新」重试。</div>
    </div>
    <div v-if="compareError" class="error-box" role="alert">
      <b>对比失败：</b>{{ compareError }}
      <div class="box-hint">请确认两条报告仍然存在，或重新选择后再试。</div>
    </div>

    <section v-if="comparison" class="card compare-panel section-gap-sm">
      <div class="card-title">
        <h2>对比结果</h2>
        <span class="hint mono">{{ comparison.from_id }} → {{ comparison.to_id }}</span>
      </div>
      <p class="compare-summary">{{ comparison.summary }}</p>
      <div class="compare-grid">
        <div class="delta-card">
          <div class="label">总分变化</div>
          <div class="val mono" :class="deltaClass(comparison.score_delta)">
            {{ comparison.score_delta > 0 ? '+' : '' }}{{ comparison.score_delta }}
          </div>
          <div class="faint tiny">{{ formatTime(comparison.from_time) }} → {{ formatTime(comparison.to_time) }}</div>
        </div>
        <div class="delta-card">
          <div class="label">下载变化</div>
          <div class="val mono" :class="deltaClass(comparison.download_mbps.delta)">
            {{ comparison.download_mbps.delta > 0 ? '+' : '' }}{{ comparison.download_mbps.delta.toFixed(2) }} Mbps
          </div>
          <div class="faint tiny">{{ comparison.download_mbps.from.toFixed(2) }} → {{ comparison.download_mbps.to.toFixed(2) }}</div>
        </div>
        <div class="delta-card">
          <div class="label">上传变化</div>
          <div class="val mono" :class="deltaClass(comparison.upload_mbps.delta)">
            {{ comparison.upload_mbps.delta > 0 ? '+' : '' }}{{ comparison.upload_mbps.delta.toFixed(2) }} Mbps
          </div>
          <div class="faint tiny">{{ comparison.upload_mbps.from.toFixed(2) }} → {{ comparison.upload_mbps.to.toFixed(2) }}</div>
        </div>
        <div class="delta-card">
          <div class="label">公网延迟变化</div>
          <div class="val mono" :class="deltaClass(comparison.public_latency_ms.delta, true)">
            {{ comparison.public_latency_ms.delta > 0 ? '+' : '' }}{{ comparison.public_latency_ms.delta.toFixed(2) }} ms
          </div>
          <div class="faint tiny">{{ comparison.public_latency_ms.from.toFixed(2) }} → {{ comparison.public_latency_ms.to.toFixed(2) }}</div>
        </div>
      </div>
      <div class="grid-2 compare-lists">
        <div class="compare-list-card">
          <div class="detail-subtitle">新增结论（{{ comparison.new_findings.length }}）</div>
          <div v-if="comparison.new_findings.length === 0" class="muted small">无</div>
          <div v-for="r in comparison.new_findings" :key="r" class="chip-line">
            <span class="chip chip-critical">{{ ruleLabel(r) }}</span>
          </div>
        </div>
        <div class="compare-list-card">
          <div class="detail-subtitle">已解决结论（{{ comparison.resolved_findings.length }}）</div>
          <div v-if="comparison.resolved_findings.length === 0" class="muted small">无</div>
          <div v-for="r in comparison.resolved_findings" :key="r" class="chip-line">
            <span class="chip chip-ok">{{ ruleLabel(r) }}</span>
          </div>
        </div>
      </div>
    </section>

    <section class="card">
      <div v-if="loading" class="empty-state">
        <h2>正在加载历史 …</h2>
        <p>正在读取本机保存的体检报告。</p>
      </div>
      <div v-else-if="items.length === 0" class="empty-state">
        <h2>还没有历史报告</h2>
        <p>去首页点击「开始一键体检」，完成后报告会自动保存在这里。</p>
        <div class="empty-actions">
          <RouterLink to="/" class="btn btn-primary">去首页体检</RouterLink>
        </div>
      </div>
      <div v-else class="table-wrap">
        <table class="data-table responsive-table history-table">
          <thead>
            <tr>
              <th style="width: 64px">对比</th>
              <th>体检时间</th>
              <th>总分</th>
              <th>下载</th>
              <th>上传</th>
              <th>公网延迟</th>
              <th>结论</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(it, idx) in items"
              :key="it.id"
              :style="{ '--i': idx }"
              :class="{ 'row-selected': selected.includes(it.id) }"
            >
              <td data-label="对比">
                <input
                  type="checkbox"
                  :checked="selected.includes(it.id)"
                  :disabled="!selected.includes(it.id) && selected.length >= 2"
                  :aria-label="`选择 ${it.id} 用于对比`"
                  @change="toggleSelect(it.id)"
                />
              </td>
              <td data-label="体检时间">
                <b>{{ formatTime(it.started_at) }}</b>
                <div class="faint tiny mono">{{ it.id }}</div>
                <span v-if="it.cancelled" class="chip chip-warn" style="margin-top: 4px">已取消</span>
              </td>
              <td data-label="总分">
                <b class="mono score-cell" :style="{ color: scoreColor(it.score) }">{{ it.score }}</b>
                <div class="faint tiny">{{ it.grade }}</div>
              </td>
              <td data-label="下载" class="mono">{{ it.download_mbps ? it.download_mbps.toFixed(2) + ' Mbps' : '—' }}</td>
              <td data-label="上传" class="mono">{{ it.upload_mbps ? it.upload_mbps.toFixed(2) + ' Mbps' : '—' }}</td>
              <td data-label="公网延迟" class="mono">{{ it.public_latency_avg_ms ? it.public_latency_avg_ms.toFixed(2) + ' ms' : '—' }}</td>
              <td data-label="结论">
                <div class="chips-wrap">
                  <span class="chip chip-critical" v-if="it.critical">严重 {{ it.critical }}</span>
                  <span class="chip chip-warn" v-if="it.warn">警告 {{ it.warn }}</span>
                  <span class="chip chip-info" v-if="it.info">提示 {{ it.info }}</span>
                  <span v-if="!it.critical && !it.warn && !it.info" class="chip chip-ok">无异常</span>
                </div>
              </td>
              <td data-label="操作">
                <div class="history-actions">
                  <RouterLink :to="`/result/${it.id}`" class="btn btn-ghost btn-sm">查看</RouterLink>
                  <button class="btn btn-ghost btn-sm" @click="remove(it.id)">删除</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
