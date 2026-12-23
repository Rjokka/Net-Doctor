<script setup lang="ts">
import { RouterLink, RouterView } from 'vue-router'
</script>

<template>
  <div class="app-shell">
    <header class="topbar">
      <div class="masthead">
        <div class="masthead-top">
          <RouterLink to="/" class="brand">
            <span class="brand-mark" aria-hidden="true">ND</span>
            <span class="brand-text">
              <span class="brand-name">NetDoctor</span>
              <span class="brand-sub">本地网络体检 · 只读诊断</span>
            </span>
          </RouterLink>
          <span class="readonly-pill">只读诊断 · 不修改系统设置</span>
        </div>
        <nav class="nav" aria-label="主导航">
          <RouterLink to="/" exact-active-class="router-link-active">体检</RouterLink>
          <RouterLink to="/history">历史</RouterLink>
          <RouterLink to="/settings">设置</RouterLink>
        </nav>
      </div>
    </header>
    <main class="container">
      <RouterView v-slot="{ Component, route }">
        <Transition name="page" mode="out-in" appear>
          <component :is="Component" :key="route.fullPath" />
        </Transition>
      </RouterView>
    </main>
    <footer class="footer">
      <p>NetDoctor 只做只读诊断，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。</p>
      <p class="footer-fine">所有建议与命令需自行确认后手动执行 · 数据仅保存在本机 · 默认脱敏</p>
    </footer>
  </div>
</template>
