<script setup lang="ts">
import { logout } from '../shared/client'
</script>

<template>
  <div v-if="$route.path !== '/login'" class="shell">
    <nav>
      <p class="brand">牛牛网盘<span>KOL 后台</span></p>
      <RouterLink to="/" exact-active-class="on">基本资料</RouterLink>
      <RouterLink to="/folders" :class="{ on: $route.path.startsWith('/folders') }">文件</RouterLink>
      <RouterLink to="/posts" active-class="on">帖子</RouterLink>
      <RouterLink to="/stats" active-class="on">数据</RouterLink>
      <button class="quiet" @click="logout">退出登录</button>
    </nav>
    <main><RouterView :key="$route.path" /></main>
  </div>
  <main v-else><RouterView /></main>
</template>
