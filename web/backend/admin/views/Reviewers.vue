<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { sure } from '../../shared/Ask.vue'
import { api, pager, run } from '../../shared/client'
import { when } from '../../shared/format'
import { accountState, type Account, type Login } from '../types'
import LoginCard from './LoginCard.vue'

const reviewers = ref<Account[]>([])
const error = ref('')
const { load, error: listError, more, next } = pager(() => '/reviewers', reviewers)
onMounted(load)

const fresh = ref({ account: '', name: '' })
const login = ref<Login>()
const create = () => run(error, load, async () => {
  login.value = await api<Login>('POST', '/reviewers', fresh.value)
  fresh.value = { account: '', name: '' }
})
const reset = async (r: Account) =>
  (await sure(`重置「${r.name}」的密码和二步验证？`, '他会马上被退出登录，要用新的临时密码重新设密码、重新绑定手机。', '重置')) &&
  run(error, load, async () => (login.value = await api<Login>('POST', `/reviewers/${r.id}/reset`)))
const stop = async (r: Account, stopped: boolean) =>
  (!stopped || (await sure(`停用「${r.name}」？`, '他马上被退出，不能再登录。审过的内容和记录都保留。', '停用'))) &&
  run(error, load, () => api('PUT', `/reviewers/${r.id}/stopped`, { stopped }))
</script>

<template>
  <section>
    <h2>审核员</h2>
    <form class="row" @submit.prevent="create">
      <input v-model="fresh.account" type="text" placeholder="账号" pattern="[a-z0-9_]{3,32}" data-rule="3 到 32 个小写字母、数字或下划线" required />
      <input v-model="fresh.name" type="text" placeholder="名字（审核记录里显示）" maxlength="32" required />
      <button class="primary">创建审核员</button>
    </form>
    <p class="muted">审核员只能进审核后台。管理员的账号能进管理后台和审核后台，用服务器命令创建和恢复，不在这里。</p>
    <p v-if="error || listError" class="err">{{ error || listError }}</p>
    <div class="scroll"><table>
      <tr><th>名字</th><th>账号</th><th>状态</th><th>上次登录</th><th></th></tr>
      <tr v-for="r in reviewers" :key="r.id">
        <td class="wrap">{{ r.name }}</td>
        <td>{{ r.account }}</td>
        <td :class="{ err: r.state === 3, muted: r.state === 1 }">{{ accountState[r.state] }}</td>
        <td class="muted">{{ r.last_login_at ? when(r.last_login_at) : '还没登录过' }}</td>
        <td class="actions">
          <button v-if="r.state !== 3" @click="reset(r)">重置密码和二步验证</button>
          <button @click="stop(r, r.state !== 3)">{{ r.state === 3 ? '恢复' : '停用' }}</button>
        </td>
      </tr>
    </table></div>
    <p v-if="more"><button @click="next">加载更多</button></p>
  </section>
  <LoginCard v-if="login" :login="login" @close="login = undefined" />
</template>
