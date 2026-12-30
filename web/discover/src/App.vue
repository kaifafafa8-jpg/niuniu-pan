<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import { send } from './shell'
import { notice } from './ui'
import { video } from './viewer'
import VideoViewer from './views/VideoViewer.vue'

// Only the feed itself has the shell's tab bar under it.
const route = useRoute()
const covering = computed(() => route.name === 'kol' || route.query.view !== undefined)
watch(covering, on => send({ type: 'cover', on }))
</script>

<template>
  <RouterView />
  <VideoViewer v-if="video" v-bind="video" />
  <p v-if="notice" class="notice" role="status">{{ notice }}</p>
</template>

<style>
/* The look of the shell (web/shell/src/App.vue), which this page sits in. */
:root {
  --paper: #faf9f5;
  --surface: #fff;
  --ink: #1f1e1d;
  --muted: #73726c;
  --line: #e5e2d9;
  --hover: #f0eee6;
  --clay: #c6613f;
  --pay: #178450;
  --serif: ui-serif, 'Songti SC', 'Noto Serif CJK SC', 'Source Han Serif SC', Georgia, serif;
  --top: env(safe-area-inset-top, 0px);
  --bottom: env(safe-area-inset-bottom, 0px);
  /* The iframe is as high as the screen and the shell's 56px tab bar lies over its lower end. */
  --under: calc(56px + var(--bottom));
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
button.plain:active { background: none; }

.layer { position: fixed; top: 0; bottom: 0; left: 0; right: 0; margin: 0 auto; max-width: 480px; background: var(--paper); }
@media (min-width: 481px) {
  .layer { border-left: 1px solid var(--line); border-right: 1px solid var(--line); }
}
.muted { color: var(--muted); font-size: 13px; }
.load-error { display: flex; align-items: center; justify-content: center; gap: 12px; margin: 16px; padding: 10px; border: 1px solid var(--line); border-radius: 8px; color: var(--muted); font-size: 14px; }
.load-error button { padding: 4px 12px; font-size: 13px; }

.spin { width: 28px; height: 28px; border: 2px solid rgba(255, 255, 255, .35); border-top-color: #fff; border-radius: 50%; animation: spin .8s linear infinite; }
.spin.dark { width: 20px; height: 20px; border-color: var(--line); border-top-color: var(--muted); }
.spin.still { animation: none; }
@keyframes spin { to { transform: rotate(360deg); } }

.disc {
  position: absolute; left: 50%; top: 50%; width: 52px; height: 52px; margin: -26px; pointer-events: none;
  display: flex; align-items: center; justify-content: center; border-radius: 50%; background: rgba(31, 30, 29, .55);
}
.tri { margin-left: 3px; border-style: solid; border-color: transparent transparent transparent #fff; border-width: 10px 0 10px 16px; }

/* The ✕ of both viewers. On its own dark ground, or it is lost on a white picture. */
.viewer .shut svg, .pswp__button--close svg { width: 32px; height: 32px; padding: 5px; border-radius: 50%; background: rgba(0, 0, 0, .4); fill: none; stroke: #fff; stroke-width: 1.9; stroke-linecap: round; }
/* The button of the post in both viewers: under the picture, over the bar of the video. Its shadow is for a white picture. */
.get-over, .pswp .pswp__button--get { width: auto; height: 44px; padding: 0 28px; border: none; border-radius: 22px; background: var(--paper); color: var(--ink); font-size: 15px; font-weight: 600; line-height: 44px; box-shadow: 0 2px 16px rgba(0, 0, 0, .35); }
.get-over[data-look='pay'], .pswp .pswp__button--get[data-look='pay'] { background: var(--pay); color: #fff; }
.get-over[data-look='go'], .pswp .pswp__button--get[data-look='go'] { background: rgba(31, 30, 29, .55); box-shadow: inset 0 0 0 1px rgba(255, 255, 255, .8); color: #fff; }
.pswp .pswp__button--get { position: absolute; left: 50%; bottom: max(24px, var(--bottom)); transform: translateX(-50%); }
/* PhotoSwipe, with its ✕ where the video viewer has it. */
.pswp__top-bar { top: var(--top); align-items: center; height: 56px; }
.pswp .pswp__counter { height: 24px; margin: 0 0 0 16px; padding: 0 10px; border-radius: 12px; background: rgba(0, 0, 0, .4); line-height: 24px; text-shadow: none; }
.pswp .pswp__button--close { display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; margin-right: 8px; }

.notice {
  position: fixed; left: 50%; bottom: calc(var(--under) + 16px); transform: translateX(-50%);
  z-index: 100; max-width: calc(100% - 48px); padding: 8px 16px; border-radius: 8px;
  background: var(--ink); color: var(--paper); font-size: 14px; text-align: center;
}
</style>
