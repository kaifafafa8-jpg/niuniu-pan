<script setup lang="ts" generic="K extends string">
import Menu from './Menu.vue'

defineProps<{ items: Record<K, string> }>()
const sort = defineModel<K>({ required: true })
</script>

<template>
  <Menu class="sort" :label="`排序：${items[sort]}`" :items="items" :current="sort" @pick="sort = $event as K">
    {{ items[sort] }}<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M3 4.5 6 7.5l3-3" /></svg>
  </Menu>
</template>

<style>
.sort { display: flex; align-items: center; gap: 2px; height: 36px; color: var(--muted); font-size: 13px; }
.sort svg { width: 12px; height: 12px; fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linecap: round; stroke-linejoin: round; }
</style>
