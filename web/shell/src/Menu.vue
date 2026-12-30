<script setup lang="ts">
import { ref } from 'vue'

// A button that opens a small list next to itself. Used for sorting (current is ticked) and for the ⋯
// of a folder. The system's own picker looks different on every phone and dims the page.
defineOptions({ inheritAttrs: false })
const props = defineProps<{ items: Record<string, string>; label: string; current?: string; danger?: string }>()
const emit = defineEmits<{ pick: [key: string] }>()

// Placed under the button, or above it when the screen has no room left below.
const style = ref<Record<string, string> | null>(null)
function open(e: MouseEvent) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const right = `${innerWidth - r.right}px`
  const height = Object.keys(props.items).length * 44 + 10
  style.value = r.bottom + height > innerHeight - 16
    ? { right, bottom: `${innerHeight - r.top}px` }
    : { right, top: `${r.bottom}px` }
}
function pick(key: string) {
  style.value = null
  emit('pick', key)
}
</script>

<template>
  <button class="plain" v-bind="$attrs" :aria-label="label" @click.stop="open"><slot /></button>
  <Teleport to="body">
    <!-- Goes a moment later than the list: the second half of a double tap must not hit the row below. -->
    <Transition :duration="300"><div v-if="style" class="menu-away" @click="style = null" /></Transition>
    <ul v-if="style" class="menu" :style="style">
      <li v-for="(text, key) in items" :key="key">
        <button class="plain" :class="{ danger: key === danger, on: key === current }" @click="pick(String(key))">
          {{ text }}
          <svg v-if="key === current" viewBox="0 0 16 16" aria-hidden="true"><path d="m3 8.5 3.2 3.2L13 5" /></svg>
        </button>
      </li>
    </ul>
  </Teleport>
</template>

<style>
.menu-away { position: fixed; inset: 0; z-index: 50; }
.menu {
  position: fixed; z-index: 51; min-width: 148px; margin: 0; padding: 4px; list-style: none;
  border: 1px solid var(--line); border-radius: 10px; background: var(--surface); box-shadow: 0 6px 24px rgba(31, 30, 29, .1);
}
.menu button { display: flex; align-items: center; justify-content: space-between; width: 100%; height: 44px; padding: 0 12px; border-radius: 7px; font-size: 15px; }
.menu button:active { background: var(--hover); }
.menu button.on { font-weight: 600; }
.menu svg { width: 16px; height: 16px; fill: none; stroke: var(--accent); stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
.danger { color: var(--danger); }
</style>
