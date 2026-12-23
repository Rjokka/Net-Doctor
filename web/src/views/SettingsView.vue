<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getSettings, saveSettings } from '../api'
import type { NodeConfig } from '../types'

const nodes = ref<NodeConfig[]>([])
const uploadEnabled = ref(false)
const showSensitive = ref(false)
const loading = ref(true)
const saving = ref(false)
const errorMsg = ref('')
const successMsg = ref('')

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    const s = await getSettings()
    nodes.value = s.nodes.map((n) => ({ ...n }))
    uploadEnabled.value = s.upload_enabled
    showSensitive.value = s.show_sensitive
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : '读取设置失败'
  } finally {
    loading.value = false
  }
}

function addNode() {
  nodes.value.push({
    name: `custom-${nodes.value.length + 1}`,
    latency_url: '',
    download_url: '',
    upload_url: '',
  })
  successMsg.value = ''
}

function removeNode(index: number) {
  nodes.value.splice(index, 1)
  successMsg.value = ''
}

async function save() {
  saving.value = true
  errorMsg.value = ''
  successMsg.value = ''
  try {
    const saved = await saveSettings({
      nodes: nodes.value,
      upload_enabled: uploadEnabled.value,
      show_sensitive: showSensitive.value,
    })
    nodes.value = saved.nodes.map((n) => ({ ...n }))
    uploadEnabled.value = saved.upload_enabled
    showSensitive.value = saved.show_sensitive
    successMsg.value = '设置已保存到本地。新的体检将使用这些设置。'
  } catch (e) {
    errorMsg.value = e instanceof Error ? e.message : '保存设置失败'
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="fade-up page">
    <div class="page-head centered">
      <div>
        <div class="eyebrow">SETTINGS</div>
        <h1>设置</h1>
        <p>设置仅保存在本机，不会上传云端；NetDoctor 不会修改系统网络设置。</p>
      </div>
      <div class="history-actions centered-actions">
        <button class="btn btn-primary" :disabled="saving || loading" @click="save">
          {{ saving ? '保存中…' : '保存设置' }}
        </button>
      </div>
    </div>

    <div class="notice-banner" role="note">
      <span class="mark" aria-hidden="true">!</span>
      <div>这里的设置只影响 NetDoctor 自己的测速节点、上传测速开关与报告显示，不会修改系统 DNS、代理、路由或防火墙。</div>
    </div>

    <div v-if="errorMsg" class="error-box" role="alert">
      <b>保存或读取设置失败：</b>{{ errorMsg }}
      <div class="box-hint">请检查节点 URL 格式（需 http/https 且至少填写延迟与下载 URL），修改后再次保存。</div>
    </div>
    <div v-if="successMsg" class="success-box" role="status">{{ successMsg }}</div>

    <div v-if="loading" class="card empty-state">
      <h2>正在加载设置 …</h2>
      <p>正在读取本机保存的 Web 设置。</p>
    </div>

    <template v-else>
      <section class="card">
        <div class="card-title">
          <h2>测速与隐私</h2>
          <span class="hint">保存后立即生效</span>
        </div>
        <div class="switch-row">
          <div class="switch-copy">
            <div class="title">默认开启上传测速</div>
            <div class="desc">上传默认关闭，避免意外消耗上行流量；开启后首页会默认选择「同时测上传」，仍可单次切换。</div>
          </div>
          <label class="switch">
            <input v-model="uploadEnabled" type="checkbox" aria-label="默认开启上传测速" />
            <span></span>
          </label>
        </div>
        <div class="switch-row">
          <div class="switch-copy">
            <div class="title">显示敏感信息（MAC / 公网 IP）</div>
            <div class="desc">默认脱敏：MAC 仅保留前三段，公网 IP 仅保留前两段。开启后结果页与导出报告将显示原始信息，请谨慎分享。</div>
          </div>
          <label class="switch">
            <input v-model="showSensitive" type="checkbox" aria-label="显示敏感信息" />
            <span></span>
          </label>
        </div>
      </section>

      <section class="card section-gap">
        <div class="card-title">
          <h2>测速节点</h2>
          <button class="btn btn-ghost btn-sm" @click="addNode">+ 添加自定义节点</button>
        </div>
        <p class="muted small settings-note">
          列表顺序即主节点到备选节点的优先级；节点失败会自动切换并记录原因。可使用公共节点（默认 Cloudflare + OVH 备选），也可指向自建节点（运行
          <code class="mono">net-doctor server --port 7789</code> 后填写其 /latency、/download?bytes={bytes}、/upload）。
        </p>
        <div v-if="nodes.length === 0" class="empty-state small">
          还没有节点，请至少添加一个节点后再保存。
        </div>
        <div v-for="(node, idx) in nodes" :key="idx" class="node-card" :style="{ '--i': idx }">
          <div class="node-head">
            <b>节点 {{ idx + 1 }} <span class="faint">（{{ idx === 0 ? '主节点' : '备选节点' }}）</span></b>
            <button class="btn btn-ghost btn-sm" :disabled="nodes.length <= 1" @click="removeNode(idx)">删除</button>
          </div>
          <div class="node-grid">
            <div class="field">
              <label :for="`node-name-${idx}`">节点名称</label>
              <input :id="`node-name-${idx}`" v-model.trim="node.name" type="text" placeholder="cloudflare" />
            </div>
            <div class="field">
              <label :for="`node-lat-${idx}`">延迟探测 URL（latency_url）</label>
              <input :id="`node-lat-${idx}`" v-model.trim="node.latency_url" type="text" placeholder="https://speed.cloudflare.com/__down?bytes=0" />
            </div>
            <div class="field">
              <label :for="`node-down-${idx}`">下载 URL（download_url，可用 {bytes} 占位）</label>
              <input :id="`node-down-${idx}`" v-model.trim="node.download_url" type="text" placeholder="https://speed.cloudflare.com/__down?bytes={bytes}" />
            </div>
            <div class="field">
              <label :for="`node-up-${idx}`">上传 URL（upload_url，可留空）</label>
              <input :id="`node-up-${idx}`" v-model.trim="node.upload_url" type="text" placeholder="https://speed.cloudflare.com/__up" />
            </div>
          </div>
        </div>
        <div class="save-row">
          <button class="btn btn-primary" :disabled="saving" @click="save">
            {{ saving ? '保存中…' : '保存设置' }}
          </button>
        </div>
      </section>
    </template>
  </div>
</template>
