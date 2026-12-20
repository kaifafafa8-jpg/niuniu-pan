<script setup lang="ts">
import { logout } from './api'
</script>

<template>
  <nav v-if="$route.path !== '/login'">
    <strong>KOL 后台</strong>
    <RouterLink to="/">基本资料</RouterLink>
    <RouterLink to="/folders">文件</RouterLink>
    <RouterLink to="/posts">帖子</RouterLink>
    <button class="link" @click="logout">退出登录</button>
  </nav>
  <main><RouterView :key="$route.path" /></main>
</template>

<style>
body { margin: 0; font: 14px/1.6 system-ui, sans-serif; color: #222; background: #f6f6f6; }
nav { display: flex; gap: 20px; align-items: center; padding: 12px 24px; background: #fff; border-bottom: 1px solid #ddd; }
nav a { color: #555; text-decoration: none; }
nav a.router-link-exact-active, nav a.router-link-active[href$="folders"] { color: #e60; font-weight: 600; }
nav .link { margin-left: auto; }
main { max-width: 960px; margin: 24px auto; padding: 0 16px; }
section { background: #fff; border: 1px solid #e5e5e5; border-radius: 6px; padding: 16px 20px; margin-bottom: 16px; }
h2 { margin: 0 0 12px; font-size: 18px; }
label { display: block; margin: 10px 0 4px; color: #666; }
input[type=text], input[type=password], textarea, select { width: 100%; box-sizing: border-box; padding: 6px 8px; border: 1px solid #ccc; border-radius: 4px; font: inherit; }
textarea { min-height: 100px; }
button { padding: 5px 14px; border: 1px solid #ccc; border-radius: 4px; background: #fff; cursor: pointer; font: inherit; }
button.primary { background: #e60; border-color: #e60; color: #fff; }
button:disabled { opacity: .5; cursor: not-allowed; }
button.link { border: none; background: none; color: #06c; padding: 0; }
.row { display: flex; gap: 8px; align-items: center; }
.err { color: #c00; }
.muted { color: #888; font-size: 13px; }
table { width: 100%; border-collapse: collapse; }
th, td { text-align: left; padding: 8px 6px; border-bottom: 1px solid #eee; vertical-align: top; }
th { color: #888; font-weight: normal; }
td.actions { white-space: nowrap; text-align: right; }
td.actions button { margin-left: 6px; }
progress { width: 120px; }
</style>
