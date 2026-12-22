<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

// A post can be 2000 characters long and has no page of its own, so long text folds in the feed. It does not
// fold back: on an iPhone the list would jump on by the height that goes.
defineProps<{ text: string }>()
const el = ref<HTMLElement>()
const long = ref(false)
const open = ref(false)
// Measured again when the width changes: a phone turned upright makes more lines of it.
const observer = new ResizeObserver(() => (long.value = el.value!.scrollHeight > el.value!.clientHeight + 1))
onMounted(() => observer.observe(el.value!))
onBeforeUnmount(() => observer.disconnect())
</script>

<template>
  <p ref="el" class="words" :class="{ open }">{{ text }}</p>
  <button v-if="long" class="plain fold" @click="open = true">展开</button>
</template>

<style>
.words { overflow: hidden; display: -webkit-box; -webkit-line-clamp: 6; -webkit-box-orient: vertical; white-space: pre-wrap; overflow-wrap: break-word; }
.words.open { display: block; }
.fold { padding: 4px 12px 4px 0; color: var(--muted); }
</style>
