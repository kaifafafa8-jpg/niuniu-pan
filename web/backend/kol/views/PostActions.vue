<script setup lang="ts">
import type { actions } from '../actions'
import { busy as sending, unsent } from '../state'
import type { KolPost } from '../types'

// The buttons of one post, the same in its row of the list and on its page. gone: where to go once it is deleted.
const { post: p, on, gone } = defineProps<{ post: KolPost; on: ReturnType<typeof actions>; gone?: () => unknown }>()
const emit = defineEmits<{ edit: []; sent: [boolean] }>()
</script>

<template>
  <button v-if="p.sent_at" :disabled="on.busy.value" @click="on.cancel(p).then(() => emit('sent', false))">取消送审</button>
  <button v-if="unsent(p)" :class="{ primary: !p.todo }" :disabled="on.busy.value || !!p.todo" @click="on.submit(p).then(() => emit('sent', true))">提交审核</button>
  <button v-if="!p.sent_at" :disabled="on.busy.value || sending(p)" @click="emit('edit')">编辑</button>
  <button v-if="p.pinned" :disabled="on.busy.value" @click="on.setPinned(p, false)">取消置顶</button>
  <button v-else-if="p.list === 'published'" :disabled="on.busy.value" @click="on.setPinned(p, true)">置顶</button>
  <button v-if="p.list === 'published'" :disabled="on.busy.value" @click="on.setHidden(p, true)">隐藏</button>
  <button v-if="p.list === 'hidden'" :disabled="on.busy.value" @click="on.setHidden(p, false)">取消隐藏</button>
  <button v-if="!p.was_live && !p.sent_at" :disabled="on.busy.value" @click="on.remove(p, gone)">删除</button>
</template>
