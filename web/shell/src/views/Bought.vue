<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { call, errorText } from '../api'
import { bought, boughtError, loadBought, pinnedFirst, type Kol } from '../bought'
import { retry } from '../connect'
import Face from '../Face.vue'
import Menu from '../Menu.vue'
import SortMenu from '../SortMenu.vue'
import { notify, sorted, stored } from '../ui'

// 已购买 in 网盘: the KOLs from whom something was bought. A tap leads to the folders (BoughtKol.vue).
const router = useRouter()
const sorts = { recent: '最近购买', most: '最多购买', name: '名字顺序', name_desc: '名字倒序' }
const sort = stored('sort_kols', Object.keys(sorts) as (keyof typeof sorts)[])

const kols = computed(() => {
  // In the order of the last purchase, as the server lists them.
  const all = new Map<string, { kol: Kol; count: number; fresh: boolean }>()
  for (const { kol, has_update } of bought.value ?? []) {
    const k = all.get(kol.id) ?? { kol, count: 0, fresh: false }
    all.set(kol.id, { kol, count: k.count + 1, fresh: k.fresh || has_update })
  }
  const list = [...all.values()]
  return pinnedFirst(sort.value === 'most' ? list.sort((a, b) => b.count - a.count) : sorted(list, sort.value, k => k.kol.name), k => k.kol.pinned)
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
    <li v-for="{ kol, count, fresh } in kols" :key="kol.id" :class="{ pinned: kol.pinned }" @click="router.push(`/bought/${kol.id}`)">
      <span class="who-face"><Face :kol="kol" /><i v-if="fresh" class="new" role="img" aria-label="有更新" /></span>
      <div class="text">
        <p class="name">{{ kol.name }}</p>
        <p class="muted"><span v-if="kol.pinned" class="pin">置顶</span>已购买 {{ count }} 个资源</p>
      </div>
      <Menu class="more" label="更多" :items="{ pin: kol.pinned ? '取消置顶' : '置顶' }" @pick="pin(kol)">
        <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
      </Menu>
    </li>
  </ul>
</template>

<style>
.who-face { position: relative; flex: none; }
.who-face .new { position: absolute; top: -1px; right: -1px; width: 12px; height: 12px; border: 2px solid var(--paper); border-radius: 50%; background: #d9362b; }
</style>
