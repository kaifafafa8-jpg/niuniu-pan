<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, errorText, setToken } from '../api'

const router = useRouter()
const account = ref('')
const password = ref('')
const error = ref('')
const busy = ref(false)

async function submit() {
  busy.value = true
  error.value = ''
  try {
    const { token } = await api<{ token: string }>('POST', '/login', { account: account.value, password: password.value })
    setToken(token)
    router.push('/')
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section style="max-width: 360px; margin: 80px auto">
    <h2>KOL 后台登录</h2>
    <form @submit.prevent="submit">
      <label>账号</label>
      <input v-model="account" type="text" autocomplete="username" required />
      <label>密码</label>
      <input v-model="password" type="password" autocomplete="current-password" required />
      <p v-if="error" class="err">{{ error }}</p>
      <p><button class="primary" :disabled="busy">登录</button></p>
      <p class="muted">账号由运营创建。在别处登录后，这里会自动退出。</p>
    </form>
  </section>
</template>
