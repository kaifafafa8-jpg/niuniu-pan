<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { call, errorText, me } from '../api'
import { bought, boughtError, loadBought, pinnedFirst, type Bought } from '../bought'
import { held, retry } from '../connect'
import Copy from '../Copy.vue'
import Face from '../Face.vue'
import Menu from '../Menu.vue'
import SortMenu from '../SortMenu.vue'
import { back, count, folderIcon, justBought, notify, part, returns, sorted, stored, tab, visit } from '../ui'

// What was bought from one KOL.
const props = defineProps<{ kid: string }>()
const router = useRouter()
const route = useRoute()
const here = `/bought/${props.kid}`
// It lies over 已购买 in 网盘, also after a reload, when the shell would start with 发现.
tab.value = 'drive'
part.value = 'bought'
const close = () => back(router, '/')

const mine = computed(() => bought.value?.filter(b => b.kol.id === props.kid))
const kol = computed(() => mine.value?.[0]?.kol)
const sorts = { recent: '最近购买', name: '名字顺序', name_desc: '名字倒序' }
const sort = stored('sort_bought', Object.keys(sorts) as (keyof typeof sorts)[])
const shown = computed(() => pinnedFirst(sorted(mine.value ?? [], sort.value, b => b.name), b => b.pinned))

// Read anew whenever it comes into view, like the list of saved folders. After 查看资源 the folder is marked, once it is there.
const pane = ref<HTMLElement>()
const marked = ref('')
watch([() => route.fullPath === here, justBought, returns], async ([on, to]) => {
  if (!on) return
  const fid = to?.kid === props.kid ? to.fid : ''
  if (fid) {
    justBought.value = null
    marked.value = ''
    sort.value = 'recent'
  }
  await loadBought()
  if (!fid) return
  marked.value = fid
  await nextTick()
  // Not always the first one: it may have been bought long ago, and the pinned folders are above it.
  pane.value?.querySelector('.marked')?.scrollIntoView({ block: 'center' })
}, { immediate: true })

const down = ref<Bought>() // the one that was tapped and cannot be opened
const mail = held()?.mail
function open(b: Bought) {
  if (b.down) return void (down.value = b)
  b.has_update = false
  router.push({ path: `${here}/${b.media === 'picture' ? 'pictures' : 'folders'}/${b.folder_id}`, state: { name: b.name, seen: b.seen_at } })
  // Until the list has been read anew, which happens on the way back. An answer from before would bring both back.
  b.seen_at = ''
  loadBought.drop()
}

async function pin(b: Bought) {
  try {
    await call(b.pinned ? 'DELETE' : 'PUT', `/purchases/${b.folder_id}/pin`)
    notify(b.pinned ? '已取消置顶' : '已置顶')
  } catch (e) {
    notify(errorText(e, '操作失败，请重试'))
  }
  loadBought()
}
</script>

<template>
  <section ref="pane" class="layer sub">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="close"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
      <h1>已购买</h1>
    </header>
    <div v-if="kol" class="author">
      <Face :kol="kol" />
      <div class="text">
        <p class="name">{{ kol.name }}</p>
        <p class="muted"><b>{{ count(kol.fans) }}</b> 粉丝</p>
      </div>
      <button @click="visit = { id: kol.id, name: kol.name, avatar_url: kol.avatar_url }">查看主页</button>
      <p v-if="kol.bio" class="bio">{{ kol.bio }}</p>
    </div>
    <p v-if="boughtError" class="load-error">{{ boughtError }}<button @click="retry(loadBought)">重试</button></p>
    <template v-if="mine">
      <div class="toolbar">
        <span>{{ mine.length }} 个资源</span>
        <SortMenu v-model="sort" :items="sorts" />
      </div>
      <ul class="rows">
        <li v-for="b in shown" :key="b.folder_id" :class="{ marked: b.folder_id === marked, pinned: b.pinned, down: b.down }" @click="open(b)">
          <svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path :d="folderIcon" /></svg>
          <div class="text">
            <p class="name">{{ b.name }}{{ b.down ? '（已下架）' : '' }}</p>
            <p class="muted">
              <span v-if="b.pinned" class="pin">置顶</span>{{ b.video_count }} {{ b.media === 'picture' ? '张图片' : '个视频' }}<span v-if="b.has_update" class="fresh">有更新</span>
            </p>
          </div>
          <Menu class="more" label="更多" :items="{ pin: b.pinned ? '取消置顶' : '置顶' }" @pick="pin(b)">
            <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
          </Menu>
        </li>
      </ul>
    </template>
    <p v-else-if="!boughtError" class="loading">加载中…</p>
  </section>

  <RouterView v-slot="{ Component }"><component :is="Component" v-if="Component" :key="String(route.params.fid)" /></RouterView>

  <Teleport to="body">
    <div v-if="down" class="backdrop" @click.self="down = undefined">
      <div class="dialog" role="dialog" aria-modal="true">
        <p class="dialog-title">「{{ down.name }}」已下架</p>
        <p class="muted">这个资源因为违规被平台下架，不能再看了。请联系管理员退款，报上用户 ID：{{ me!.id }}</p>
        <p v-if="mail" class="muted mail"><span>求助邮箱：<br />{{ mail }}</span><Copy :text="mail" /></p>
        <div class="actions"><button class="primary" @click="down = undefined">我知道了</button></div>
      </div>
    </div>
  </Teleport>
</template>

<style>
.author { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 14px; padding: 6px 20px 18px; }
.author .face { --size: 56px; }
.author .text { flex: 1; min-width: 0; }
.author .name { font: 600 18px/1.4 var(--serif); overflow-wrap: anywhere; }
.author b { color: var(--ink); font-weight: 600; font-variant-numeric: tabular-nums; }
.author .bio { flex-basis: 100%; margin-top: 8px; font-size: 14px; line-height: 1.6; white-space: pre-line; overflow-wrap: anywhere; }
.rows .down .name, .rows .down .icon { opacity: .5; }
.dialog .mail { display: flex; align-items: end; justify-content: space-between; gap: 8px; margin-top: 8px; overflow-wrap: anywhere; }
.dialog .mail button { flex: none; padding: 2px 10px; font-size: 13px; }
</style>
