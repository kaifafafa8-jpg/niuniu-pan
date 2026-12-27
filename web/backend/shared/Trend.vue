<script setup lang="ts">
import { ref, watch } from 'vue'
import { api, errorText } from './client'
import { bys, periodName, type By, type Figures } from './figures'
import FiguresTable from './Figures.vue'

// The figures of one KOL, period by period: for the KOL, and with extra columns for the admin.
const { path } = defineProps<{ path: string; extra?: { name: string; of: (f: Figures) => number }[] }>()
const by = ref<By>('day')
const answer = ref<{ name: string; items: (Figures & { from: string })[] }>()
const shown = ref<By>('day') // what answer is about
const error = ref('')

watch(by, async wanted => {
  error.value = ''
  try {
    const a = await api<NonNullable<typeof answer.value>>('GET', `${path}?by=${wanted}`)
    if (wanted !== by.value) return
    answer.value = a
    shown.value = wanted
  } catch (e) {
    error.value = errorText(e)
  }
}, { immediate: true })
</script>

<template>
  <section>
    <h2><slot>{{ answer?.name }}</slot></h2>
    <div class="choices"><button v-for="[key, name] in bys" :key="key" :class="{ on: by === key }" @click="by = key">按{{ name }}</button></div>
    <p v-if="error" class="err">{{ error }}</p>
    <FiguresTable v-if="answer" :rows="answer.items.map(f => ({ ...f, name: periodName(shown, f.from) }))" first="时间" :extra="extra" />
  </section>
</template>
