<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, ask, call, errorText, me, order, refreshMe, result, state, type Resource } from '../api'
import { retry } from '../connect'
import Credential from '../Credential.vue'
import Sheet from '../Sheet.vue'
import { back, closeSheet, notify, owned, toDrive } from '../ui'

// Buying a membership, or a resource (?fid=…), in one sheet over the page the user is on. Whether it was paid is only ever
// the server's word (ask), never a guess from here.
const router = useRouter()
const route = useRoute()

// The player of another film below this sheet. Leaving for elsewhere takes its place in the history too, or the
// back key would lead to it from there. The address says whether that film may still be watched: after a restart
// it is asked for anew, and once it is refused, Folder.vue puts this sheet over the folder instead.
const filmBelow = () => /\/videos\/\d+$/.test(history.state.back)
function dropFilm(then: () => void) {
  const off = router.afterEach(() => (off(), then()))
  router.back()
}
function close() {
  const { params, path } = route
  if (params.vid || !filmBelow()) closeSheet(router)
  else dropFilm(() => back(router, path))
}

// The server has its own prices and charges those; these are for show.
const plans = [{ months: 6, price: 300 }, { months: 3, price: 200 }, { months: 1, price: 100 }]
const perMonth = (p: { months: number; price: number }) => `${p.price % p.months ? '约' : ''}¥${Math.round(p.price / p.months)}/月`
const methods = { wechat: '微信支付', alipay: '支付宝' }

// The app was stopped, or logged out, in the middle of this payment. One whose sheet the user has closed is
// followed in the background only; here the user starts anew.
const resumed = order.value?.left ? undefined : order.value?.all.slice(-1)[0]
let mine = resumed?.id // the order this sheet waits for
const fid = resumed ? resumed.resource?.fid : (route.query.fid as string | undefined)
const resource = shallowRef(resumed?.resource)
const step = ref<'plan' | 'pay' | 'wait'>(resumed ? 'wait' : fid ? 'pay' : 'plan')
const view = computed(() => result.value?.status ?? step.value)
const plan = shallowRef(plans.find(p => p.months === resumed?.months) ?? plans[0])
const method = ref<keyof typeof methods>('wechat')
// The video that led here, with what its folder page needs: that page may be gone by the time it is paid.
const { name = '', seen = '' } = (history.state ?? {}) as { name?: string; seen?: string }
const to = resumed ? resumed.to
  : route.query.vid ? { fid: route.params.fid as string, vid: route.query.vid as string, name, seen } : undefined

// What a resource costs is the server's word too, and whether it can be bought: that is the answer.
const failed = ref('') // it could not be read, or it is gone
const missing = ref(false)
async function loadResource() {
  failed.value = ''
  try {
    const { bought, count, ...r } = await call<Omit<Resource, 'fid'> & { bought: boolean; count: number }>('GET', `/folders/${fid}`)
    if (gone || result.value) return false
    if (bought) {
      owned.value = { fid: fid!, on: true } // 发现 did not know
      notify('这个资源你已经买过了')
      see({ ...r, fid: fid! })
      return false
    }
    resource.value = { ...r, fid: fid! }
    // The KOL has deleted all of it. Once there is something in it again, it is for sale again.
    if (!count) failed.value = '里面暂时没有内容，不能购买'
    return !!count
  } catch (e) {
    missing.value = e instanceof ApiError && e.code === 'NOT_FOUND'
    failed.value = missing.value ? '内容已下架，无法购买' : errorText(e, '加载失败')
    return false
  }
}
// 查看资源: to the folders of this KOL in 网盘.
function see({ kol, fid }: Resource) {
  toDrive({ kid: kol.id, fid })
  close()
}

// The page behind may show a membership from before a payment that came in late: buying again then has to
// say 续费 and how many days there are.
refreshMe().catch(() => {})

let shown = 0 // when the present view came up, and the price on it
watch([view, () => resource.value?.price], () => (shown = Date.now()))

let gone = false
const busy = ref(false)
const error = ref('')
async function pay() {
  // The second half of a double tap on 继续: this button has come up under the finger, still unread. Or the price has changed.
  if (Date.now() - shown < 400) return
  const what = resource.value ? { folder_id: resource.value.fid, price: resource.value.price } : { months: plan.value.months, from: to?.fid ?? null }
  busy.value = true
  error.value = ''
  try {
    // The money for an earlier order may have come in just now. Then a second payment must not start.
    await ask()
    if (gone || view.value !== 'pay') return
    const { id, pay_url } = await call<{ id: string; pay_url: string }>('POST', '/orders', { ...what, method: method.value })
    if (gone || view.value !== 'pay') return
    // A resource has one order, however often the user tries: so nobody can pay for it twice.
    const before = (order.value?.all ?? []).filter(o => o.id !== id)
    order.value = { all: [...before, resource.value ? { id, resource: resource.value } : { id, months: plan.value.months, to }] }
    mine = id
    step.value = 'wait'
    answer.value = ''
    location.href = pay_url
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    // Bought on another phone meanwhile, taken down, emptied, or at another price now.
    if (fid && ['INVALID_STATE', 'NOT_FOUND', 'FOLDER_EMPTY', 'PRICE_CHANGED'].includes(code) && !(await loadResource())) return
    // It is there, but the server has no orders until the payment company is connected (contract M6).
    error.value = code === 'NOT_FOUND' ? '支付还没有开放，请联系管理员开通'
      : code === 'PRICE_CHANGED' ? '价格刚有变化，请看过再付'
      : errorText(e, '下单失败，请重试或换一种支付方式')
  } finally {
    busy.value = false
  }
}

// App.vue asks by itself every 3 seconds. This is the same by a tap, but it also says "not yet".
const asking = ref(false)
const answer = ref('')
async function refresh() {
  asking.value = true
  answer.value = ''
  try {
    await ask()
    answer.value = '还没有收到付款'
  } catch (e) {
    answer.value = errorText(e, '网络异常，请重试')
  }
  asking.value = false
}

watch(order, o => {
  if (view.value !== 'wait' || o?.all.some(one => one.id === mine)) return
  notify('订单已超时，没有收到付款')
  close()
})

// The resource that the answer is about.
const bought = computed(() => result.value?.order.resource)

// On to the video, in the place of this sheet: its page asks /play by itself.
function finish() {
  if (gone) return // a second tap
  const { to } = result.value!.order
  if (!to) return close()
  const go = () => router.replace({ path: `/folders/${to.fid}/videos/${to.vid}`, state: { name: to.name, seen: to.seen } })
  if (filmBelow()) dropFilm(go)
  else go()
}

// Also for 重新支付: the order may have run out, and a new one is made at the price of now.
watch(step, s => s === 'pay' && fid && loadResource(), { immediate: true })
onBeforeUnmount(() => {
  gone = true
  if (state.value !== 'ready') return // thrown out by a login elsewhere: the sheet comes back after the next one
  result.value = null
  if (order.value) order.value = { ...order.value, left: true }
})
</script>

<template>
  <Sheet @close="view === 'paid' && !bought ? finish() : close()">
    <template v-if="view === 'plan'">
      <h2>{{ me!.is_member ? '续费大会员' : '开通大会员' }}</h2>
      <p v-if="me!.is_member" class="muted">剩余的 {{ me!.member_days_left }} 天会保留，新买的天数接在后面</p>
      <p v-if="order" class="muted">上一笔付款还没有结果。付过款就不用再付</p>
      <p class="benefit"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="m3 8.5 3.2 3.2L13 5" /></svg>完整观看保存到网盘里的所有视频</p>
      <p class="muted except">个人私密网盘 | 播放流畅高清 | 保存数量不限</p>
      <div class="plans" role="radiogroup" aria-label="时长">
        <button v-for="p in plans" :key="p.months" role="radio" :aria-checked="p === plan" @click="plan = p">
          <span v-if="p === plans[0]" class="best">最划算</span>
          {{ p.months }} 个月<b>¥{{ p.price }}</b><span class="muted">{{ perMonth(p) }}</span>
        </button>
      </div>
      <button class="pay go" @click="step = 'pay'">继续</button>
    </template>

    <template v-else-if="view === 'pay'">
      <h2 v-if="fid">请选择支付方式</h2>
      <header v-else class="step">
        <button class="plain back" aria-label="返回" @click="busy || (step = 'plan')"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg></button>
        <h2>请选择支付方式</h2>
      </header>
      <div class="box bill">
        <p v-if="failed" class="err">{{ failed }}<button v-if="!missing" class="plain" @click="retry(loadResource)">重试</button></p>
        <template v-else-if="fid">
          <div><p>{{ resource?.name ?? '加载中…' }}</p><p class="muted">{{ resource?.kol.name }}&nbsp;</p></div>
          <b v-if="resource">¥{{ resource.price }}</b>
        </template>
        <template v-else>
          <div><p>网盘大会员</p><p class="muted">{{ plan.months }} 个月（{{ plan.months * 30 }} 天）</p></div>
          <b>¥{{ plan.price }}</b>
        </template>
      </div>
      <div class="box" role="radiogroup" aria-label="支付方式">
        <button v-for="(text, key) in methods" :key="key" class="plain method" role="radio" :aria-checked="key === method" @click="busy || (method = key)">
          <svg v-if="key === 'wechat'" viewBox="0 0 24 24" aria-hidden="true"><rect width="24" height="24" rx="6" fill="#07c160" /><path fill="#fff" d="M10 5.5c-3.3 0-6 2.1-6 4.8 0 1.5.9 2.8 2.2 3.7l-.5 1.7 2-1c.6.2 1.2.3 1.9.3-.7-3.2 2.2-5.7 5.9-5.7C14.9 7 12.7 5.5 10 5.5Z" /><path fill="#fff" d="M20 14c0-2.2-2.2-4-4.9-4s-4.9 1.8-4.9 4 2.2 4 4.9 4c.6 0 1.1-.1 1.6-.2l1.6.8-.4-1.4c1.3-.7 2.1-1.9 2.1-3.2Z" /></svg>
          <svg v-else viewBox="0 0 24 24" aria-hidden="true"><rect width="24" height="24" rx="6" fill="#1677ff" /><path fill="none" stroke="#fff" stroke-width="1.7" stroke-linecap="round" d="M6 7.5h12M12 4.8v5.7M7.5 10.5H16c-1 3.5-4 6.8-9.5 8M8.5 12.5c2 3 5 5 9.5 6" /></svg>
          {{ text }}<i class="dot" />
        </button>
      </div>
      <p v-if="error" class="err" role="alert">{{ error }}</p>
      <button class="pay go" :disabled="busy || !!failed || (!!fid && !resource)" @click="pay">{{ busy ? '正在下单…' : '确认支付' }}</button>
    </template>

    <template v-else-if="view === 'wait'">
      <h2>等待支付结果</h2>
      <div class="waiting">
        <i class="spin" />
        <p>付过款就不用再付，到账后自动{{ resource ? '放进网盘' : '开通' }}</p>
        <p class="muted" role="status">{{ answer }}</p>
      </div>
      <button class="go" :disabled="asking" @click="refresh">{{ asking ? '查询中…' : '刷新支付结果' }}</button>
      <p class="muted retry">没付成功？<button class="plain" @click="step = 'pay'">重新支付</button></p>
    </template>

    <template v-else-if="view === 'paid'">
      <h2>支付成功</h2>
      <p class="total">{{ bought ? `${bought.kol.name}，${bought.name}` : `大会员剩余 ${me!.member_days_left} 天` }}</p>
      <Credential />
      <template v-if="bought">
        <p class="muted keep">资源购买永久有效，请截图保存用户凭证。换手机或重装 App 后，用恢复码或这张二维码找回账号和已购资源。</p>
        <button class="primary go" @click="gone || see(bought)">查看资源</button>
      </template>
      <template v-else>
        <p class="muted keep">请截屏保存。换手机或重装后，用恢复码或这张二维码找回账号和会员。</p>
        <button class="primary go" @click="finish">我知道了</button>
      </template>
    </template>

    <template v-else-if="view === 'refund'">
      <h2>这笔钱会退给你</h2>
      <p class="wrong">这次付款没有把「{{ bought!.name }}」放进网盘：钱到账时它已经下架，或者你之前就买到了。请联系管理员退款，报上用户 ID {{ me!.id }}。</p>
      <button class="primary go" @click="close">我知道了</button>
    </template>

    <template v-else>
      <h2>{{ bought ? '没有买到' : '没有开通' }}</h2>
      <p class="wrong">收到的金额和订单不符，所以{{ bought ? `「${bought.name}」没有放进网盘` : '没有开通大会员' }}。请不要再次付款，联系管理员处理，报上用户 ID {{ me!.id }}。</p>
      <button class="primary go" @click="close">我知道了</button>
    </template>
  </Sheet>
</template>

<style>
.benefit { display: flex; align-items: center; gap: 8px; margin: 14px 20px 0; }
.sheet > .muted.except { margin: 2px 20px 0 46px; }
.benefit svg { flex: none; width: 18px; height: 18px; fill: none; stroke: var(--pay); stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }

.plans { display: flex; gap: 10px; margin: 30px 20px 0; }
/* The ring is a shadow: a thicker border would move what is inside. */
.plans button { position: relative; flex: 1; display: flex; flex-direction: column; align-items: center; min-width: 0; padding: 18px 4px 12px; border-radius: 12px; background: none; }
.plans button[aria-checked=true] { border-color: var(--pay); background: var(--surface); box-shadow: inset 0 0 0 1px var(--pay); }
.plans b { margin: 4px 0 2px; font-size: 24px; line-height: 1.3; font-weight: 600; }
.best { position: absolute; top: -11px; padding: 1px 10px; border-radius: 6px; background: var(--pay); color: #fff; font-size: 12px; line-height: 20px; }

.step { display: flex; align-items: center; margin-top: -10px; }
.sheet .step h2 { margin: 0 52px 0 0; }
.box { margin: 14px 20px 0; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); }
.bill { display: flex; align-items: center; justify-content: space-between; padding: 12px 16px; }
.bill > div { min-width: 0; margin-right: 12px; overflow-wrap: break-word; }
.bill .err button { margin-left: 10px; color: inherit; text-decoration: underline; }
.bill b { flex: none; font-size: 22px; font-weight: 600; }
.box .method { display: flex; align-items: center; gap: 12px; width: 100%; height: 56px; padding: 0 16px; }
.method + .method { border-top: 1px solid var(--line); border-radius: 0; }
.method svg { width: 26px; height: 26px; }
.dot { width: 20px; height: 20px; margin-left: auto; border: 1px solid var(--muted); border-radius: 50%; }
.method[aria-checked=true] .dot { border: 6px solid var(--pay); }

.waiting { display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 26px 20px 4px; text-align: center; }
.waiting .spin { margin-bottom: 12px; border-color: var(--line); border-top-color: var(--pay); }
/* Its line is kept free, so the button does not move under the finger. */
.waiting .muted { min-height: 20px; }
.sheet > .retry { margin-top: 4px; text-align: center; }
.retry button { padding: 12px 8px; color: var(--ink); text-decoration: underline; }
.total { margin: 4px 20px 0; overflow-wrap: break-word; }
.wrong { margin: 12px 20px 0; line-height: 1.7; }
</style>
