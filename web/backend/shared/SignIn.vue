<script setup lang="ts">
import encodeQR from 'qr'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, api, errorText, setToken } from './client'

// The same steps for all three back offices. After an account was made or reset: the password from the admin, one of
// their own, their own authenticator app, its code. From then on: password and code. The server says which step is next.
defineProps<{ title: string }>()
type Step = 'login' | 'password' | 'bind' | 'code'
type Answer = { token: string } | { step: Step; ticket: string; otpauth_url?: string }

const router = useRouter()
const step = ref<Step>('login')
const account = ref('')
const password = ref('')
const again = ref('')
const code = ref('')
const link = ref('')
const error = ref('')
const busy = ref(false)
let ticket = ''
const form = ref<HTMLFormElement>()

async function submit() {
  if (step.value === 'password' && password.value !== again.value) return void (error.value = '两次输入的密码不一样')
  busy.value = true
  error.value = ''
  try {
    const answer = await {
      login: () => api<Answer>('POST', '/login', { account: account.value, password: password.value }),
      password: () => api<Answer>('POST', '/login/password', { ticket, password: password.value }),
      bind: () => api<Answer>('POST', '/login/code', { ticket, code: code.value }),
      code: () => api<Answer>('POST', '/login/code', { ticket, code: code.value }),
    }[step.value]()
    if ('token' in answer) {
      setToken(answer.token)
      return void router.push('/')
    }
    ticket = answer.ticket
    link.value = answer.otpauth_url ?? ''
    password.value = again.value = code.value = ''
    step.value = answer.step
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'RATE_LIMITED' ? '试的次数太多了，请过一会儿再试，最多等 10 分钟' : errorText(e)
    code.value = ''
    if (e instanceof ApiError && e.code === 'UNAUTHENTICATED') {
      step.value = 'login' // too slow, or reset or stopped meanwhile
      password.value = again.value = ''
    }
  } finally {
    busy.value = false
  }
}
// The sixth digit is the last one: nobody should have to look for the button.
watch(code, c => /^\d{6}$/.test(c) && !busy.value && submit())
const focus = () => nextTick(() => form.value?.querySelector('input')?.focus())
onMounted(focus)
watch(step, focus)

// One square per dark cell: templates may not render HTML, so no ready-made <svg>.
const qr = computed(() => {
  if (!link.value) return { size: 0, path: '' }
  const rows = encodeQR(link.value, 'raw', { border: 4 })
  return { size: rows.length, path: rows.flatMap((row, y) => row.map((dark, x) => (dark ? `M${x} ${y}h1v1h-1z` : ''))).join('') }
})
const secret = computed(() => link.value && new URL(link.value).searchParams.get('secret')!.match(/.{4}/g)!.join(' '))
</script>

<template>
  <section class="login" :class="{ wide: step === 'bind' }">
    <form ref="form" @submit.prevent="submit">
      <template v-if="step === 'login'">
        <h2>登录{{ title }}</h2>
        <label for="account">账号</label>
        <input id="account" v-model="account" type="text" autocomplete="username" required />
        <label for="password">密码</label>
        <input id="password" v-model="password" type="password" autocomplete="current-password" required />
      </template>
      <template v-else-if="step === 'password'">
        <h2>先设一个自己的密码</h2>
        <p class="muted">刚才的密码是临时的，绑定好手机就作废。新密码只有你自己知道，至少 12 个字符。</p>
        <label for="new">新密码</label>
        <input id="new" v-model="password" type="password" autocomplete="new-password" minlength="12" required data-rule="至少 12 个字符" />
        <label for="again">再输一次</label>
        <input id="again" v-model="again" type="password" autocomplete="new-password" required />
      </template>
      <template v-else-if="step === 'bind'">
        <h2>绑定手机验证器</h2>
        <div class="bind">
          <svg :viewBox="`0 0 ${qr.size} ${qr.size}`" role="img" aria-label="绑定用的二维码"><path :d="qr.path" /></svg>
          <ol>
            <li>手机上安装 Google Authenticator，或别的验证器 App。</li>
            <li>在 App 里点【+】，扫描这个二维码。<br /><span class="muted">扫不了就手动输入密钥：<span class="secret">{{ secret }}</span></span></li>
            <li>
              <label for="bind">输入 App 里显示的 6 位数字</label>
              <input id="bind" v-model="code" class="digits" type="text" inputmode="numeric" autocomplete="one-time-code" pattern="\d{6}" maxlength="6" required data-rule="6 位数字" />
            </li>
          </ol>
        </div>
      </template>
      <template v-else>
        <h2>输入验证码</h2>
        <label for="code">手机验证器 App 里显示的 6 位数字</label>
        <input id="code" v-model="code" class="digits" type="text" inputmode="numeric" autocomplete="one-time-code" pattern="\d{6}" maxlength="6" required data-rule="6 位数字" />
      </template>
      <p v-if="error" class="err" role="alert">{{ error }}</p>
      <p><button class="primary" :disabled="busy">{{ { login: '登录', password: '下一步', bind: '绑定并进入', code: '进入' }[step] }}</button></p>
      <p v-if="step === 'login'" class="muted">忘了密码，或者换了手机：找管理员重置账号。</p>
      <p v-else-if="step === 'code'" class="muted">手机丢了：找管理员重置账号。</p>
    </form>
  </section>
</template>
