<script setup lang="ts">
import { logout } from '../shared/client'
</script>

<template>
  <div v-if="$route.path !== '/login'" class="shell">
    <nav>
      <p class="brand">牛牛网盘<span>管理后台</span></p>
      <RouterLink to="/" :class="{ on: $route.path === '/' || $route.path.startsWith('/kols') }">KOL 管理</RouterLink>
      <RouterLink to="/stats" :class="{ on: $route.path.startsWith('/stats') }">KOL 复盘</RouterLink>
      <RouterLink to="/reviewers" active-class="on">审核员</RouterLink>
      <RouterLink to="/domains" active-class="on">域名</RouterLink>
      <RouterLink to="/log" active-class="on">操作记录</RouterLink>
      <button class="quiet" @click="logout">退出登录</button>
    </nav>
    <main><RouterView :key="$route.path" /></main>
  </div>
  <main v-else><RouterView /></main>
</template>
