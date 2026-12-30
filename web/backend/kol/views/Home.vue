<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { api, errorText } from '../../shared/client'
import Phone from '../../shared/Phone.vue'
import type { Me } from '../types'

// The KOL's own page as users see it.
const emit = defineEmits<{ close: [] }>()
const dialog = useTemplateRef('dialog')
const me = ref<Me>()
const error = ref('')
onMounted(() => {
  dialog.value!.showModal()
  api<Me>('GET', '/me').then(r => (me.value = r), e => (error.value = errorText(e)))
})
</script>

<template>
  <dialog ref="dialog" class="home" aria-labelledby="home-title" @close="emit('close')">
    <Phone v-if="me" :find="me.find" :at="`#/kols/${me.id}`" />
    <aside>
      <h3 id="home-title">我的主页</h3>
      <p v-if="error" class="err">{{ error }}</p>
      <p>用户手机上看到的就是这样：只有已发布的帖子。</p>
      <p class="muted">这里没登录：没有【关注】；左上角的返回、【获得资源】和【购买资源】点了没有反应。</p>
      <button @click="dialog!.close()">关闭</button>
    </aside>
  </dialog>
</template>

<style>
dialog.home { width: fit-content; max-width: calc(100vw - 32px); }
dialog.home[open] { display: flex; gap: 28px; align-items: flex-start; }
.home .phone { height: min(812px, calc(100vh - 106px)); }
.home aside { width: 232px; }
@media (max-width: 720px) {
  dialog.home[open] { flex-direction: column; }
}
</style>
