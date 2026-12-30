<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, api, errorText } from '../../shared/client'
import { gradeName } from '../../shared/grades'
import { refresh } from '../queue'
import { noUndo, type Item, type Verdict } from '../types'
import ItemView from './ItemView.vue'

// Any post, whether something waits there or not: the one place where a verdict is changed later.
const { id } = defineProps<{ id: string }>()
const item = ref<Item>()
const message = ref('')
const failed = ref(false)

async function load() {
  item.value = await api<Item>('GET', `/posts/${id}`)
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
    const changed = e instanceof ApiError && e.code === 'INVALID_STATE'
    message.value = changed ? '没有改成：这条刚有变化，或者已经是这样了，现在是最新的' : errorText(e)
    failed.value = true
  }
  // What went wrong is on the screen already.
  await load().catch(e => e instanceof ApiError && e.code === 'NOT_FOUND' && (item.value = undefined))
  busy.value = false
}
onMounted(() => load().catch(e => ((message.value = errorText(e)), (failed.value = true))))

const verdict = ({ grade, reason }: Verdict) => grade
  ? act(() => api('PUT', `/posts/${id}/grade`, { grade }), `已改为 ${gradeName(grade)}`)
  : act(() => api('PUT', `/posts/${id}/down`, { reason }), `已下架：${reason}`)
const restore = () => act(() => api('PUT', `/posts/${id}/down`, { reason: null }), '已恢复')
const mark = (video: string, reason: string | null) =>
  act(() => api('PUT', `/videos/${video}/verdict`, { reason }), `${item.value?.media === 'picture' ? '这张图片' : '这个视频'}${reason ? `已判不通过：${reason}` : '已放回'}`)

// The refusal that was clicked in 已审记录. Only the last verdict of all can be taken back; what was refused by mistake is
// then judged again at the desk.
const { verdict: clicked } = useRoute().query
const refusal = computed(() => item.value?.refusal)
const older = computed(() => clicked && clicked !== refusal.value?.id)
const undo = () => act(() => api('POST', `/verdicts/${refusal.value!.id}/undo`), '已撤回，这条重新等审核')
</script>

<template>
  <ItemView v-if="item" :item="item" :locked="busy" @verdict="verdict" @restore="restore" @mark="mark">
    <template #left><button @click="$router.back()">返回</button>　<span :class="{ err: failed }">{{ message }}</span></template>
    <template #right>
      <span v-if="older" class="muted">不能撤回不通过：后面已有新的结论</span>
      <button v-else-if="refusal?.undo === 'yes'" :disabled="busy" @click="undo">撤回不通过</button>
      <span v-else-if="refusal" class="muted">不能撤回不通过：{{ noUndo[refusal.undo] }}</span>
    </template>
  </ItemView>
  <p v-else-if="message" class="page"><button @click="$router.back()">返回</button>　<span class="err">{{ message }}</span></p>
</template>
