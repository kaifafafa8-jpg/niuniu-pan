<script setup lang="ts">
import { folderIcon, tab, type Tab } from '../ui'
import Drive from './Drive.vue'

const tabs: { id: Tab; label: string; icon: string }[] = [
  { id: 'discover', label: '发现', icon: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18Zm3.5 5.5-2 5-5 2 2-5 5-2Z' },
  { id: 'drive', label: '网盘', icon: folderIcon },
  { id: 'me', label: '我的', icon: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm-7.5 8c.8-3.5 3.8-5.5 7.5-5.5s6.7 2 7.5 5.5' },
]
</script>

<template>
  <!-- The three tabs stay mounted; a hidden one keeps its state and scroll position. -->
  <section class="layer pane" :class="{ off: tab !== 'discover' }">
    <header class="head"><h1>发现</h1></header>
    <p class="wip">建设中</p>
  </section>
  <Drive class="layer pane" :class="{ off: tab !== 'drive' }" />
  <section class="layer pane" :class="{ off: tab !== 'me' }">
    <header class="head"><h1>我的</h1></header>
    <p class="wip">建设中</p>
  </section>

  <nav class="tabbar">
    <button v-for="t in tabs" :key="t.id" class="plain" :class="{ on: tab === t.id }" @click="tab = t.id">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="t.icon" /></svg>
      {{ t.label }}
    </button>
  </nav>

  <RouterView :key="String($route.params.fid)" />
</template>

<style>
.pane { bottom: calc(var(--tabbar) + var(--bottom)); }
.pane.off { visibility: hidden; }
.head { padding: calc(var(--top) + 20px) 20px 12px; }
.wip { padding: 30vh 20px 0; text-align: center; color: var(--muted); }

.tabbar {
  position: fixed; left: 0; right: 0; bottom: 0; margin: 0 auto; max-width: 480px; z-index: 5;
  display: flex; height: calc(var(--tabbar) + var(--bottom)); padding-bottom: var(--bottom);
  border-top: 1px solid var(--line); background: var(--paper);
}
.tabbar button {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 2px;
  color: var(--muted); font-size: 11px; border-radius: 0;
}
.tabbar button:active { background: none; }
.tabbar button.on { color: var(--ink); font-weight: 600; }
.tabbar svg { width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linejoin: round; stroke-linecap: round; }
</style>
