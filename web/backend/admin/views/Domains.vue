<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { api, errorText, poll } from '../../shared/client'
import type { Setting } from '../types'

const texts: Record<string, { name: string; use: string; after: string }> = {
  drive: { name: '网盘', use: '手机里的 App 打开的就是它', after: '旧域名连不上的手机会自动换到新域名，用户什么都不用做。旧域名要一直续费：还有手机记着它。' },
  find: { name: '发现', use: '【发现】页', after: '用户下次打开 App 时，【发现】走新域名，已经打开的还用旧的。' },
  static: { name: '图片', use: '帖子的图片和视频、头像、封面', after: '新打开的页面从新域名取图，已经打开的还用旧的。服务器存图还走旧域名：两台机器的 OSS_HOST 改成新的并重启之前，旧域名不能放手。' },
  video: { name: '播放', use: '网盘里的视频', after: '新点开的视频走新域名，已经在看的还走旧的。' },
  mail: { name: '求助邮箱', use: '连接失败页、查看账号信息里给用户的邮箱', after: '用户看到的是新邮箱。旧邮箱要一直收信：还有用户记着它。' },
}
const settings = ref<Setting[]>([])
const error = ref('')
const said = ref('')
const load = () => api<{ items: Setting[] }>('GET', '/domains').then(a => void ((settings.value = a.items), (error.value = '')), e => void (error.value = errorText(e)))
onMounted(load)
poll(load, () => settings.value.some(s => !s.adopted))

const dialog = useTemplateRef('dialog')
const chosen = ref<Setting>()
const to = ref('')
const refused = ref('')
const busy = ref(false)
function ask(s: Setting) {
  chosen.value = s
  to.value = s.spare?.[0] ?? ''
  refused.value = ''
  dialog.value!.showModal()
}
async function change() {
  const { key } = chosen.value!
  busy.value = true
  refused.value = said.value = ''
  try {
    await api('PUT', `/domains/${key}`, { to: to.value })
    dialog.value!.close()
    said.value = `${texts[key].name}已换成 ${to.value}`
    await load()
  } catch (e) {
    refused.value = errorText(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section>
    <h2>域名</h2>
    <p class="muted">点了切换，服务器先确认新地址打得开，打不开就不换；换了 10 秒内生效。能不能从大陆访问，它查不出来，要先自己试。</p>
    <p v-if="error" class="err">{{ error }}</p>
    <p v-if="said">{{ said }}</p>
    <div class="scroll"><table>
      <tr><th></th><th>现在用的</th><th>用在哪里</th><th>备用</th><th></th></tr>
      <tr v-for="s in settings" :key="s.key">
        <td>{{ texts[s.key].name }}</td>
        <td><b>{{ s.now }}</b><div v-if="!s.adopted" class="err">还没生效，最多等 10 秒</div></td>
        <td class="wrap muted">{{ texts[s.key].use }}</td>
        <td>
          <span v-if="!s.spare" class="muted">切换时填写</span>
          <span v-else-if="!s.spare.length" class="err">没有备用，先在服务器配置里加</span>
          <div v-for="d in s.spare" v-else :key="d">{{ d }}</div>
        </td>
        <td class="actions"><button :disabled="s.spare?.length === 0" @click="ask(s)">切换</button></td>
      </tr>
    </table></div>
  </section>

  <dialog ref="dialog">
    <form v-if="chosen" @submit.prevent="change">
      <h3>切换{{ texts[chosen.key].name }}{{ chosen.key === 'mail' ? '' : '域名' }}</h3>
      <p>现在是 <b>{{ chosen.now }}</b>，换成：</p>
      <p v-if="chosen.spare"><template v-for="d in chosen.spare" :key="d"><label class="choice"><input v-model="to" type="radio" :value="d" />{{ d }}</label><br /></template></p>
      <input v-else v-model.trim="to" type="text" placeholder="例如 tupian-2.example" pattern="[a-z0-9\-]+(\.[a-z0-9\-]+)+" data-rule="只填域名，小写，不带 https://" required />
      <p>{{ texts[chosen.key].after }}</p>
      <p v-if="refused" class="err">{{ refused }}</p>
      <p class="row"><button class="primary" :disabled="busy || to === chosen.now">{{ busy ? '正在检查新地址' : '切换' }}</button><button type="button" @click="dialog!.close()">取消</button></p>
    </form>
  </dialog>
</template>
