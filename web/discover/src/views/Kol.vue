<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { follows, request, type KolPage } from '../api'
import Avatar from '../Avatar.vue'
import Clamp from '../Clamp.vue'
import FollowButton from '../FollowButton.vue'
import PostList from '../PostList.vue'
import { count } from '../../../count'

const props = defineProps<{ id: string }>()
const route = useRoute()
const router = useRouter()

// The name and the face come along from the post that was tapped; the rest follows.
const { name = '', avatar_url = null } = history.state as { name?: string; avatar_url?: string | null }
const kol = ref<KolPage>()
const answered = ref(false)
const load = () => request<KolPage>('GET', `/kols/${props.id}`).then(k => (kol.value = k), () => {}).then(() => (answered.value = true))
const face = computed(() => kol.value ?? { id: props.id, name, avatar_url })

// What he has decides which tabs there are: none for one kind alone. 付费精品 is in the order that he gave it.
type Tab = '' | 'resource' | 'paid'
const tabs = computed(() => {
  const { kinds = [] } = kol.value ?? {}
  if (kinds.length < 2) return []
  return ([['', '全部'], ['resource', '免费资源'], ['paid', '付费精品']] as [Tab, string][]).filter(([t]) => !t || kinds.includes(t))
})
const picked = ref<Tab>('')
const tab = computed(() => (tabs.value.some(([t]) => t === picked.value) ? picked.value : ''))
// The last list may have been scrolled far down: the next one begins at its first post, with the tabs above it.
const profile = ref<HTMLElement>()
function pick(t: Tab) {
  const list = profile.value!.parentElement!
  list.scrollTop = Math.min(list.scrollTop, profile.value!.offsetHeight)
  picked.value = t
}

// The count already has this user in it if they followed before the page asked.
const fans = computed(() => kol.value && kol.value.fans + Number(follows(props.id)) - Number(kol.value.followed))

// The phone in the back offices opens right here. With no page of ours before this one, history.back() would turn back the
// page around the frame.
const back = () => history.state.back && router.back()
</script>

<template>
  <section class="layer sub">
    <header class="subhead">
      <button class="plain back" aria-label="返回" @click="back"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
    </header>
    <PostList :path="`/feed?kol_id=${id}${tab && `&kind=${tab}`}`" :active="!route.query.view" own :pins="tab !== 'paid'" @fresh="load">
      <div ref="profile" class="profile" :class="{ over: tabs.length }">
        <div class="top">
          <Avatar :kol="face" />
          <div>
            <h1>{{ face.name }}</h1>
            <p class="fans"><template v-if="fans !== undefined"><b>{{ count(fans) }}</b> 粉丝</template></p>
          </div>
        </div>
        <Clamp v-if="kol?.bio" :text="kol.bio" />
        <!-- Not before it is known if there is a bio above it, or it would jump from under the finger. -->
        <FollowButton v-if="answered" :kol="face" />
      </div>
      <nav v-if="tabs.length" class="kinds" role="tablist">
        <button v-for="[t, name] in tabs" :key="t" class="plain" role="tab" :aria-selected="t === tab" @click="pick(t)">{{ name }}</button>
      </nav>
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
.profile.over { padding-bottom: 6px; border: none; }
.kinds { position: sticky; top: 0; z-index: 5; display: flex; gap: 24px; padding: 0 16px; border-bottom: 1px solid var(--line); background: var(--paper); }
.kinds button { position: relative; height: 44px; color: var(--muted); font-size: 16px; }
.kinds button:active { background: none; }
.kinds button[aria-selected='true'] { color: var(--ink); font-weight: 600; }
.kinds button[aria-selected='true']::after { content: ''; position: absolute; left: 0; right: 0; bottom: -1px; height: 2px; background: var(--ink); }
.profile .top { display: flex; align-items: center; gap: 16px; margin-bottom: 12px; }
.profile .avatar { --size: 72px; flex: none; }
.profile .top > div { min-width: 0; }
.profile h1 { overflow-wrap: break-word; }
.fans { min-height: 22px; margin-top: 2px; color: var(--muted); font-size: 14px; }
/* As wide and high as the buttons of the posts below it. */
.profile .follow { display: block; width: 100%; height: 44px; margin-top: 14px; border-radius: 8px; font-size: 15px; }
.profile .follow:not(.on) { background: var(--ink); color: var(--paper); }
.fans b { color: var(--ink); font-weight: 600; font-variant-numeric: tabular-nums; }
</style>
