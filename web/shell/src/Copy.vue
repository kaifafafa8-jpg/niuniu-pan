<script setup lang="ts">
import { ref } from 'vue'

const props = defineProps<{ text: string }>()
const label = ref('复制')
async function copy() {
  label.value = await navigator.clipboard.writeText(props.text).catch(older).then(() => '已复制', () => '复制失败')
}
// The WebView of an Android phone refuses the above before version 118. This way copies what is selected.
function older() {
  const field = document.body.appendChild(document.createElement('textarea'))
  field.value = props.text
  field.select()
  const done = document.execCommand('copy')
  field.remove()
  if (!done) throw new Error()
}
</script>

<template><button @click="copy">{{ label }}</button></template>
