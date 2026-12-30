<script lang="ts">
// Seen since the app started: it opens by itself on the first look at 我的, but not a second time.
let seen = false
export const credentialSeen = () => seen
</script>

<script setup lang="ts">
import { me, ownCode, shownCode } from './api'
import { held } from './connect'
import Copy from './Copy.vue'
import { qrPath } from './qr'

seen = true
const code = ownCode()
const qr = qrPath(code)

// What the user has to keep, most likely as a picture of this screen. me is missing on the screen of a banned account.
const mail = held()?.mail
const rows = [
  ...(me.value ? [{ name: '用户 ID', text: me.value.id, use: '联系管理员时报这个' }] : []),
  { name: '恢复码', text: shownCode(code), use: '用来登录，不要给任何人' },
  ...(mail ? [{ name: '求助邮箱', text: mail, use: 'App 打不开时，发邮件到这里' }] : []),
]
</script>

<template>
  <div class="credential">
    <div v-for="r in rows" :key="r.name" class="field">
      <p class="muted">{{ r.name }}：{{ r.use }}</p>
      <p class="value"><span>{{ r.text }}</span><Copy :text="r.text" /></p>
    </div>
    <svg class="qr" :viewBox="`0 0 ${qr.size} ${qr.size}`" role="img" aria-label="恢复码的二维码"><path :d="qr.path" shape-rendering="crispEdges" /></svg>
  </div>
</template>

<style>
.credential { margin: 14px 20px 0; }
.field { padding: 10px 0; border-top: 1px solid var(--line); }
.value { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 16px; font-variant-numeric: tabular-nums; -webkit-user-select: text; user-select: text; }
.value span { min-width: 0; overflow-wrap: break-word; }
.value button { padding: 3px 12px; font-size: 13px; }
.qr { display: block; width: 176px; height: 176px; margin: 6px auto 0; border: 1px solid var(--line); border-radius: 10px; background: #fff; }
</style>
