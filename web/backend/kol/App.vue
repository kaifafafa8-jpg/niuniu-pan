<script setup lang="ts">
import { logout } from '../shared/client'
</script>

<template>
  <div v-if="$route.path !== '/login'" class="shell">
    <nav>
      <p class="brand">牛牛网盘<span>KOL 后台</span></p>
      <RouterLink to="/" exact-active-class="on">基本信息</RouterLink>
      <RouterLink to="/posts" :class="{ on: $route.path.startsWith('/posts') }">帖子</RouterLink>
      <RouterLink to="/paid" active-class="on">付费精品</RouterLink>
      <button class="quiet" @click="logout">退出登录</button>
    </nav>
    <main><RouterView :key="$route.path" /></main>
  </div>
  <main v-else><RouterView /></main>
</template>
