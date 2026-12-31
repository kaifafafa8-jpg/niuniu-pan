<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ask, me, order, result, state, type State } from './api'
import { boot, lookAgain, relogin, trouble } from './connect'
import Lost from './Lost.vue'
import { notice, openSheet } from './ui'
import Account from './views/Account.vue'
import Purchase from './views/Purchase.vue'
import Switch from './views/Switch.vue'

const router = useRouter()
const route = useRoute()

// Each state other than "ready" and "boot" is one sentence and one way out. After an admin's reset, 切换账号
// is where the new recovery code goes in. It lies on the first page, not on a folder of the account that is left.
const toSwitch = () => route.query.sheet === 'switch' || // a second tap
  router.replace('/').then(() => openSheet(router, { sheet: 'switch' }))
const screens: Partial<Record<State, { text: string; action: [string, () => void] }>> = {
  network: { text: '网络异常', action: ['重试', boot] },
  busy: { text: '操作太频繁，请稍后再试', action: ['重试', boot] },
  kicked: { text: '账号已在其他设备登录', action: ['重新登录', relogin] },
  reset: { text: '登录已失效，请联系管理员', action: ['切换账号', toSwitch] },
  banned: { text: '账号不可用，请联系管理员', action: ['切换账号', toSwitch] },
}

// The sheets lie over whatever is open, and stay up while a switch of account builds the pages below anew. No switch
// while a login may still be on its way: its answer, about the account before, would undo it.
const sheet = computed(() =>
  state.value === 'ready' ? { buy: Purchase, account: Account, switch: Switch }[String(route.query.sheet)]
  : !['boot', 'network'].includes(state.value) && route.query.sheet === 'switch' ? Switch : undefined)

// The app was stopped, or thrown out, in the middle of a payment: go on waiting for it.
watch(state, async s => {
  await router.isReady()
  if (s === 'ready' && order.value && !order.value.left && route.query.sheet !== 'buy') openSheet(router, { sheet: 'buy' })
  look()
})

// An order is asked about until there is an answer, whether or not its sheet is still open, and the sheet
// comes up again for the answer. Not over another sheet or a film, though (.covered: one in 发现): then not even
// the question is asked, because an answer that is not shown yet is lost when the app is stopped.
const free = () => !route.params.vid && !document.querySelector('[aria-modal], .covered')
async function look() {
  if (state.value !== 'ready' || document.visibilityState !== 'visible') return
  if (!result.value && (free() || route.query.sheet === 'buy')) await ask().catch(() => {})
  if (result.value && free()) openSheet(router, { sheet: 'buy' })
}
setInterval(look, 3000)
document.addEventListener('visibilitychange', () => {
  look() // back from paying
  if (document.visibilityState === 'visible') lookAgain()
})

boot()
</script>

<template>
  <!-- Another account: everything anew. -->
  <RouterView v-if="state === 'ready'" :key="me!.id" />
  <div v-else class="screen">
    <p v-if="state === 'boot'" class="brand">牛牛网盘</p>
    <template v-else>
      <p>{{ screens[state]!.text }}</p>
      <button class="primary" @click="screens[state]!.action[1]">{{ screens[state]!.action[0] }}</button>
    </template>
  </div>
  <Transition name="sheet"><component :is="sheet" v-if="sheet" /></Transition>
  <!-- The page stays below it, for when the drive answers. -->
  <div v-if="trouble" class="screen over">
    <template v-if="trouble === 'connecting'"><i class="spin" /><p>连接中，请稍候...</p></template>
    <Lost v-else />
  </div>
  <p v-if="notice && state === 'ready'" class="notice" role="status">{{ notice }}</p>
</template>

<style>
:root {
  --paper: #faf9f5;
  --surface: #fff;
  --ink: #1f1e1d;
  --muted: #73726c;
  --line: #e5e2d9;
  --hover: #f0eee6;
  --clay: #c6613f;
  --pay: #4275bd;
  --danger: #b53333;
  --serif: ui-serif, 'Songti SC', 'Noto Serif CJK SC', 'Source Han Serif SC', Georgia, serif;
  --tabbar: 56px;
  --top: env(safe-area-inset-top, 0px);
  --bottom: env(safe-area-inset-bottom, 0px);
}
* { box-sizing: border-box; -webkit-tap-highlight-color: transparent; }
html, body, #app { height: 100%; overflow: hidden; }
body {
  margin: 0; color: var(--ink); background: var(--paper);
  font: 15px/1.5 -apple-system, 'PingFang SC', 'Microsoft YaHei', system-ui, sans-serif;
  -webkit-text-size-adjust: 100%;
}
:focus-visible { outline: 2px solid var(--clay); outline-offset: 2px; }
p { margin: 0; }
h1 { margin: 0; font: 600 22px/1.3 var(--serif); letter-spacing: -0.01em; }

button {
  padding: 8px 18px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface);
  color: var(--ink); font: inherit; line-height: 1.4; cursor: pointer; white-space: nowrap; touch-action: manipulation;
}
button:active { background: var(--hover); }
button.primary { background: var(--ink); border-color: var(--ink); color: var(--paper); }
button.primary:active { background: #000; }
/* Whatever leads to a payment. The same colour under the posts in 发现. */
button.pay { background: var(--pay); border-color: var(--pay); color: #fff; }
button.pay:active { background: var(--pay); filter: brightness(.85); }
button.plain { border: none; background: none; padding: 0; }
button:disabled { opacity: .4; }

/* Every page is a fixed layer with its own scroll; the body never scrolls. A sub-page covers the page
   below it, which stays rendered and keeps its scroll position. On a wide screen the app is one
   phone-width column. */
.layer {
  position: fixed; top: 0; bottom: 0; left: 0; right: 0; margin: 0 auto; max-width: 480px;
  overflow-y: auto; background: var(--paper);
}
@media (min-width: 481px) {
  .layer { border-left: 1px solid var(--line); border-right: 1px solid var(--line); }
}

.muted { color: var(--muted); font-size: 13px; }
.err { color: var(--danger); font-size: 13px; }
.loading { padding: 40px 20px; text-align: center; color: var(--muted); }
.load-error { display: flex; align-items: center; justify-content: center; gap: 12px; margin: 8px 20px; padding: 10px; border: 1px solid var(--line); border-radius: 8px; color: var(--muted); font-size: 14px; }
.load-error button { padding: 4px 12px; font-size: 13px; }

.toolbar { display: flex; align-items: center; justify-content: space-between; padding: 4px 20px 8px; color: var(--muted); font-size: 13px; }

.backdrop { position: fixed; inset: 0; z-index: 50; background: rgba(31, 30, 29, .36); display: flex; align-items: center; justify-content: center; padding: 24px; }
.dialog { width: 100%; max-width: 320px; padding: 22px 20px 16px; border-radius: 12px; background: var(--surface); }
.dialog-title { margin-bottom: 8px; font: 600 17px/1.4 var(--serif); overflow-wrap: break-word; }
.dialog .muted { font-size: 14px; line-height: 1.6; }
.dialog .err { margin-top: 8px; }
.actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 20px; }

.spin { width: 28px; height: 28px; border: 2px solid rgba(255, 255, 255, .35); border-top-color: #fff; border-radius: 50%; animation: spin .8s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }

.screen {
  height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 20px;
  padding: 24px; text-align: center;
}
.screen.over { position: fixed; inset: 0; z-index: 60; background: var(--paper); }
.over .spin { border-color: var(--line); border-top-color: var(--ink); }
.brand { font: 600 24px/1.3 var(--serif); color: var(--muted); }

.notice {
  position: fixed; left: 50%; bottom: calc(var(--tabbar) + var(--bottom) + 16px); transform: translateX(-50%);
  z-index: 100; width: max-content; max-width: calc(100% - 48px); padding: 8px 16px; border-radius: 8px;
  background: var(--ink); color: var(--paper); font-size: 14px; text-align: center;
}
</style>
