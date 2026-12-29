<script setup lang="ts">
import { onMounted, ref, useTemplateRef, watch } from 'vue'
import { api, errorText, pager } from '../../shared/client'
import { when } from '../../shared/format'
import { accountState, type Kol, type Login } from '../types'
import LoginCard from './LoginCard.vue'

const kols = ref<Kol[]>([])
const error = ref('')
const q = ref('')
const { load, more, next, again } = pager(() => `/kols?q=${encodeURIComponent(q.value)}`, kols, error)
onMounted(load)
watch(q, again)

const dialog = useTemplateRef('dialog')
const fresh = ref({ account: '', name: '', fans_base: 0 })
const refused = ref('')
const login = ref<Login>()
function start() {
  fresh.value = { account: '', name: '', fans_base: 0 }
  refused.value = ''
  dialog.value!.showModal()
}
async function create() {
  try {
    login.value = await api<Login>('POST', '/kols', fresh.value)
    dialog.value!.close()
    load()
  } catch (e) {
    refused.value = errorText(e)
  }
}
</script>

<template>
  <section>
    <h2>KOL 管理</h2>
    <div class="row">
      <button class="primary" @click="start">创建 KOL</button>
      <input v-model="q" type="text" placeholder="搜名字或账号" style="max-width: 280px" />
    </div>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-if="kols.length" class="scroll"><table>
      <tr><th></th><th>名字</th><th>账号</th><th>状态</th><th>粉丝（用户看到的）</th><th>其中真实关注</th><th>帖子</th><th>上次登录</th></tr>
      <tr v-for="k in kols" :key="k.id">
        <td style="width: 52px"><img v-if="k.avatar_url" v-picture="k.avatar_url" class="face" alt="" /><div v-else class="face" /></td>
        <td class="wrap"><RouterLink :to="`/kols/${k.id}`">{{ k.name }}</RouterLink></td>
        <td>{{ k.account }}</td>
        <td :class="{ err: k.state === 3, muted: k.state === 1 }">{{ accountState[k.state] }}<div v-if="k.hide_posts" class="muted">帖子也隐藏了</div></td>
        <td>{{ (k.fans_base + k.follows).toLocaleString() }}</td>
        <td>{{ k.follows.toLocaleString() }}</td>
        <td>{{ k.posts }}</td>
        <td class="muted">{{ k.last_login_at ? when(k.last_login_at) : '还没登录过' }}</td>
      </tr>
    </table></div>
    <p v-else-if="more !== undefined" class="empty">{{ q ? '没有找到。' : '还没有 KOL。' }}</p>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>

  <dialog ref="dialog">
    <h3>创建 KOL</h3>
    <form @submit.prevent="create">
      <label for="account">账号（登录用，建好后不能改）</label>
      <input id="account" v-model="fresh.account" type="text" pattern="[a-z0-9_]{3,32}" data-rule="3 到 32 个小写字母、数字或下划线" required />
      <label for="name">名字（用户看到的）</label>
      <input id="name" v-model="fresh.name" type="text" maxlength="32" required />
      <label for="base">冷启动粉丝数</label>
      <input id="base" v-model.number="fresh.fans_base" type="number" min="0" max="100000000" required data-rule="0 到 1 亿之间的整数" />
      <p class="muted">密码由系统生成。头像和简介可以建好后再填，也可以让 KOL 自己填。</p>
      <p v-if="refused" class="err">{{ refused }}</p>
      <p class="row"><button class="primary">创建</button><button type="button" @click="dialog!.close()">取消</button></p>
    </form>
  </dialog>
  <LoginCard v-if="login" :login="login" @close="login = undefined" />
</template>

<style>
.face { width: 36px; height: 36px; border: 1px solid var(--line); border-radius: 50%; background: #f0eee6; object-fit: cover; }
td:has(.face) { padding: 6px 12px 6px 0; }
</style>
