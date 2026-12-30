<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { call, errorText } from '../api'
import { bought, boughtError, loadBought, pinnedFirst, type Bought, type Kol } from '../bought'
import { retry } from '../connect'
import Face from '../Face.vue'
import Front from '../Front.vue'
import Menu from '../Menu.vue'
import SortMenu from '../SortMenu.vue'
import { notify, sorted, stored } from '../ui'

// 已购买 in 网盘: the KOLs from whom something was bought. A tap leads to the folders (BoughtKol.vue).
const router = useRouter()
const sorts = { recent: '最近购买', most: '最多购买', name: '名字顺序', name_desc: '名字倒序' }
const sort = stored('sort_kols', Object.keys(sorts) as (keyof typeof sorts)[])

const kols = computed(() => {
  // In the order of the last purchase, as the server lists them.
  const all = new Map<string, { kol: Kol; folders: Bought[] }>()
  for (const b of bought.value ?? []) {
    if (!all.has(b.kol.id)) all.set(b.kol.id, { kol: b.kol, folders: [] })
    all.get(b.kol.id)!.folders.push(b)
  }
  const list = [...all.values()]
  return pinnedFirst(sort.value === 'most' ? list.sort((a, b) => b.folders.length - a.folders.length) : sorted(list, sort.value, k => k.kol.name), k => k.kol.pinned)
})

async function pin({ id, pinned }: Kol) {
  try {
    await call(pinned ? 'DELETE' : 'PUT', `/purchases/kols/${id}/pin`)
    notify(pinned ? '已取消置顶' : '已置顶')
  } catch (e) {
    notify(errorText(e, '操作失败，请重试'))
  }
  loadBought()
}
</script>

<template>
  <p v-if="boughtError" class="load-error">{{ boughtError }}<button @click="retry(loadBought)">重试</button></p>
  <div class="toolbar">
    <span>{{ kols.length }} 位作者</span>
    <SortMenu v-model="sort" :items="sorts" />
  </div>
  <ul class="rows">
    <li v-for="{ kol, folders } in kols" :key="kol.id" class="kol" :class="{ pinned: kol.pinned }" @click="router.push(`/bought/${kol.id}`)">
      <Face :kol="kol" />
      <div class="text">
        <p class="name">{{ kol.name }}</p>
        <p class="muted"><span v-if="kol.pinned" class="pin">置顶</span>已购买 {{ folders.length }} 个资源<span v-if="folders.some(f => f.has_update)" class="fresh">有更新</span></p>
      </div>
      <Menu class="more" label="更多" :items="{ pin: kol.pinned ? '取消置顶' : '置顶' }" @pick="pin(kol)">
        <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
      </Menu>
      <!-- One row; how many there are in all stands above it. -->
      <div class="goods"><Front v-for="f in folders.slice(0, 4)" :key="f.folder_id" :cover="f.cover_url" :down="f.down" /></div>
    </li>
  </ul>
</template>

<style>
.rows .kol { flex-wrap: wrap; row-gap: 0; }
.goods { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); flex-basis: 100%; gap: 8px; margin: 0 12px 16px 0; }
</style>
