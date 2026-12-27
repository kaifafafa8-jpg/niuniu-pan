<script setup lang="ts">
import { ref } from 'vue'

const props = defineProps<{ text: string }>()
const label = ref('复制')
async function copy() {
  label.value = await navigator.clipboard.writeText(props.text).then(() => '已复制', () => '复制失败')
}
</script>

<template><button @click="copy">{{ label }}</button></template>
