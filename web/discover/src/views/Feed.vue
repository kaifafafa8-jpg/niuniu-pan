<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { followChanges } from '../api'
import Following from '../Following.vue'
import PostList from '../PostList.vue'
import { token } from '../shell'

const route = useRoute()
const inFront = computed(() => route.name === 'feed' && !route.query.view)

type Tab = 'all' | 'following'
const tab = ref<Tab>('all')
const all = ref<InstanceType<typeof PostList>>()
const following = ref<InstanceType<typeof PostList>>()

// Both lists stay and keep their place. 关注 is loaded at its first visit, and again when the user has
// followed or unfollowed someone since.
const visited = ref(false)
let seen = 0
function pick(t: Tab) {
  const again = tab.value === t
  tab.value = t
  const list = (t === 'all' ? all : following).value
  if (again || (t === 'following' && seen !== followChanges.value)) list?.refresh()
  if (t === 'following') {
    visited.value = true
    seen = followChanges.value
  }
}
</script>

<template>
  <section class="layer feed">
    <header class="tabs" role="tablist">
      <button class="plain" role="tab" :aria-selected="tab === 'all'" @click="pick('all')">推荐</button>
      <button class="plain" role="tab" :aria-selected="tab === 'following'" @click="pick('following')">关注</button>
    </header>
    <div class="lists">
      <PostList ref="all" :class="{ off: tab !== 'all' }" path="/feed" :active="inFront && tab === 'all'"><Following /></PostList>
      <PostList v-if="visited && token" ref="following" :class="{ off: tab !== 'following' }" path="/feed?following=1" :active="inFront && tab === 'following'">
        <Following />
        <template #empty>
          <div class="blank">
            <p class="blank-title">这里还没有帖子</p>
            <p class="muted">在「推荐」里点【关注】，<br />对方发的帖子会按时间出现在这里</p>
            <button class="primary" @click="pick('all')">去推荐</button>
          </div>
        </template>
      </PostList>
    </div>
  </section>
  <RouterView :key="String($route.params.id)" />
</template>

<style>
.feed { display: flex; flex-direction: column; }
.tabs { flex: none; display: flex; gap: 20px; padding: calc(var(--top) + 12px) 16px 0; border-bottom: 1px solid var(--line); }
.tabs button { position: relative; height: 44px; color: var(--muted); font: 600 20px/1 var(--serif); }
.tabs button:active { background: none; }
.tabs button[aria-selected='true'] { color: var(--ink); }
.tabs button[aria-selected='true']::after { content: ''; position: absolute; left: 0; right: 0; bottom: -1px; height: 2px; background: var(--ink); }
.lists { position: relative; flex: 1; min-height: 0; }
.lists > .posts { position: absolute; inset: 0; }
.lists > .off { visibility: hidden; }

.blank { display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 16vh 32px 0; text-align: center; }
.blank-title { font: 600 18px/1.4 var(--serif); }
.blank .muted { font-size: 14px; line-height: 1.7; }
.blank button { margin-top: 14px; }
</style>
