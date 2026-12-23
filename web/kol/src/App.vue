<script setup lang="ts">
import { logout } from './api'
</script>

<template>
  <div v-if="$route.path !== '/login'" class="shell">
    <nav>
      <p class="brand">牛牛网盘<span>KOL 后台</span></p>
      <RouterLink to="/" exact-active-class="on">基本资料</RouterLink>
      <RouterLink to="/folders" :class="{ on: $route.path.startsWith('/folders') }">文件</RouterLink>
      <RouterLink to="/posts" active-class="on">帖子</RouterLink>
      <button class="quiet" @click="logout">退出登录</button>
    </nav>
    <main><RouterView :key="$route.path" /></main>
  </div>
  <main v-else><RouterView /></main>
</template>

<style>
:root {
  --paper: #faf9f5;
  --surface: #fff;
  --ink: #1f1e1d;
  --muted: #73726c;
  --line: #e5e2d9;
  --clay: #c6613f;
  --danger: #b53333;
  --serif: ui-serif, 'Songti SC', 'Noto Serif CJK SC', 'Source Han Serif SC', Georgia, serif;
}
* { box-sizing: border-box; }
body { margin: 0; font: 14px/1.65 -apple-system, 'PingFang SC', 'Microsoft YaHei', system-ui, sans-serif; color: var(--ink); background: var(--paper); }
a { color: inherit; text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 3px; }
a:hover { text-decoration-color: var(--ink); }
:focus-visible { outline: 2px solid var(--clay); outline-offset: 2px; }

.shell { display: flex; min-height: 100vh; }
nav { width: 208px; flex: none; padding: 28px 16px; border-right: 1px solid var(--line); display: flex; flex-direction: column; gap: 2px; }
.brand { margin: 0 8px 24px; font: 600 17px/1.3 var(--serif); }
.brand span { display: block; margin-top: 2px; font: 400 12px/1.6 -apple-system, 'PingFang SC', system-ui, sans-serif; color: var(--muted); }
nav a { padding: 6px 8px; border-radius: 6px; text-decoration: none; color: var(--muted); }
nav a:hover { background: #f0eee6; color: var(--ink); }
nav a.on { background: #f0eee6; color: var(--ink); font-weight: 600; }
nav button.quiet { margin-top: auto; text-align: left; padding: 6px 8px; }
/* No max width: on a 2K or 4K screen the lists use the whole width. Forms keep a readable length. */
.shell main { flex: 1; min-width: 0; padding: 40px 48px 80px; }
form { max-width: 720px; }

section { margin-bottom: 48px; }
h2 { margin: 0 0 20px; font: 600 26px/1.25 var(--serif); letter-spacing: -0.01em; }
h3 { margin: 0 0 12px; font: 600 18px/1.3 var(--serif); }
label { display: block; margin: 16px 0 6px; color: var(--muted); font-size: 13px; }
input[type=text], input[type=password], textarea, select {
  width: 100%; padding: 8px 10px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--ink); font: inherit;
}
input[type=text]:hover, input[type=password]:hover, textarea:hover, select:hover { border-color: #cfcbbf; }
textarea { min-height: 112px; resize: vertical; }

button, .btn { display: inline-block; padding: 6px 14px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--ink); font: inherit; line-height: 1.5; cursor: pointer; white-space: nowrap; }
button:not(:disabled):hover, .btn:hover { border-color: var(--ink); }
button.primary, .btn.primary { background: var(--ink); border-color: var(--ink); color: var(--paper); }
button.primary:not(:disabled):hover, .btn.primary:hover { background: #000; }
button:disabled { opacity: .4; cursor: not-allowed; }
button.quiet, .btn.quiet { border: none; background: none; padding: 0; color: var(--muted); text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 3px; }
button.quiet:hover, .btn.quiet:hover { color: var(--ink); }
.btn { position: relative; margin: 0; font-size: 14px; }
/* A file input inside a label.btn: out of sight but still reachable by keyboard. */
.btn input[type=file] { position: absolute; width: 1px; height: 1px; opacity: 0; margin: 0; }
.btn:has(input:focus-visible) { outline: 2px solid var(--clay); outline-offset: 2px; }

.row { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; }
.row > input[type=text] { flex: 1; min-width: 200px; }
.choice { display: inline-flex; gap: 6px; align-items: center; margin: 0 16px 0 0; color: var(--ink); font-size: 14px; }
.muted { color: var(--muted); font-size: 13px; }
.err { color: var(--danger); } /* after .muted: a small note that is an error stays red */
.back { display: inline-block; margin-bottom: 12px; color: var(--muted); font-size: 13px; }

table { width: 100%; border-collapse: collapse; margin-top: 20px; font-variant-numeric: tabular-nums; }
th, td { text-align: left; padding: 10px 16px 10px 0; border-bottom: 1px solid var(--line); vertical-align: top; white-space: nowrap; }
/* Only free text wraps; statuses, sizes and times stay on one line. The text column takes the spare width
   but never less than 14em: when the window is too narrow, the table scrolls sideways (.scroll) instead of
   wrapping a title one character per line. */
td.wrap { white-space: normal; overflow-wrap: anywhere; width: 100%; min-width: 14em; }
.scroll { overflow-x: auto; }
/* A hint under a status may wrap, so one unfinished upload does not widen the status column of every row. */
td .note { white-space: normal; min-width: 6em; }
th { color: var(--muted); font-weight: 400; font-size: 13px; }
tr:hover td { background: #f5f3ec; }
td.actions { white-space: nowrap; text-align: right; padding-right: 0; }
td.actions button { margin-left: 6px; padding: 3px 10px; font-size: 13px; }
.empty { margin-top: 20px; padding: 32px; border: 1px dashed var(--line); border-radius: 8px; color: var(--muted); text-align: center; }
.tag { display: inline-block; padding: 0 8px; border: 1px solid var(--line); border-radius: 999px; font-size: 12px; line-height: 20px; color: var(--muted); }
.pin { margin-right: 8px; border-color: var(--clay); color: var(--clay); }
.media { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 12px; }
.media figure { position: relative; margin: 0; }
.media img, .media video, .media .add { width: 96px; height: 96px; border: 1px solid var(--line); border-radius: 6px; }
.media img, .media video { display: block; object-fit: cover; background: #f0eee6; }
.media figcaption { width: 96px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.media figure button { position: absolute; top: 4px; right: 4px; width: 24px; height: 24px; padding: 0; border: none; border-radius: 50%; background: rgba(31, 30, 29, .7); color: #fff; font-size: 12px; line-height: 24px; }
.media .add { display: grid; place-items: center; border-style: dashed; color: var(--muted); }
dialog { width: min(640px, calc(100vw - 32px)); max-height: calc(100vh - 48px); padding: 28px 32px; overflow-y: auto; border: 1px solid var(--line); border-radius: 12px; background: var(--paper); color: var(--ink); }
dialog::backdrop { background: rgba(31, 30, 29, .4); }
.thumb { width: 56px; height: 56px; object-fit: cover; border: 1px solid var(--line); border-radius: 6px; display: block; }
.cover { width: 96px; aspect-ratio: 16 / 9; display: grid; place-items: center; overflow: hidden; border: 1px solid var(--line); border-radius: 6px; background: #f0eee6; color: var(--muted); }
.cover.small { width: 64px; flex: none; }
.cover img { width: 100%; height: 100%; object-fit: cover; display: block; }
td.actions .btn { margin-left: 6px; padding: 3px 10px; font-size: 13px; }
.sortlist { list-style: none; margin: 20px 0 0; padding: 0; border-top: 1px solid var(--line); }
.sortlist.dragging { user-select: none; -webkit-user-select: none; cursor: grabbing; }
.sortlist li { display: flex; align-items: center; gap: 12px; padding: 8px 0; border-bottom: 1px solid var(--line); background: var(--paper); }
.sortlist li.lifted { background: var(--surface); box-shadow: 0 2px 10px rgba(31, 30, 29, .12); position: relative; }
.sortlist .title { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.handle { display: grid; place-items: center; width: 32px; height: 32px; flex: none; color: var(--muted); cursor: grab; touch-action: none; border-radius: 6px; }
.handle:hover { background: #f0eee6; color: var(--ink); }
.handle.off { opacity: .4; cursor: not-allowed; }
.avatar { width: 88px; height: 88px; border-radius: 50%; object-fit: cover; border: 1px solid var(--line); background: #f0eee6; flex: none; }
progress { width: 120px; height: 4px; vertical-align: middle; appearance: none; border: none; background: var(--line); border-radius: 2px; overflow: hidden; }
progress::-webkit-progress-bar { background: var(--line); }
progress::-webkit-progress-value { background: var(--ink); }
progress::-moz-progress-bar { background: var(--ink); }

.login { max-width: 340px; margin: 14vh auto 0; padding: 0 20px; }

@media (max-width: 1360px) {
  td.narrow { white-space: normal; min-width: 7em; } /* so that the buttons of a post stay on the screen down to 1024px */
  td.many { white-space: normal; min-width: 11em; } /* four buttons, two by two */
  td.many button { margin-bottom: 6px; }
}
@media (max-width: 720px) {
  .shell { display: block; }
  nav { width: auto; flex-direction: row; align-items: center; padding: 12px 16px; border-right: none; border-bottom: 1px solid var(--line); overflow-x: auto; }
  .brand { margin: 0 12px 0 0; white-space: nowrap; }
  .brand span { display: none; }
  nav button.quiet { margin: 0 0 0 auto; white-space: nowrap; }
  .shell main { padding: 24px 16px 64px; }
  table { display: block; overflow-x: auto; }
  dialog { padding: 20px; }
}
</style>
