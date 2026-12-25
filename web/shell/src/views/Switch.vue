<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, errorText, me, plainCode, state, switchTo } from '../api'
import Credential from '../Credential.vue'
import { readQr } from '../qr'
import Sheet from '../Sheet.vue'
import { back, closeSheet, nameOf, notify } from '../ui'

const router = useRouter()
const close = () => closeSheet(router)
// Closing this sheet gives the switch up: an answer that comes later must not change the account.
let gone = false
onBeforeUnmount(() => (gone = true))

// This device keeps one account only, so the one in use has to be saved first. An admin's reset has made
// its code worthless; then there is nothing to save.
const saved = ref(state.value === 'reset')

const code = ref('')
const error = ref('')
const busy = ref(false)
const isCode = (text: string) => /^[0-9A-HJKMNP-TV-Z]{16}$/.test(text)

async function submit() {
  const wanted = plainCode(code.value)
  if (!isCode(wanted)) return void (error.value = '恢复码不正确，请检查后重试')
  error.value = ''
  busy.value = true
  try {
    await switchTo(wanted, () => gone)
    if (gone) return
    notify(`已切换到「${nameOf(me.value!.id)}」，用户 ID ${me.value!.id}`)
    // To the first page: the folder this may lie on belongs to the other account.
    back(router, '/')
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = code === 'UNAUTHENTICATED' ? '恢复码不正确，请检查后重试'
      : code === 'USER_BANNED' ? '这个账号不可用，无法切换' : errorText(e, '网络异常，请重试')
  }
  busy.value = false
}

const picker = ref<HTMLInputElement>()
async function scan() {
  const file = picker.value!.files![0]
  picker.value!.value = '' // or the same picture could not be chosen again
  const text = plainCode(await readQr(file).catch(() => ''))
  if (gone) return
  if (!isCode(text)) return void (error.value = '没有在图片里找到恢复码的二维码，请换一张或手动输入')
  code.value = text.match(/.{4}/g)!.join('-')
  submit()
}
</script>

<template>
  <Sheet @close="close">
    <template v-if="!saved">
      <h2>先保存当前账号</h2>
      <Credential />
      <p class="muted keep">切换后，这台手机只留新账号。没有保存，就再也回不到现在这个账号。</p>
      <button class="primary go" @click="saved = true">已保存，继续</button>
    </template>
    <form v-else @submit.prevent="submit">
      <h2>切换账号</h2>
      <input v-model="code" class="code" placeholder="输入恢复码" aria-label="恢复码" enterkeyhint="go" autocomplete="off" autocapitalize="characters" spellcheck="false" />
      <p v-if="error" class="err" role="alert">{{ error }}</p>
      <button class="primary go" :disabled="busy || !code.trim()">{{ busy ? '切换中…' : '切换' }}</button>
      <button type="button" class="go second" :disabled="busy" @click="picker!.click()">从相册选二维码</button>
      <input ref="picker" type="file" accept="image/*" hidden @change="scan" />
    </form>
  </Sheet>
</template>

<style>
/* 16px or more: an iPhone zooms the page in on a smaller field. */
.code {
  display: block; width: calc(100% - 40px); height: 48px; margin: 16px 20px 0; padding: 0 14px;
  border: 1px solid var(--line); border-radius: 8px; background: var(--surface); color: var(--ink); font: inherit; font-size: 16px;
}
.code::placeholder { color: var(--muted); }
.sheet form > .err { margin: 10px 20px 0; }
.go.second { margin-top: 10px; }
.sheet > .keep { margin-top: 14px; }
</style>
