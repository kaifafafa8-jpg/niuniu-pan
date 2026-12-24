<script setup lang="ts">
// Slides up from the bottom over the page. The ×, a tap beside it and the phone's back key all close it.
defineEmits<{ close: [] }>()
</script>

<template>
  <div class="cloth" @click.self="$emit('close')">
    <section class="sheet" role="dialog" aria-modal="true">
      <button class="plain shut" aria-label="关闭" @click="$emit('close')"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" /></svg></button>
      <slot />
    </section>
  </div>
</template>

<style>
.cloth { position: fixed; inset: 0; z-index: 40; background: rgba(31, 30, 29, .36); }
.sheet {
  position: absolute; left: 0; right: 0; bottom: 0; margin: 0 auto; max-width: 480px; max-height: 100%; overflow-y: auto;
  padding: 24px 0 calc(var(--bottom) + 16px); border-radius: 16px 16px 0 0; background: var(--paper);
}
.sheet-enter-active, .sheet-leave-active { transition: background-color .25s; }
/* The second half of a double tap on what opened it would close it again. */
.sheet-enter-active { pointer-events: none; }
.sheet-enter-from, .sheet-leave-to { background-color: transparent; }
.sheet-enter-active .sheet, .sheet-leave-active .sheet { transition: transform .25s cubic-bezier(.2, .8, .3, 1); }
.sheet-enter-from .sheet, .sheet-leave-to .sheet { transform: translateY(100%); }

.sheet h2 { margin: 0 52px 2px 20px; font: 600 19px/1.4 var(--serif); overflow-wrap: break-word; }
.sheet > .muted { margin: 0 20px; font-size: 14px; }
.shut { position: absolute; top: 14px; right: 8px; display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; }
.shut svg { width: 22px; height: 22px; fill: none; stroke: var(--muted); stroke-width: 1.7; stroke-linecap: round; }
.sheet > .err { margin: 12px 20px 0; text-align: center; }
/* The wide button across the bottom of a sheet. */
.go { display: flex; align-items: center; justify-content: center; gap: 8px; width: calc(100% - 40px); height: 48px; margin: 18px 20px 0; font-size: 16px; font-weight: 600; }
</style>
