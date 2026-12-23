<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getLatestReport, getReport, reportDownloadURL } from '../api'
import ScoreRing from '../components/ScoreRing.vue'
import RateChart from '../components/RateChart.vue'
import SpeedGauge from '../components/SpeedGauge.vue'
import type { Finding, Report } from '../types'

const route = useRoute()
const report = ref<Report | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const copiedKey = ref('')
const openFindings = ref<Record<string, boolean>>({})

const severityRank: Record<string, number> = { critical: 3, warn: 2, info: 1 }

const sortedFindings = computed<Finding[]>(() => {
  if (!report.value) return []
  return [...report.value.findings].sort(
    (a, b) => (severityRank[b.severity] || 0) - (severityRank[a.severity] || 0),
  )
})

const subScores = computed(() => {
  const s = report.value?.summary.sub_scores
  if (!s) return []
  return [
    { key: 'connectivity', name: '连通性', score: s.connectivity },
    { key: 'dns', name: 'DNS', score: s.dns },
    { key: 'latency', name: '延迟 / 抖动', score: s.latency },
    { key: 'download', name: '下载', score: s.download },
    { key: 'upload', name: '上传', score: s.upload },
    { key: 'bufferbloat', name: 'Bufferbloat', score: s.bufferbloat },
  ]
})

const download = computed(() => report.value?.speed?.download)
const upload = computed(() => report.value?.speed?.upload)
const latencyTargets = computed(() => report.value?.speed?.latency?.targets ?? [])
const checks = computed(() => report.value?.diagnosis?.checks ?? [])
const bufferbloat = computed(() => report.value?.diagnosis?.bufferbloat)

function severityLabel(s: string): string {
  if (s === 'critical') return '严重'
  if (s === 'warn') return '警告'
  return '提示'
}

function confidenceLabel(s: string): string {
  if (s === 'high') return '高'
  if (s === 'medium') return '中'
  return '低'
}

function riskLabel(s: string): string {
  if (s === 'low') return '低'
  if (s === 'medium') return '中'
  if (s === 'high') return '高'
  return s
}

function statusLabel(s: string): string {
  switch (s) {
    case 'ok':
      return '通过'
    case 'warn':
      return '警告'
    case 'fail':
      return '失败'
    case 'skip':
      return '跳过'
    default:
      return s
  }
}

function statusClass(s: string): string {
  switch (s) {
    case 'ok':
      return 'chip-ok'
    case 'warn':
      return 'chip-warn'
    case 'fail':
      return 'chip-critical'
    default:
      return 'chip-neutral'
  }
}

function formatTime(t?: string): string {
  if (!t) return '—'
  const d = new Date(t)
  if (Number.isNaN(d.getTime())) return t
  return d.toLocaleString('zh-CN', { hour12: false })
}

function formatBytes(n: number): string {
  if (!n || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

function formatNum(v: number | undefined, digits = 2): string {
  if (v === undefined || v === null || Number.isNaN(v)) return '—'
  return v.toFixed(digits)
}

async function copyCommand(text: string, key: string) {
  try {
    await navigator.clipboard.writeText(text)
    copiedKey.value = key
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 1500)
  } catch {
    copiedKey.value = ''
  }
}

function findingKey(f: Finding, idx: number): string {
  return `${f.rule_id}-${idx}`
}

function isFindingOpen(f: Finding, idx: number): boolean {
  const key = findingKey(f, idx)
  if (key in openFindings.value) return openFindings.value[key]
  return f.severity === 'critical'
}

function toggleFinding(f: Finding, idx: number) {
  const key = findingKey(f, idx)
  openFindings.value = { ...openFindings.value, [key]: !isFindingOpen(f, idx) }
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  openFindings.value = {}
  try {
    const id = typeof route.params.id === 'string' && route.params.id ? route.params.id : ''
    report.value = id ? await getReport(id) : await getLatestReport()
  } catch (e) {
    report.value = null
    errorMsg.value = e instanceof Error ? e.message : '加载报告失败'
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(() => route.params.id, load)
</script>

<template>
  <div class="fade-up page">
    <div v-if="loading" class="card empty-state">
      <h2>正在加载报告 …</h2>
      <p>正在从本机历史记录读取体检结果。</p>
    </div>

    <div v-else-if="errorMsg" class="card empty-state">
      <h2>未能加载体检报告</h2>
      <p>{{ errorMsg }}</p>
      <p class="muted small">可能是报告已被删除或链接有误；可以回首页重新体检，或在历史页查看现有记录。</p>
      <div class="empty-actions">
        <RouterLink to="/" class="btn btn-primary">去首页体检</RouterLink>
        <RouterLink to="/history" class="btn btn-ghost">查看历史</RouterLink>
      </div>
    </div>

    <template v-else-if="report">
      <div class="notice-banner" role="note">
        <span class="mark" aria-hidden="true">!</span>
        <div>
          <b>只诊断、不修改设置。</b>
          报告中的建议与命令需要你自行确认后手动执行；NetDoctor 不会自动修改任何系统网络设置。
          <template v-if="report.masked">当前报告已脱敏（MAC 与公网 IP 默认隐藏），可在「设置」中开启显示敏感信息。</template>
          <template v-else>当前显示未脱敏信息（已在设置中开启）。</template>
        </div>
      </div>

      <div v-if="report.cancelled" class="cancelled-box">
        本次体检被取消，以下为取消前的部分结果。
      </div>

      <div class="page-head centered">
        <div>
          <div class="eyebrow">NETDOCTOR REPORT</div>
          <h1>体检结果</h1>
          <p class="meta-line">
            报告 ID <span class="mono">{{ report.id }}</span> · {{ formatTime(report.started_at) }} · 耗时
            {{ (report.duration_ms / 1000).toFixed(1) }}s · NetDoctor {{ report.tool_version }}
          </p>
        </div>
        <div class="history-actions centered-actions">
          <a class="btn btn-ghost btn-sm" :href="reportDownloadURL(report.id, 'json')">导出 JSON</a>
          <a class="btn btn-ghost btn-sm" :href="reportDownloadURL(report.id, 'md')">导出 Markdown</a>
          <a class="btn btn-primary btn-sm" :href="reportDownloadURL(report.id, 'html')">导出 HTML 报告</a>
        </div>
      </div>

      <section class="card score-panel">
        <div class="score-hero">
          <div class="score-ring-wrap">
            <ScoreRing :score="report.summary.score" />
            <div class="score-ring-caption">综合得分</div>
          </div>
          <div class="score-summary">
            <div class="score-grade">{{ report.summary.grade }}</div>
            <div class="score-headline">{{ report.summary.headline }}</div>
            <div class="metric-grid compact-grid">
              <div class="metric-card">
                <div class="label">严重</div>
                <div class="value" style="color: var(--crit)">{{ report.summary.finding_counts.critical }}</div>
              </div>
              <div class="metric-card">
                <div class="label">警告</div>
                <div class="value" style="color: var(--warn)">{{ report.summary.finding_counts.warn }}</div>
              </div>
              <div class="metric-card">
                <div class="label">提示</div>
                <div class="value" style="color: var(--info)">{{ report.summary.finding_counts.info }}</div>
              </div>
              <div class="metric-card">
                <div class="label">环境</div>
                <div class="value small-value">{{ report.environment.os }}/{{ report.environment.arch }}</div>
              </div>
            </div>
          </div>
          <div class="subscore-panel">
            <div class="panel-subtitle">分项得分</div>
            <div v-for="s in subScores" :key="s.key" class="subscore-row">
              <span class="name">{{ s.name }}</span>
              <span class="bar"><i :style="{ '--score': (s.score / 100).toFixed(3) }"></i></span>
              <b class="mono">{{ s.score }}</b>
            </div>
          </div>
        </div>
      </section>

      <div class="grid-2 section-gap">
        <section class="card">
          <div class="card-title">
            <h2>网速仪表</h2>
            <span class="hint">{{ report.speed?.node?.name || '未测速' }}</span>
          </div>
          <div class="gauge-grid">
            <SpeedGauge :value="download?.multi.mbps ?? 0" label="下载 · 多连接" color="#1e5b4f" />
            <SpeedGauge :value="upload?.mbps ?? 0" label="上传" color="#2b5f78" />
          </div>
          <div class="metric-grid three-grid">
            <div class="metric-card">
              <div class="label">下载平均 / 峰值</div>
              <div class="value">{{ formatNum(download?.multi.mbps) }}<small>Mbps</small></div>
              <div class="sub">峰值 {{ formatNum(download?.multi.peak_mbps) }} Mbps · {{ formatBytes(download?.multi.bytes ?? 0) }}</div>
            </div>
            <div class="metric-card">
              <div class="label">单连接下载</div>
              <div class="value">{{ download?.single ? formatNum(download.single.mbps) : '—' }}<small v-if="download?.single">Mbps</small></div>
              <div class="sub" v-if="download?.single_to_multi_ratio !== undefined">
                单/多连接比 {{ (download.single_to_multi_ratio * 100).toFixed(1) }}%
              </div>
              <div class="sub" v-else-if="download?.single_error">{{ download.single_error }}</div>
              <div class="sub" v-else>未执行单连接对比</div>
            </div>
            <div class="metric-card">
              <div class="label">上传平均 / 峰值</div>
              <div class="value">{{ upload ? formatNum(upload.mbps) : '—' }}<small v-if="upload">Mbps</small></div>
              <div class="sub" v-if="upload">峰值 {{ formatNum(upload.peak_mbps) }} Mbps · {{ formatBytes(upload.bytes) }}</div>
              <div class="sub" v-else>本次未开启上传测速</div>
            </div>
          </div>
        </section>

        <section class="card">
          <div class="card-title">
            <h2>速率曲线</h2>
            <span class="hint">稳态采样点</span>
          </div>
          <RateChart
            :download-multi="download?.multi.samples"
            :download-single="download?.single?.samples"
            :upload="upload?.samples"
          />
        </section>
      </div>

      <section class="card section-gap">
        <div class="card-title">
          <h2>延迟 / 抖动 / 丢包</h2>
          <span class="hint">{{ latencyTargets.length }} 个目标</span>
        </div>
        <div v-if="latencyTargets.length === 0" class="empty-state small">本次未获得延迟探测结果。</div>
        <div v-else class="latency-grid">
          <div v-for="t in latencyTargets" :key="t.name" class="latency-card">
            <div class="name">{{ t.name }}</div>
            <div class="addr mono">{{ t.method || '—' }} · {{ t.address || '—' }}</div>
            <div v-if="t.received > 0" class="stats">
              <span>平均</span><b>{{ formatNum(t.avg_ms) }} ms</b>
              <span>最小 / P95</span><b>{{ formatNum(t.min_ms) }} / {{ formatNum(t.p95_ms) }} ms</b>
              <span>抖动</span><b>{{ formatNum(t.jitter_ms) }} ms</b>
              <span>丢包</span>
              <b :style="{ color: t.loss_pct > 0 ? 'var(--crit)' : 'var(--ok)' }">{{ t.loss_pct.toFixed(1) }}%</b>
            </div>
            <div v-else class="muted small">
              不可达 / 未响应：{{ t.error || '无数据' }}
            </div>
            <div v-if="t.note" class="faint tiny">{{ t.note }}</div>
          </div>
        </div>
        <div v-if="report.speed?.latency?.note" class="faint tiny note-line">
          {{ report.speed.latency.note }}
        </div>
      </section>

      <section class="card section-gap">
        <div class="card-title">
          <h2>诊断结论</h2>
          <span class="hint">按严重程度排序 · 共 {{ sortedFindings.length }} 条</span>
        </div>
        <div v-if="sortedFindings.length === 0" class="empty-state small">
          未发现明显瓶颈或异常。你可以展开下方「诊断明细」查看各项原始证据。
        </div>
        <div v-for="(f, idx) in sortedFindings" :key="`${f.rule_id}-${idx}`" class="finding-card" :class="f.severity">
          <div class="finding-head">
            <span class="chip" :class="`chip-${f.severity}`">{{ severityLabel(f.severity) }}</span>
            <span class="chip chip-neutral">置信度 {{ confidenceLabel(f.confidence) }}</span>
            <span class="chip chip-neutral">{{ f.category }}</span>
          </div>
          <h3>{{ f.hypothesis }}</h3>
          <div class="finding-meta">
            <span>规则：{{ f.rule_id }}</span>
            <span>建议风险：{{ riskLabel(f.suggestion.risk) }}</span>
          </div>
          <button
            type="button"
            class="finding-toggle"
            :aria-expanded="isFindingOpen(f, idx)"
            @click="toggleFinding(f, idx)"
          >
            <span>{{ isFindingOpen(f, idx) ? '收起证据与建议' : '展开证据与建议' }}</span>
            <span class="chev" :class="{ open: isFindingOpen(f, idx) }" aria-hidden="true"></span>
          </button>
          <Transition name="expand">
            <div v-if="isFindingOpen(f, idx)" class="finding-body">
              <ul class="evidence-list">
                <li v-for="(ev, i) in f.evidence" :key="i"><b>{{ ev.label }}</b>：{{ ev.value }}</li>
              </ul>
              <div class="detail-subtitle">建议步骤</div>
              <ol class="steps">
                <li v-for="(step, i) in f.suggestion.steps" :key="i">{{ step }}</li>
              </ol>
              <div v-if="f.suggestion.commands?.length" class="cmd-block">
                <div class="faint tiny">可复制命令（请自行确认后执行）</div>
                <div v-for="(cmd, i) in f.suggestion.commands" :key="i" class="cmd-row">
                  <code>{{ cmd }}</code>
                  <button
                    class="copy-btn"
                    :class="{ copied: copiedKey === `${idx}-${i}` }"
                    :aria-live="copiedKey === `${idx}-${i}` ? 'polite' : undefined"
                    @click="copyCommand(cmd, `${idx}-${i}`)"
                  >
                    {{ copiedKey === `${idx}-${i}` ? '已复制' : '复制' }}
                  </button>
                </div>
              </div>
            </div>
          </Transition>
        </div>
      </section>

      <section v-if="bufferbloat && bufferbloat.grade !== 'unknown'" class="card section-gap">
        <div class="card-title">
          <h2>Bufferbloat</h2>
          <span class="hint">空闲 vs 下载满载</span>
        </div>
        <div class="metric-grid three-grid">
          <div class="metric-card">
            <div class="label">空闲延迟</div>
            <div class="value">{{ formatNum(bufferbloat.idle_avg_ms) }}<small>ms</small></div>
            <div class="sub">丢包 {{ bufferbloat.idle_loss_pct.toFixed(1) }}%</div>
          </div>
          <div class="metric-card">
            <div class="label">满载延迟</div>
            <div class="value">{{ formatNum(bufferbloat.loaded_avg_ms) }}<small>ms</small></div>
            <div class="sub">丢包 {{ bufferbloat.loaded_loss_pct.toFixed(1) }}%</div>
          </div>
          <div class="metric-card">
            <div class="label">延迟增量</div>
            <div class="value" :style="{ color: bufferbloat.grade === 'severe' ? 'var(--crit)' : bufferbloat.grade === 'moderate' ? 'var(--warn)' : 'var(--ok)' }">
              {{ bufferbloat.delta_ms >= 0 ? '+' : '' }}{{ formatNum(bufferbloat.delta_ms) }}<small>ms</small>
            </div>
            <div class="sub">评级 {{ bufferbloat.grade }} · 下载 {{ formatBytes(bufferbloat.bytes_downloaded) }}</div>
          </div>
        </div>
      </section>

      <section class="card section-gap">
        <details>
          <summary class="details-title">诊断明细（{{ checks.length }} 项检查）</summary>
          <div class="table-wrap">
            <table class="data-table responsive-table">
              <thead>
                <tr><th>检查项</th><th>状态</th><th>证据</th></tr>
              </thead>
              <tbody>
                <tr v-for="c in checks" :key="c.id">
                  <td data-label="检查项">
                    <b>{{ c.title }}</b>
                    <div class="faint tiny mono">{{ c.id }}</div>
                  </td>
                  <td data-label="状态"><span class="chip" :class="statusClass(c.status)">{{ statusLabel(c.status) }}</span></td>
                  <td data-label="证据">
                    <div v-for="(ev, i) in c.evidence" :key="i" class="evidence-line">{{ ev }}</div>
                    <div v-if="c.error" class="error-text">错误：{{ c.error }}</div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </details>
      </section>

      <div v-if="(report.warnings?.length ?? 0) > 0 || (report.failures?.length ?? 0) > 0" class="grid-2 section-gap">
        <section v-if="(report.warnings?.length ?? 0) > 0" class="card">
          <div class="card-title"><h2>警告</h2></div>
          <ul class="evidence-list">
            <li v-for="(w, i) in report.warnings" :key="i">{{ w }}</li>
          </ul>
        </section>
        <section v-if="(report.failures?.length ?? 0) > 0" class="card">
          <div class="card-title"><h2>失败</h2></div>
          <ul class="evidence-list">
            <li v-for="(f, i) in report.failures" :key="i" class="error-text">{{ f }}</li>
          </ul>
        </section>
      </div>
    </template>
  </div>
</template>
