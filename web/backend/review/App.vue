<script setup lang="ts">
import { watch } from 'vue'
import { useRoute } from 'vue-router'
import { getToken, logout, poll } from '../shared/client'
import { queue, refresh, send, TOP, waiting } from './queue'

const route = useRoute()
poll(refresh, () => !!getToken())
// The first post is there at once after the login, and nothing of the one who was logged in before.
watch(() => route.path === '/login', out => (out ? (queue.value = undefined) : getToken() && refresh()), { immediate: true })
function leave() {
  send() // still in the name of this reviewer
  logout()
}
</script>

<template>
  <div v-if="$route.path !== '/login'" class="office">
    <header class="top">
      <b>审核后台</b>
      <RouterLink to="/" exact-active-class="on">待审核 {{ queue && waiting.length }}</RouterLink>
      <RouterLink to="/live" active-class="on">用户看到的页面</RouterLink>
      <RouterLink to="/history" active-class="on">已审记录</RouterLink>
      <template v-if="queue">
        <span class="today" :class="{ err: queue.top >= TOP }">今天的夯 {{ queue.top }} / {{ TOP }}</span>
        <span class="muted">{{ queue.name }}</span>
      </template>
      <button class="quiet" @click="leave">退出登录</button>
    </header>
    <RouterView :key="$route.path" />
  </div>
  <main v-else><RouterView /></main>
</template>

<style>
.office { display: flex; flex-direction: column; height: 100vh; }
.top { display: flex; flex: none; gap: 20px; align-items: center; height: 46px; padding: 0 16px; border-bottom: 1px solid var(--line); white-space: nowrap; }
.top b { font: 600 16px/1 var(--serif); }
.top a { color: var(--muted); line-height: 46px; text-decoration: none; }
.top a.on { color: var(--ink); font-weight: 600; box-shadow: inset 0 -2px var(--ink); }
.top .today { margin-left: auto; }
.office .page { flex: 1; min-height: 0; padding: 24px 32px 48px; overflow-y: auto; }
</style>
