<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { sure } from '../../shared/Ask.vue'
import { api, errorText, type Upload } from '../../shared/client'
import { when } from '../../shared/format'
import Phone from '../../shared/Phone.vue'
import { send, uploads } from '../../shared/upload'
import { accountState, type Kol, type Login, type Setting } from '../types'
import LoginCard from './LoginCard.vue'

const { id } = defineProps<{ id: string }>()
const kol = ref<Kol>()
const form = ref<Pick<Kol, 'name' | 'bio' | 'fans_base'>>()
const said = ref('')
const failed = ref(false)
const drawn = ref(0) // the phone starts anew after every change
const login = ref<Login>()

async function load() {
  const { name, bio, fans_base } = (kol.value = await api<Kol>('GET', `/kols/${id}`))
  form.value ??= { name, bio, fans_base } // only the first time: later the admin may be writing in it
  drawn.value++
}
async function act(what?: () => Promise<unknown>, done = '') {
  try {
    await what?.()
    await load()
    said.value = done
    failed.value = false
  } catch (e) {
    said.value = errorText(e)
    failed.value = true
  }
}
onMounted(() => act())
const find = ref('') // where the 发现 page is now
onMounted(async () => (find.value = (await api<{ items: Setting[] }>('GET', '/domains')).items.find(s => s.key === 'find')!.now))

const save = () => act(() => api('PATCH', `/kols/${id}`, form.value), '已保存')
async function pickAvatar(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) act(async () => {
    const { upload } = await api<{ upload: Upload }>('POST', `/kols/${id}/avatar-upload`)
    await send(`avatar:${id}`, file, upload) // a failure stays beside the button
  })
}
async function reset() {
  if (await sure(`重置「${kol.value!.name}」的密码和二步验证？`, '他会马上被退出登录，要用新的临时密码重新设密码、重新绑定手机。帖子和粉丝不受影响。', '重置'))
    act(async () => (login.value = await api<Login>('POST', `/kols/${id}/reset`)))
}

const stopping = useTemplateRef('stopping')
const hide = ref(false)
const stop = (stopped: boolean) => act(() => api('PUT', `/kols/${id}/stopped`, { stopped, hide_posts: stopped && hide.value }))
</script>

<template>
  <div v-if="kol && form" class="kol">
    <div>
      <RouterLink to="/" class="back">返回全部 KOL</RouterLink>
      <section>
        <div class="row" style="gap: 20px">
          <img v-if="kol.avatar_url" v-picture="kol.avatar_url" alt="头像" class="avatar" /><div v-else class="avatar" />
          <div>
            <h2 style="margin-bottom: 8px">{{ kol.name }}</h2>
            <label class="btn">更换头像<input type="file" accept="image/jpeg,image/png,image/webp,image/heic,.heic" @change="pickAvatar" /></label>
            <span v-if="uploads.get(`avatar:${id}`)" class="muted">　{{ uploads.get(`avatar:${id}`)!.error ?? '上传中' }}</span>
          </div>
        </div>
        <form @submit.prevent="save">
          <label for="name">名字</label>
          <input id="name" v-model="form.name" type="text" maxlength="32" required />
          <label for="bio">简介</label>
          <textarea id="bio" v-model="form.bio" maxlength="500" />
          <label for="base">冷启动粉丝数</label>
          <div class="row">
            <input id="base" v-model.number="form.fans_base" type="number" min="0" max="100000000" style="width: 160px" required data-rule="0 到 1 亿之间的整数" />
            <span>+ 真实关注 {{ kol.follows.toLocaleString() }} = 用户看到 <b>{{ ((form.fans_base || 0) + kol.follows).toLocaleString() }}</b></span>
          </div>
          <p class="row" style="margin-top: 20px"><button class="primary">保存</button><span :class="failed ? 'err' : 'muted'">{{ said }}</span></p>
        </form>
      </section>
      <section>
        <h3>账号</h3>
        <p>
          {{ kol.account }}　<span :class="{ err: kol.state === 3 }">{{ accountState[kol.state] }}{{ kol.posts_hidden ? '，帖子也隐藏了' : '' }}</span>　<span class="muted">{{ kol.last_login_at ? `上次登录 ${when(kol.last_login_at)}` : '还没登录过' }}</span>
        </p>
        <p class="row">
          <button v-if="kol.state !== 3" @click="reset">重置密码和二步验证</button>
          <button v-if="kol.state === 3" @click="stop(false)">恢复账号</button>
          <button v-else @click="hide = false, stopping!.showModal()">停用账号</button>
        </p>
      </section>
    </div>
    <div>
      <p class="muted" style="margin-top: 0">用户看到的主页</p>
      <Phone v-if="find" :key="drawn" :find="`https://${find}`" :at="`#/kols/${id}`" />
    </div>
  </div>
  <p v-else class="err">{{ said }}</p>

  <dialog v-if="kol" ref="stopping">
    <h3>停用「{{ kol.name }}」</h3>
    <p>他马上被退出，不能再登录和发帖，等审核的内容先不审。随时可以恢复，恢复后接着排队。</p>
    <p>
      <label class="choice"><input v-model="hide" type="radio" :value="false" />他已经发布的帖子照常显示</label><br />
      <label class="choice"><input v-model="hide" type="radio" :value="true" />他的帖子一起隐藏</label>
    </p>
    <p class="muted">不管选哪个，已经存过他内容的用户都照常能看。</p>
    <p class="row"><button class="primary" @click="stopping!.close(), stop(true)">停用</button><button @click="stopping!.close()">取消</button></p>
  </dialog>
  <LoginCard v-if="login" :login="login" @close="login = undefined" />
</template>

<style>
.kol { display: flex; flex-wrap: wrap; gap: 32px 64px; align-items: flex-start; }
.kol > div:first-child { flex: 1; min-width: 380px; max-width: 720px; }
</style>
