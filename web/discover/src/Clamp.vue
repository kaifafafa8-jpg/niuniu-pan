<script setup lang="ts">
import { onMounted, ref } from 'vue'

// A post can be 2000 characters long and has no page of its own, so long text folds in the feed.
defineProps<{ text: string }>()
const el = ref<HTMLElement>()
const long = ref(false)
const open = ref(false)
onMounted(() => (long.value = el.value!.scrollHeight > el.value!.clientHeight + 1))
</script>

<template>
  <p ref="el" class="words" :class="{ open }">{{ text }}</p>
  <button v-if="long" class="plain fold" @click="open = !open">{{ open ? '收起' : '展开' }}</button>
</template>

<style>
.words { overflow: hidden; display: -webkit-box; -webkit-line-clamp: 6; -webkit-box-orient: vertical; white-space: pre-wrap; overflow-wrap: anywhere; }
.words.open { display: block; }
.fold { padding: 4px 12px 4px 0; color: var(--muted); }
</style>
