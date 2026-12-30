<script setup lang="ts">
import { ownCode, shownCode } from './api'
import { held, retry } from './connect'
import Copy from './Copy.vue'

// A phone that has no network itself must not send its user off to install the app again. Without a list there is no
// mailbox, and nothing to do about it here.
const mail = navigator.onLine ? held()?.mail : undefined
const code = shownCode(ownCode())
</script>

<template>
  <section class="lost">
    <h1>连接失败</h1>
    <p>请先检查网络，然后重试。</p>
    <button class="primary" @click="retry()">重试</button>
    <template v-if="mail">
      <h2>一直连不上？</h2>
      <ol>
        <li>保存你的恢复码：<b>{{ code }}</b> <Copy :text="code" /></li>
        <li>发邮件到 <b>{{ mail }}</b>，获取最新下载地址 <Copy :text="mail" /></li>
        <li>安装后打开【我的】，用恢复码登录原来的账号</li>
      </ol>
      <p class="muted">不要把恢复码告诉任何人，邮件里也不要写。</p>
    </template>
  </section>
</template>

<style>
.lost { width: 100%; max-width: 400px; max-height: 100%; overflow-y: auto; }
.lost > .primary { margin-top: 20px; }
.lost h1 + p { margin-top: 8px; color: var(--muted); }
.lost h2 { margin: 36px 0 0; padding-top: 24px; border-top: 1px solid var(--line); font: 600 17px/1.4 var(--serif); }
.lost ol { margin: 14px 0 18px; padding-left: 22px; text-align: left; line-height: 1.7; }
.lost li + li { margin-top: 10px; }
.lost b { font-weight: 600; font-variant-numeric: tabular-nums; overflow-wrap: break-word; -webkit-user-select: text; user-select: text; }
.lost li button { margin-left: 4px; padding: 2px 10px; font-size: 13px; }
</style>
