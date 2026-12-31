<script lang="ts">
import { shallowRef, useTemplateRef, watch } from 'vue'
import { useRoute } from 'vue-router'

// The questions of the three back offices, in a dialog of their own and never in one of the browser.
interface Question { title: string; text?: string; yes: string; red?: boolean; field?: { name: string; value: string; max: number; pattern?: string; rule?: string } }
const asked = shallowRef<Question & { answer: (text?: string) => void }>()
const ask = (q: Question) => new Promise<string | undefined>(answer => (asked.value = { ...q, answer }))

// red: for a button that deletes.
export const sure = async (title: string, text: string, yes: string, red = false) => (await ask({ title, text, yes, red })) !== undefined
// Gives the new name, or nothing where it stays as it was.
// pattern and rule: what else than any words at all it has to be, and how to say so.
export async function rename(title: string, name: string, value: string, max: number, more: { text?: string; pattern?: string; rule?: string } = {}) {
  const { text: said, ...field } = more
  const text = await ask({ title, text: said, yes: '保存', field: { name, value, max, ...field } })
  return text === value ? undefined : text
}
</script>

<script setup lang="ts">
const dialog = useTemplateRef('dialog')
const input = useTemplateRef('input')
watch(asked, q => {
  if (!q) return
  dialog.value!.showModal()
  input.value?.select()
}, { flush: 'post' })
const route = useRoute()
watch(() => route.path, () => dialog.value!.close()) // it was about the page before
function yes() {
  asked.value!.answer(input.value?.value.trim() ?? '')
  dialog.value!.close()
}
function closed() {
  asked.value!.answer() // changes nothing after a yes
  asked.value = undefined
}
</script>

<template>
  <dialog ref="dialog" class="ask" aria-labelledby="ask-title" @close="closed">
    <form v-if="asked" @submit.prevent="yes">
      <h3 id="ask-title">{{ asked.title }}</h3>
      <p v-if="asked.text">{{ asked.text }}</p>
      <input v-if="asked.field" ref="input" :value="asked.field.value" type="text" :aria-label="asked.field.name" :maxlength="asked.field.max" required :pattern="asked.field.pattern ?? '.*\\S.*'" :data-rule="asked.field.rule" />
      <!-- Enter goes ahead with a name, and with nothing else. -->
      <p class="row">
        <button :class="asked.red ? 'red' : 'primary'">{{ asked.yes }}</button>
        <button type="button" :autofocus="!asked.field" @click="dialog!.close()">取消</button>
      </p>
    </form>
  </dialog>
</template>
