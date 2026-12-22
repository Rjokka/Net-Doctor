<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { cancelCheck, getSettings, startCheck } from '../api'
import type { DonePayload, ProgressEvent, Settings } from '../types'

type StageKey =
  | 'connectivity'
  | 'dns'
  | 'proxy'
  | 'latency'
  | 'download'
  | 'upload'
  | 'bufferbloat'
  | 'infer'

type StageState = 'pending' | 'running' | 'done' | 'failed' | 'skipped'

interface StageDef {
  key: StageKey
  label: string
  desc: string
}

const stages: StageDef[] = [
  { key: 'connectivity', label: '连通性', desc: '本机接口、网关、Wi-Fi/百兆链路、连接数与路由' },
  { key: 'dns', label: 'DNS 解析', desc: '系统 DNS 与公共 DNS 并发解析对比' },
  { key: 'proxy', label: '代理 / VPN', desc: '环境变量、系统代理、TUN 与常见端口（只读）' },
  { key: 'latency', label: '延迟 / 丢包', desc: '网关、公共节点与自定义目标探测' },
  { key: 'download', label: '下载', desc: '多连接 + 单连接对比，预热 1s 后稳态测量' },
  { key: 'upload', label: '上传', desc: '流式随机数据上传（默认关闭）' },
  { key: 'bufferbloat', label: 'Bufferbloat', desc: '空闲延迟 vs 下载满载延迟增量' },
  { key: 'infer', label: '瓶颈推断', desc: '规则引擎生成结论、证据与可执行建议' },
]

const router = useRouter()
const settings = ref<Settings | null>(null)
const uploadEnabled = ref(false)
const running = ref(false)
const cancelling = ref(false)
const jobId = ref('')
const errorMsg = ref('')
const cancelled = ref(false)
const doneReportId = ref('')
const logs = ref<{ time: string; stage: string; status: string; message: string }[]>([])
const stageStates = reactive<Record<StageKey, StageState>>({
  connectivity: 'pending',
  dns: 'pending',
  proxy: 'pending',
  latency: 'pending',
  download: 'pending',
  upload: 'pending',
  bufferbloat: 'pending',
  infer: 'pending',
})

let es: EventSource | null = null
let navigateTimer: number | null = null

const stageLabelMap: Record<string, string> = {
  connectivity: '连通性',
  dns: 'DNS',
  proxy: '代理/VPN',
  latency: '延迟/丢包',
  download: '下载',
  upload: '上传',
  bufferbloat: 'Bufferbloat',
  infer: '推断',
  init: '初始化',
  node: '节点',
  done: '完成',
}

function resetStages() {
  for (const s of stages) stageStates[s.key] = 'pending'
  if (!uploadEnabled.value) stageStates.upload = 'skipped'
}

function addLog(stage: string, status: string, message: string) {
  const now = new Date()
  const time = now.toLocaleTimeString('zh-CN', { hour12: false })
  logs.value.push({ time, stage, status, message })
  if (logs.value.length > 200) logs.value.splice(0, logs.value.length - 200)
}

function closeES() {
  if (es) {
    es.close()
    es = null
  }
}

function handleProgress(ev: ProgressEvent) {
  const stage = ev.stage as StageKey
  addLog(ev.stage, ev.status, ev.message)
  if (stage in stageStates) {
    if (ev.status === 'start' || ev.status === 'info') {
      if (stageStates[stage] !== 'done' && stageStates[stage] !== 'failed') {
        stageStates[stage] = 'running'
      }
    } else if (ev.status === 'done') {
      stageStates[stage] = 'done'
    } else if (ev.status === 'failed') {
      stageStates[stage] = 'failed'
    } else if (ev.status === 'cancelled') {
      if (stageStates[stage] === 'running') stageStates[stage] = 'failed'
    }
  }
}

function finishDone(payload: DonePayload) {
  running.value = false
  cancelling.value = false
  closeES()
  const report = payload.report
  if (!report) {
    errorMsg.value = payload.error || '体检未返回结果'
    return
  }
  doneReportId.value = report.id
  if (payload.cancelled || report.cancelled) {
    cancelled.value = true
    addLog('done', 'cancelled', '体检已取消，已保留部分结果')
    return
  }
  if (payload.error) {
    errorMsg.value = `体检完成但存在错误：${payload.error}`
  }
  // 稍作停留后进入结果页，让用户看到阶段完成状态
  navigateTimer = window.setTimeout(() => {
    router.push(`/result/${report.id}`)
  }, 450)
}

function connectEvents(id: string) {
  closeES()
  const source = new EventSource(`/api/check/${encodeURIComponent(id)}/events`)
  es = source
  source.addEventListener('progress', (e) => {
    try {
      handleProgress(JSON.parse((e as MessageEvent).data) as ProgressEvent)
    } catch {
      // 忽略无法解析的事件
    }
  })
  source.addEventListener('done', (e) => {
    try {
      finishDone(JSON.parse((e as MessageEvent).data) as DonePayload)
    } catch {
      errorMsg.value = '解析体检结果失败'
      running.value = false
      closeES()
    }
  })
  source.addEventListener('error', (e) => {
    const raw = (e as MessageEvent).data
    if (raw) {
      try {
        const payload = JSON.parse(raw) as { message?: string }
        errorMsg.value = payload.message || '体检失败，请查看服务端日志'
      } catch {
        errorMsg.value = '体检失败'
      }
      running.value = false
      cancelling.value = false
      closeES()
      return
    }
    if (running.value && !cancelling.value) {
      errorMsg.value = '与本地服务的连接中断，请确认 net-doctor serve 仍在运行后重试。'
      running.value = false
      closeES()
    }
  })
}

async function start() {
  if (running.value) return
  if (navigateTimer) {
    window.clearTimeout(navigateTimer)
    navigateTimer = null
  }
  errorMsg.value = ''
  cancelled.value = false
  doneReportId.value = ''
  logs.value = []
  resetStages()
  running.value = true
  cancelling.value = false
  try {
    const { id } = await startCheck({ upload: uploadEnabled.value })
    jobId.value = id
    connectEvents(id)
  } catch (e) {
    running.value = false
    errorMsg.value = e instanceof Error ? e.message : '无法启动体检'
  }
}

async function cancel() {
  if (!running.value || !jobId.value || cancelling.value) return
  cancelling.value = true
  addLog('done', 'cancelled', '正在取消体检 ...')
  try {
    await cancelCheck(jobId.value)
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : '取消失败'
    cancelling.value = false
  }
}

onMounted(async () => {
  try {
    settings.value = await getSettings()
    uploadEnabled.value = settings.value.upload_enabled
  } catch (e) {
    errorMsg.value = `无法读取设置：${e instanceof Error ? e.message : '未知错误'}`
  }
})

onBeforeUnmount(() => {
  closeES()
  if (navigateTimer) window.clearTimeout(navigateTimer)
})
</script>

<template>
  <div class="fade-up">
    <div class="notice-banner" role="note">
      <span class="mark">!</span>
      <div>
        <b>只诊断、不修改设置。</b>
        NetDoctor 是只读诊断工具，不会自动修改 DNS、代理、MTU、路由、注册表或防火墙等任何系统网络设置。所有建议与命令都需要你自行确认后手动执行；测速与诊断结果仅保存在本机，默认脱敏 MAC 与公网 IP。
      </div>
    </div>

    <section class="hero">
      <div>
        <div class="hero-kicker">Local Network Diagnostics · Read Only</div>
        <h1>看清你的网络，<br />再决定怎么修。</h1>
        <p>
          一次体检覆盖连通性、DNS、代理/VPN、延迟丢包、下载上传、Bufferbloat 与瓶颈推断。
          全部数值来自真实测量，失败会明确说明原因，不用模拟数据占位。
        </p>
        <div class="hero-actions">
          <button class="btn btn-primary btn-big" :disabled="running" @click="start">
            {{ running ? '体检进行中…' : '一键体检' }}
          </button>
          <button v-if="running" class="btn btn-danger" :disabled="cancelling" @click="cancel">
            {{ cancelling ? '正在取消…' : '取消体检' }}
          </button>
          <label class="toggle-row" :style="{ opacity: running ? 0.55 : 1 }">
            <input v-model="uploadEnabled" type="checkbox" :disabled="running" />
            同时测上传（默认关闭，会消耗上行流量）
          </label>
        </div>
      </div>
      <aside class="hero-side">
        <div class="hero-stat"><span>检查阶段</span><b class="mono">8 个阶段</b></div>
        <div class="hero-stat"><span>当前测速节点</span><b class="mono">{{ settings?.nodes.length ?? '—' }} 个（主备自动切换）</b></div>
        <div class="hero-stat"><span>上传测速</span><b class="mono">{{ uploadEnabled ? '本次开启' : '本次关闭' }}</b></div>
        <div class="hero-stat" style="border-bottom: none; padding-bottom: 0">
          <span>隐私</span><b>仅本地 · 默认脱敏</b>
        </div>
      </aside>
    </section>

    <div v-if="errorMsg" class="error-box" style="margin-bottom: 16px" role="alert">
      {{ errorMsg }}
    </div>
    <div v-if="cancelled" class="cancelled-box" style="margin-bottom: 16px">
      体检已取消，已保留取消前的部分结果。
      <RouterLink v-if="doneReportId" :to="`/result/${doneReportId}`" style="text-decoration: underline; font-weight: 600">
        查看部分结果
      </RouterLink>
    </div>

    <div class="grid-2">
      <section class="card">
        <div class="card-title">
          <h2>体检进度</h2>
          <span class="hint">SSE 实时推送</span>
        </div>
        <ol class="stage-list">
          <li v-for="(s, idx) in stages" :key="s.key" class="stage-item" :class="stageStates[s.key]">
            <span class="stage-index">{{ idx + 1 }}</span>
            <span>
              <span class="stage-name">{{ s.label }}</span>
              <span class="stage-desc" style="display: block">{{ s.desc }}</span>
            </span>
            <span class="stage-status">
              {{
                stageStates[s.key] === 'pending'
                  ? '等待'
                  : stageStates[s.key] === 'running'
                    ? '进行中'
                    : stageStates[s.key] === 'done'
                      ? '完成'
                      : stageStates[s.key] === 'failed'
                        ? '失败'
                        : '已跳过'
              }}
            </span>
          </li>
        </ol>
      </section>

      <section class="card">
        <div class="card-title">
          <h2>实时日志</h2>
          <span class="hint">{{ logs.length }} 条</span>
        </div>
        <div class="log-panel" aria-live="polite">
          <div v-if="logs.length === 0" class="faint">点击「一键体检」后，这里会实时显示每个阶段的进度与原因。</div>
          <div v-for="(l, i) in logs" :key="i" class="log-line" :class="{ error: l.status === 'failed' || l.status === 'cancelled' }">
            <span class="tag">[{{ l.stage }}]</span> {{ l.message }}
          </div>
        </div>
        <div class="muted" style="font-size: 12.5px; margin-top: 12px">
          无网络、节点超时、权限不足（如无法读取 Wi-Fi/Top 进程/traceroute）都会在对应阶段明确提示并降级，不会伪造数据。
        </div>
      </section>
    </div>

    <section class="card" style="margin-top: 18px">
      <div class="card-title">
        <h2>体检前须知</h2>
        <span class="hint">只读 · 不自动修复</span>
      </div>
      <div class="metric-grid">
        <div class="metric-card">
          <div class="label">隐私</div>
          <div class="value" style="font-size: 16px">默认脱敏</div>
          <div class="sub">MAC 与公网 IP 默认隐藏，可在「设置」中开启显示。</div>
        </div>
        <div class="metric-card">
          <div class="label">测速节点</div>
          <div class="value" style="font-size: 16px">可自定义</div>
          <div class="sub">默认 Cloudflare + OVH 备选；可在「设置」添加自建节点（net-doctor server）。</div>
        </div>
        <div class="metric-card">
          <div class="label">数据存储</div>
          <div class="value" style="font-size: 16px">仅本机</div>
          <div class="sub">无遥测、无云端上传；历史记录保存在本地用户目录。</div>
        </div>
        <div class="metric-card">
          <div class="label">取消与超时</div>
          <div class="value" style="font-size: 16px">随时可停</div>
          <div class="sub">测速中可点击取消，已测得的部分结果会保留并标记为已取消。</div>
        </div>
      </div>
    </section>
  </div>
</template>
