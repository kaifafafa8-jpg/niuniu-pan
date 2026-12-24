<script lang="ts">
// Seen since the app started: it opens by itself on the first look at 我的, but not a second time.
let seen = false
export const credentialSeen = () => seen
</script>

<script setup lang="ts">
import { ref } from 'vue'
import { me, ownCode } from './api'
import { qrPath } from './qr'

seen = true
const code = ownCode()
const qr = qrPath(code)

// What the user has to keep. me is missing on the screen of a banned account.
const rows = [
  ...(me.value ? [{ name: '用户 ID', text: me.value.id, use: '联系管理员时报这个' }] : []),
  { name: '恢复码', text: code.match(/.{1,4}/g)!.join('-'), use: '用来登录，不要给任何人' },
]
const copied = ref<Record<string, string>>({})
async function copy({ name, text }: { name: string; text: string }) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value[name] = '已复制'
  } catch {
    copied.value[name] = '复制失败'
  }
}
</script>

<template>
  <div class="credential">
    <div v-for="r in rows" :key="r.name" class="field">
      <p class="muted">{{ r.name }}：{{ r.use }}</p>
      <p class="value">{{ r.text }}<button @click="copy(r)">{{ copied[r.name] ?? '复制' }}</button></p>
    </div>
    <svg class="qr" :viewBox="`0 0 ${qr.size} ${qr.size}`" role="img" aria-label="恢复码的二维码"><path :d="qr.path" shape-rendering="crispEdges" /></svg>
  </div>
</template>

<style>
.credential { margin: 14px 20px 0; }
.field { padding: 10px 0; border-top: 1px solid var(--line); }
.value { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 16px; font-variant-numeric: tabular-nums; -webkit-user-select: text; user-select: text; }
.value button { padding: 3px 12px; font-size: 13px; }
.qr { display: block; width: 176px; height: 176px; margin: 6px auto 0; border: 1px solid var(--line); border-radius: 10px; background: #fff; }
</style>
