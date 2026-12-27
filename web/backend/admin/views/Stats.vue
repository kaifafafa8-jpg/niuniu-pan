<script setup lang="ts">
import { ref, watch } from 'vue'
import { api, errorText } from '../../shared/client'
import { bys, periodName, type By, type Figures } from '../../shared/figures'
import FiguresTable from '../../shared/Figures.vue'
import { gradeColumns } from '../../shared/grades'

const by = ref<By>('day')
const back = ref(0) // 0 is the running day, week or month, 1 the one before
const answer = ref<{ by: By; from: string; items: (Figures & { id: string; name: string })[] }>()
const error = ref('')

watch([by, back], async ([period, n]) => {
  error.value = ''
  try {
    const a = await api<Omit<NonNullable<typeof answer.value>, 'by'>>('GET', `/stats?by=${period}&back=${n}`)
    if (period === by.value && n === back.value) answer.value = { ...a, by: period }
  } catch (e) {
    error.value = errorText(e)
  }
}, { immediate: true })
</script>

<template>
  <section>
    <h2>KOL 复盘</h2>
    <div class="row">
      <div class="choices"><button v-for="[key, name] in bys" :key="key" :class="{ on: by === key }" @click="by = key, back = 0">按{{ name }}</button></div>
      <button @click="back++">上一{{ bys.find(b => b[0] === by)![1] }}</button>
      <button :disabled="!back" @click="back--">下一{{ bys.find(b => b[0] === by)![1] }}</button>
      <b v-if="answer">{{ periodName(answer.by, answer.from) }}</b>
    </div>
    <p v-if="error" class="err">{{ error }}</p>
    <FiguresTable v-if="answer" :rows="answer.items.map(k => ({ ...k, to: `/stats/${k.id}` }))" first="KOL（点开看每天的变化）" :extra="gradeColumns" />
  </section>
</template>
