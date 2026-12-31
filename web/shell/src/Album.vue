<script setup lang="ts">
import Front from './Front.vue'
import Menu from './Menu.vue'

// A folder in 网盘: its cover, as the top one of a stack, with the ⋯ on it. In the slot: the line under the name.
defineProps<{ name: string; cover: string | null; down?: boolean; items: Record<string, string>; danger?: string }>()
defineEmits<{ pick: [key: string] }>()
</script>

<template>
  <li>
    <div class="stack">
      <Front :cover="cover" :down="down" />
      <Menu class="more" label="更多" :items="items" :danger="danger" @pick="$emit('pick', $event)">
        <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
      </Menu>
    </div>
    <p class="name" :class="{ down }">{{ name }}{{ down ? '（已下架）' : '' }}</p>
    <p class="muted"><slot /></p>
  </li>
</template>

<style>
.albums { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 22px 14px; margin: 0; padding: 6px 12px 28px 20px; list-style: none; }
.albums li { min-width: 0; border-radius: 6px; cursor: pointer; }
.albums .name { display: -webkit-box; margin: 10px 8px 0 0; overflow: hidden; font-weight: 600; line-height: 1.4; overflow-wrap: break-word; -webkit-box-orient: vertical; -webkit-line-clamp: 2; }
.albums .name.down { opacity: .5; -webkit-line-clamp: none; } /* 已下架 is at its end */
.albums .muted { margin-top: 2px; }
.albums li:active .front { filter: brightness(.94); }
/* The edges of two more, behind the cover and to its right. */
.stack { position: relative; margin-right: 12px; }
.stack::before, .stack::after { content: ''; position: absolute; width: 40px; border-radius: 0 12px 12px 0; }
.stack::before { top: 9%; right: -11px; bottom: 9%; background: #ebe8de; }
.stack::after { top: 4.5%; right: -6px; bottom: 4.5%; background: #d9d5c9; }
.stack .front { z-index: 1; border-radius: 12px; }
/* Looks like the other buttons, only smaller. Around it is room for a finger. */
.stack .more { position: absolute; z-index: 1; top: 0; right: 0; }
.stack .more svg { box-sizing: content-box; width: 18px; height: 18px; padding: 4px 6px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); fill: var(--ink); }
.stack .more:active svg { background: var(--hover); }
/* 立即查看 and 查看资源 land here, and it fades by itself. */
.albums li.marked { animation: marked 4s ease-out; }
@keyframes marked { 0%, 60% { background: #f6e3d8; box-shadow: 0 0 0 6px #f6e3d8, 0 0 0 8px var(--clay); } }
</style>
