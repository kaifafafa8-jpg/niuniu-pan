<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorText, type Me, type Upload } from '../api'
import { send, uploads } from '../upload'

const me = ref<Me | null>(null)
const name = ref('')
const bio = ref('')
const error = ref('')
const saved = ref(false)
const busy = ref(false)

function show(m: Me) {
  me.value = m
  name.value = m.name
  bio.value = m.bio
}

onMounted(async () => {
  try {
    show(await api<Me>('GET', '/me'))
  } catch (e) {
    error.value = errorText(e)
  }
})

async function save() {
  busy.value = true
  error.value = ''
  saved.value = false
  try {
    show(await api<Me>('PATCH', '/me', { name: name.value, bio: bio.value }))
    saved.value = true
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}

async function pickAvatar(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = ''
  try {
    const { upload } = await api<{ upload: Upload }>('POST', '/me/avatar-upload')
    // The worker converts the avatar before answering the last chunk, so success means it is live.
    if (await send('avatar', file, upload)) me.value = await api<Me>('GET', '/me') // keeps unsaved edits
  } catch (e) {
    error.value = errorText(e)
  }
}
</script>

<template>
  <section v-if="me">
    <h2>基本资料</h2>
    <div class="row" style="gap: 16px">
      <img v-if="me.avatar_url" :src="me.avatar_url" alt="头像" width="80" height="80" style="border-radius: 50%; object-fit: cover" />
      <div v-else style="width: 80px; height: 80px; border-radius: 50%; background: #ddd" />
      <div>
        <label class="link" style="margin: 0; color: #06c; cursor: pointer">
          更换头像<input type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" hidden @change="pickAvatar" />
        </label>
        <div class="muted">jpg / png / webp / heic，不超过 2MB</div>
        <div v-if="uploads.get('avatar')" :class="{ err: uploads.get('avatar')!.error }">
          {{ uploads.get('avatar')!.error ?? `上传中 ${uploads.get('avatar')!.percent}%` }}
        </div>
      </div>
    </div>
    <p>账号：{{ me.account }}　粉丝：{{ me.fans }}<span class="muted">（其中冷启动 {{ me.fans_base }}）</span></p>
    <form @submit.prevent="save">
      <label>名称</label>
      <input v-model="name" type="text" maxlength="32" required />
      <label>简介</label>
      <textarea v-model="bio" maxlength="500" />
      <p v-if="error" class="err">{{ error }}</p>
      <p class="row"><button class="primary" :disabled="busy">保存</button><span v-if="saved" class="muted">已保存</span></p>
    </form>
  </section>
  <p v-else-if="error" class="err">{{ error }}</p>
</template>
