<script setup lang="ts">
import { useRouter } from 'vue-router'
import Credential from '../Credential.vue'
import Sheet from '../Sheet.vue'
import { closeSheet } from '../ui'

const close = () => closeSheet(router)
const router = useRouter()
</script>

<template>
  <Sheet @close="close">
    <h2>账号信息</h2>
    <Credential />
    <p class="muted keep">请截屏保存。换手机或重装后，用恢复码或这张二维码找回账号。</p>
    <button class="primary go" @click="close">我知道了</button>
  </Sheet>
</template>
