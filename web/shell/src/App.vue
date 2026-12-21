<script setup lang="ts">
import { boot, relogin, state, type State } from './api'
import { notice } from './ui'

// Each state other than "ready" and "boot" is one sentence and at most one way out. The two without
// one wait for 「我的」 (switch user); until then the admin identifies the tester in person.
const screens: Partial<Record<State, { text: string; action?: [string, () => void] }>> = {
  network: { text: '网络异常', action: ['重试', boot] },
  busy: { text: '操作太频繁，请稍后再试', action: ['重试', boot] },
  kicked: { text: '账号已在其他设备登录', action: ['重新登录', relogin] },
  reset: { text: '登录已失效，请联系管理员' },
  banned: { text: '账号不可用，请联系管理员' },
}

boot()
</script>

<template>
  <RouterView v-if="state === 'ready'" />
  <div v-else class="screen">
    <p v-if="state === 'boot'" class="brand">牛牛网盘</p>
    <template v-else>
      <p>{{ screens[state]!.text }}</p>
      <button v-if="screens[state]!.action" class="primary" @click="screens[state]!.action![1]">
        {{ screens[state]!.action![0] }}
      </button>
    </template>
  </div>
  <p v-if="notice" class="notice" role="status">{{ notice }}</p>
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
button.plain { border: none; background: none; padding: 0; }
button:disabled { opacity: .4; }
select { font: inherit; color: var(--muted); }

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
/* The visible text is ours; the native select lies invisible on top of it, so tapping opens the
   phone's own picker. At 16px, iOS does not zoom in when it opens. */
.sort { position: relative; display: flex; align-items: center; gap: 2px; padding: 6px 0 6px 12px; }
.sort svg { width: 12px; height: 12px; fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linecap: round; stroke-linejoin: round; }
.sort select { position: absolute; top: 0; left: 0; width: 100%; height: 100%; opacity: 0; font-size: 16px; }

.screen {
  height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 20px;
  padding: 24px; text-align: center;
}
.brand { font: 600 24px/1.3 var(--serif); color: var(--muted); }

.notice {
  position: fixed; left: 50%; bottom: calc(var(--tabbar) + var(--bottom) + 16px); transform: translateX(-50%);
  z-index: 100; max-width: calc(100% - 48px); padding: 8px 16px; border-radius: 8px;
  background: var(--ink); color: var(--paper); font-size: 14px; text-align: center;
}
</style>
