<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ApiError, api, errorText } from '../../shared/client'
import { gradeName } from '../../shared/grades'
import { refresh } from '../queue'
import type { Item, Verdict } from '../types'
import ItemView from './ItemView.vue'

// A folder and its post, whether something waits there or not: the one place where a verdict is changed later.
const { id } = defineProps<{ id: string }>()
const item = ref<Item>()
const message = ref('')
const failed = ref(false)

async function load() {
  item.value = await api<Item>('GET', `/folders/${id}`)
}
const busy = ref(false) // no second click goes through until the page shows what the first one did
async function act(what: () => Promise<unknown>, said: string) {
  busy.value = true
  try {
    await what()
    message.value = said
    failed.value = false
    refresh()
  } catch (e) {
    message.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '没有改成：这条刚有变化，或者已经是这样了，现在是最新的。KOL 已停用的，要先恢复账号；有新的一版在等审核的，要到【待审核】里审' : errorText(e)
    failed.value = true
  }
  await load().catch(() => {}) // what went wrong is on the screen already
  busy.value = false
}
onMounted(() => load().catch(e => ((message.value = errorText(e)), (failed.value = true))))

const verdict = ({ grade, reason }: Verdict) => act(
  () => api('PUT', `/folders/${id}/verdict`, { version: item.value!.version, grade, reason }),
  grade ? `已改为 ${gradeName(grade)}` : `已下架：${reason}`,
)
const mark = (video: string, reason: string | null) => act(
  () => api('PUT', `/videos/${video}/verdict`, { reason }),
  reason ? '这个视频已对所有人隐藏' : '这个视频已恢复显示',
)
// What was turned down by mistake is judged again at the desk, where all of it can be seen.
const again = () => act(() => api('POST', `/folders/${id}/again`, { version: item.value!.version }), '已放回待审核')
</script>

<template>
  <ItemView v-if="item" :key="item.version" :item="item" :locked="busy" @verdict="verdict" @mark="mark">
    <template #left><button @click="$router.back()">返回</button>　<button v-if="item.again" :disabled="busy" @click="again">放回待审核</button>　<span :class="{ err: failed }">{{ message }}</span></template>
  </ItemView>
  <p v-else-if="message" class="page"><button @click="$router.back()">返回</button>　<span class="err">{{ message }}</span></p>
</template>
