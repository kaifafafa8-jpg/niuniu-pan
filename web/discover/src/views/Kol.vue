<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { followed, request, type KolPage } from '../api'
import Avatar from '../Avatar.vue'
import Clamp from '../Clamp.vue'
import FollowButton from '../FollowButton.vue'
import PostList from '../PostList.vue'
import { count } from '../ui'

const props = defineProps<{ id: string }>()
const route = useRoute()
const router = useRouter()

// The name and the face come along from the post that was tapped; the rest follows.
const { name = '', avatar_url = null } = history.state as { name?: string; avatar_url?: string | null }
const kol = ref<KolPage>()
const load = () => request<KolPage>('GET', `/kols/${props.id}`).then(k => (kol.value = k), () => {})
const face = computed(() => kol.value ?? { id: props.id, name, avatar_url })

// The count already has this user in it if they followed before the page asked.
const fans = computed(() => kol.value && kol.value.fans + Number(!!followed.value?.has(props.id)) - Number(kol.value.followed))
</script>

<template>
  <section class="layer sub">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="router.back()"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <PostList :path="`/feed?kol_id=${id}`" :active="!route.query.view" own @fresh="load">
      <div class="profile">
        <div class="top"><Avatar :kol="face" /><FollowButton :id="id" /></div>
        <h1>{{ face.name }}</h1>
        <p class="fans"><template v-if="fans !== undefined"><b>{{ count(fans) }}</b> 粉丝</template></p>
        <Clamp v-if="kol?.bio" :text="kol.bio" />
      </div>
    </PostList>
  </section>
</template>

<style>
.sub { z-index: 10; display: flex; flex-direction: column; }
.sub .posts { flex: 1; min-height: 0; height: auto; padding-bottom: var(--bottom); }
.subhead { flex: none; padding: calc(var(--top) + 4px) 4px 0; }
.back { display: flex; align-items: center; justify-content: center; width: 44px; height: 44px; }
.back svg { width: 24px; height: 24px; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }

.profile { padding: 4px 16px 18px; border-bottom: 1px solid var(--line); }
.profile .avatar { --size: 72px; }
.profile .top { display: flex; align-items: center; justify-content: space-between; }
.profile .follow { height: 36px; padding: 0 20px; border-radius: 18px; font-size: 15px; }
.profile .follow:not(.on) { background: var(--ink); color: var(--paper); }
.profile h1 { margin-top: 12px; overflow-wrap: break-word; }
.fans { min-height: 22px; margin: 2px 0 8px; color: var(--muted); font-size: 14px; }
.fans b { color: var(--ink); font-weight: 600; font-variant-numeric: tabular-nums; }
</style>
