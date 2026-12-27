<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ApiError, api, errorText } from '../../shared/client'
import { gradeName } from '../../shared/grades'
import { refresh } from '../queue'
import type { Item, Verdict } from '../types'
import ItemView from './ItemView.vue'

// A post that has been judged, as users see it now: the one place where a verdict is changed later.
const { id } = defineProps<{ id: string }>()
const item = ref<Item>()
const message = ref('')
const failed = ref(false)

async function load() {
  item.value = await api<Item>('GET', `/posts/${id}`)
}
async function act(what: () => Promise<unknown>, said: string) {
  try {
    await what()
    message.value = said
    failed.value = false
    refresh()
  } catch (e) {
    message.value = e instanceof ApiError && e.code === 'INVALID_STATE' ? '这条刚有变化，已换成最新的，请重新看' : errorText(e)
    failed.value = true
  }
  await load().catch(() => {}) // what went wrong is on the screen already
}
onMounted(() => load().catch(e => ((message.value = errorText(e)), (failed.value = true))))

const verdict = ({ grade, reason }: Verdict) => act(
  () => api('PUT', `/posts/${id}/verdict`, { version: item.value!.version, grade, reason }),
  grade ? `已改为 ${gradeName(grade)}` : `已改为 不通过：${reason}`,
)
const mark = (video: string, reason: string | null) => act(
  () => api('PUT', `/videos/${video}/verdict`, { reason }),
  reason ? '这个视频已对所有人隐藏' : '这个视频已恢复显示',
)
// An edit or new videos that were turned down by mistake: judged again at the desk, where all of it can be seen.
const again = () => act(() => api('DELETE', `/verdicts/${item.value!.rejected!.undo}`), '已放回待审核')
</script>

<template>
  <ItemView v-if="item" :key="item.id" :item="item" @verdict="verdict" @mark="mark">
    <template #left><button @click="$router.back()">返回</button>　<button v-if="item.live && item.rejected?.undo" @click="again">放回待审核</button>　<span :class="{ err: failed }">{{ message }}</span></template>
  </ItemView>
  <p v-else-if="message" class="page"><button @click="$router.back()">返回</button>　<span class="err">{{ message }}</span></p>
</template>
