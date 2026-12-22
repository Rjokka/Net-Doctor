<script setup lang="ts">
import { RouterLink, RouterView } from 'vue-router'
</script>

<template>
  <div class="app-shell">
    <header class="topbar">
      <div class="topbar-inner">
        <RouterLink to="/" class="brand">
          <span class="brand-mark">ND</span>
          <span>
            <span class="brand-name">NetDoctor</span>
            <span class="brand-sub" style="display: block">Network Diagnostics</span>
          </span>
        </RouterLink>
        <nav class="nav" aria-label="主导航">
          <RouterLink to="/" exact-active-class="router-link-active">体检</RouterLink>
          <RouterLink to="/history">历史</RouterLink>
          <RouterLink to="/settings">设置</RouterLink>
        </nav>
        <span class="readonly-pill">只读诊断 · 不修改系统设置</span>
      </div>
    </header>
    <main class="container">
      <RouterView />
    </main>
    <footer class="footer">
      NetDoctor 只做只读诊断，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。所有建议与命令需自行确认后手动执行。
    </footer>
  </div>
</template>
