<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import type { Login } from '../types'

const { login } = defineProps<{ login: Login }>()
defineEmits<{ close: [] }>()
const dialog = useTemplateRef('dialog')
const copied = ref(false)
onMounted(() => dialog.value!.showModal())

const text = `登录地址：${login.url}\n账号：${login.account}\n临时密码：${login.password}`
async function copy() {
  await navigator.clipboard.writeText(text)
  copied.value = true
}
</script>

<template>
  <dialog ref="dialog" @close="$emit('close')">
    <h3>把这些发给对方</h3>
    <pre>{{ text }}</pre>
    <p class="muted">临时密码只管第一次登录：对方要设自己的密码，再用手机绑定二步验证，绑定好它就作废。关掉这个窗口就看不到它了，没来得及复制就再重置一次。</p>
    <p class="row"><button class="primary" @click="copy">{{ copied ? '已复制' : '复制' }}</button><button @click="dialog!.close()">关闭</button></p>
  </dialog>
</template>

<style>
dialog pre { margin: 0 0 12px; padding: 14px 16px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); font: 14px/1.9 ui-monospace, Menlo, Consolas, monospace; white-space: pre-wrap; user-select: all; }
</style>
