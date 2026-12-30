<script setup lang="ts">
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { folderIcon, justBought, justSaved, tab, visit, type Tab } from '../ui'
import Discover from './Discover.vue'
import Drive from './Drive.vue'
import Me from './Me.vue'

// 发现 is showing a page that covers the tab bar, like a folder does here.
const covered = ref(false)

// 立即查看 and 查看资源. Not before what is open in 发现 has closed: its entries in the history lie above those from here.
const route = useRoute()
const router = useRouter()
watch([justSaved, justBought, covered, () => route.fullPath], () => {
  const open = covered.value || route.name === 'save' || route.query.sheet
  if (open || (!justSaved.value && !justBought.value) || route.path === `/bought/${justBought.value?.kid}`) return
  // Level by level: a page may lie over the folders of a KOL, and those over the tabs.
  if (route.path !== '/') history.state?.back ? router.back() : router.replace('/')
  else if (justBought.value) router.push(`/bought/${justBought.value.kid}`)
})

const tabs: { id: Tab; label: string; icon: string }[] = [
  { id: 'discover', label: '发现', icon: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18Zm3.5 5.5-2 5-5 2 2-5 5-2Z' },
  { id: 'drive', label: '网盘', icon: folderIcon },
  { id: 'me', label: '我的', icon: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm-7.5 8c.8-3.5 3.8-5.5 7.5-5.5s6.7 2 7.5 5.5' },
]
</script>

<template>
  <!-- The three tabs stay mounted; a hidden one keeps its state and scroll position. -->
  <Discover v-model:covered="covered" class="layer" :class="{ away: tab !== 'discover' && !(visit && covered), covered, over: visit && covered }" />
  <Drive class="layer pane" :class="{ off: tab !== 'drive' }" />
  <Me class="layer pane" :class="{ off: tab !== 'me' }" />

  <nav v-show="tab !== 'discover' || !covered" class="tabbar">
    <button v-for="t in tabs" :key="t.id" class="plain" :class="{ on: tab === t.id }" @click="tab = t.id">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="t.icon" /></svg>
      {{ t.label }}
    </button>
  </nav>

  <RouterView v-slot="{ Component }">
    <Transition name="sheet"><component :is="Component" v-if="route.name === 'save'" :key="String(route.params.id)" /></Transition>
    <component :is="Component" v-if="Component && route.name !== 'save'" :key="String(route.params.kid ?? route.params.fid)" />
  </RouterView>
</template>

<style>
.pane { bottom: calc(var(--tabbar) + var(--bottom)); }
.pane.off { visibility: hidden; }
/* Off the screen, not only invisible: a video in the iframe cannot tell that it is invisible. */
.away { visibility: hidden; transform: translateX(-200vw); }
/* 查看主页: over the folders, under the sheets. */
.layer.over { z-index: 30; }
.head { padding: calc(var(--top) + 20px) 20px 12px; }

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
