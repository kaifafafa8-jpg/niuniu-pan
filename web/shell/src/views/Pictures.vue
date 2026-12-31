<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { loader } from '../api'
import { retry } from '../connect'
import { back, notify, returns } from '../ui'

// A folder of pictures that was bought: all of them one under the other, as wide as the screen, in the order of the KOL.
// The sizes come along, so nothing moves when a picture arrives.
type Picture = { id: string; url: string; width: number; height: number }
const props = defineProps<{ kid: string; fid: string }>()
const router = useRouter()
const { name = '' } = (history.state ?? {}) as { name?: string }
const close = () => back(router, `/bought/${props.kid}`)
const pictures = ref<Picture[] | null>(null)
const error = ref('')
// An answer that arrives after this page was left must not move the page the user is on by then.
let gone = false
onBeforeUnmount(() => (gone = true))
const load = loader(`/purchases/${props.fid}/videos`, pictures, error, () => {
  if (gone) return
  notify('该资源已下架')
  close()
})
watch(returns, load, { immediate: true }) // like any list: also anew when the user is back after a long time
</script>

<template>
  <section class="layer sub">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
      <h1>{{ name }}</h1>
      <span v-if="pictures" class="muted count">{{ pictures.length }} 张</span>
    </header>
    <p v-if="error" class="load-error">{{ error }}<button @click="retry(load)">重试</button></p>
    <p v-if="pictures?.length === 0" class="loading">暂时没有图片</p>
    <div v-else-if="pictures" class="stream">
      <img v-for="(p, i) in pictures" :key="p.id" v-picture="p.url" :width="p.width" :height="p.height" :alt="`第 ${i + 1} 张`" />
    </div>
    <p v-else-if="!error" class="loading">加载中…</p>
  </section>
</template>

<style>
.stream { display: grid; gap: 4px; padding-bottom: var(--bottom); }
.stream img { display: block; width: 100%; height: auto; background: #e9e5da; }
.subhead .count { flex: none; margin-left: auto; padding-left: 12px; white-space: nowrap; }
</style>
