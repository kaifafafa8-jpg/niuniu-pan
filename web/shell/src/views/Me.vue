<script setup lang="ts">
import { watch } from 'vue'
import { useRouter } from 'vue-router'
import { me, refreshMe } from '../api'
import { credentialSeen } from '../Credential.vue'
import { nameOf, openSheet, returns, tab } from '../ui'

const router = useRouter()

// A payment can arrive while no sheet waits for it, so ask on every look, and when the user is back here after a long
// time. What is known stays until then.
watch([tab, returns], ([t]) => {
  if (t !== 'me') return
  refreshMe().catch(() => {})
  if (!credentialSeen()) openSheet(router, { sheet: 'account' })
})
</script>

<template>
  <section>
    <header class="head"><h1>我的</h1></header>
    <div class="who">
      <p class="who-name">{{ nameOf(me!.id) }}</p>
      <p>{{ me!.is_member ? `大会员剩余 ${me!.member_days_left} 天` : '你还不是网盘大会员' }}</p>
    </div>
    <button class="primary go" @click="openSheet(router, { sheet: 'buy' })">{{ me!.is_member ? '续费大会员' : '开通大会员' }}</button>
    <ul class="links">
      <li v-for="(text, sheet) in { account: '查看账号信息', switch: '切换账号' }" :key="sheet">
        <button class="plain" @click="openSheet(router, { sheet })">{{ text }}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m9 5 7 7-7 7" /></svg></button>
      </li>
    </ul>
  </section>
</template>

<style>
.who { margin: 8px 20px 0; }
.who-name { font: 600 20px/1.5 var(--serif); }
.links { margin: 28px 0 0; padding: 0; border-top: 1px solid var(--line); list-style: none; }
.links li { border-bottom: 1px solid var(--line); }
.links button { display: flex; align-items: center; justify-content: space-between; width: 100%; height: 56px; padding: 0 16px 0 20px; border-radius: 0; }
.links button:active { background: var(--hover); }
.links svg { width: 20px; height: 20px; fill: none; stroke: var(--muted); stroke-width: 1.5; stroke-linecap: round; stroke-linejoin: round; }
</style>
