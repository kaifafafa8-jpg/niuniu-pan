<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue'
import { duration, when } from '../../shared/format'
import { grades } from '../../shared/grades'
import { kinds, some, thing as named } from '../../shared/kinds'
import { diff } from '../diff'
import { keys } from '../keys'
import { labels, reasons, type Item, type Picture, type Verdict, type Video } from '../types'
import Player from './Player.vue'

// All of one item on one screen: the post on the left, one thing of it large in the middle, its folder on the right, the
// verdict at the bottom. Give it a :key, each item starts from its beginning. At the desk the number keys give the
// verdict, one for all of it; elsewhere, where a post is only looked up, they would change what is online by accident, and
// each button changes one thing at once: grade 0 takes the post down. locked: not yet.
const { item, before, desk, locked } = defineProps<{ item: Item; before?: Verdict['videos']; desk?: boolean; locked?: boolean }>()
const emit = defineEmits<{ verdict: [Verdict]; restore: []; mark: [id: string, reason: string | null] }>()
defineSlots<{ left(): unknown; right(): unknown }>()

// What there is to look at, in the order of the arrow keys: first what nobody has judged yet.
type Thing = { key: string; change: string | null; picture?: Pick<Picture, 'url'>; film?: { url: string; poster: string | null }; video?: Video }
const things = computed(() => {
  const all: Thing[] = [
    ...item.pictures.map((picture, i) => ({ key: `p${i}`, change: picture.change, picture })),
    ...(item.film ? [{ key: 'film', change: item.film.change, film: { url: item.film.url, poster: item.film.poster_url } }] : []),
    ...item.videos.map(video => ({
      key: video.id, change: video.change, video,
      ...(video.picture_url ? { picture: { url: video.picture_url } } : { film: { url: `/api/v1/review/hls/${video.id}.m3u8`, poster: video.cover_url } }),
    })),
  ]
  return [...all.filter(t => t.change !== 'same'), ...all.filter(t => t.change === 'same')]
})
const shown = ref<string>()
const thing = computed(() => things.value.find(t => t.key === shown.value) ?? things.value[0])
const player = useTemplateRef('player')
const words = useTemplateRef('words')

const below = ref(false) // there is more of the text further down
const measure = () => (below.value = words.value!.scrollHeight - words.value!.scrollTop - words.value!.clientHeight > 4)
const tight = ref(false) // the text needs the room: all pictures small in one row, they are large in the middle anyway
onMounted(async () => {
  measure()
  if (!below.value) return
  tight.value = true
  await nextTick()
  measure()
})

async function step(by: 1 | -1) {
  const next = things.value[things.value.indexOf(thing.value) + by]
  if (!next) return
  shown.value = next.key
  await nextTick()
  document.querySelector('.files .on')?.scrollIntoView({ block: 'nearest' })
}
// Down is always the next thing to look at, and the rest of a long text comes before the next picture.
const down = () => (below.value ? words.value!.scrollBy(0, words.value!.clientHeight - 40) : step(1))
// Sideways through a film, and at its end on to the next thing: one key walks through everything.
const side = (by: 1 | -1) => (player.value ? player.value.jump(by) : step(by))

const marks = ref<Verdict['videos']>({ ...before })
const why = (v: Video) => marks.value[v.id] ?? v.reason
function mark(v: Video, reason: string | null) {
  if (!desk) emit('mark', v.id, reason)
  else if (reason) marks.value[v.id] = reason
  else delete marks.value[v.id]
}
// The desk judges what is not refused yet; elsewhere what nobody has judged yet is left to the desk.
const markable = (v: Video) => v.status !== (desk ? 6 : 5)
const unmarked = computed(() => item.videos.filter(v => !why(v)))
// What goes online for the first time has at least one video or picture in its folder, if there is one.
const mayPass = computed(() => item.grade !== null || !item.media || unmarked.value.length > 0)
const what = computed(() => named(item.media))
const one = computed(() => (item.media === 'picture' ? '这张图片' : '这个视频'))

// A key pressed twice, or a double click, must not judge what has only just appeared.
let shownAt = performance.now()
const early = () => locked || performance.now() - shownAt < 400
watch(() => locked, () => (shownAt = performance.now())) // the 回车 that ends the lock may have been meant for the last one too
// The reasons take the place of the grades while one is asked for, for the whole item or for one video.
const asking = ref<{ video?: Video }>()
defineExpose({ asking })
const own = ref<string | null>(null)
const ownInput = useTemplateRef('ownInput')
function ask(video?: Video) {
  if (early()) return
  asking.value = { video }
  shownAt = performance.now()
  own.value = null
}
function answer(reason: string) {
  if (early()) return
  const { video } = asking.value!
  asking.value = undefined
  shownAt = performance.now()
  video ? mark(video, reason) : emit('verdict', { grade: 0, reason, videos: marks.value })
}
async function write() {
  own.value = ''
  await nextTick()
  ownInput.value!.focus()
}
const judge = (grade: number) => early() || !mayPass.value || emit('verdict', { grade, videos: marks.value })
const toggle = (v: Video) => early() || !markable(v) || (why(v) ? mark(v, null) : ask(v))

function digit(n: number) {
  // While he writes his own reason, the numbered ones are not on the screen.
  if (asking.value) return own.value !== null || (n === 6 ? write() : answer(reasons[n - 1]))
  if (desk && n < 5) n === 4 ? ask() : judge(n)
}
keys({
  ...Object.fromEntries([1, 2, 3, 4, 5, 6].map(n => [`Digit${n}`, () => digit(n)])),
  KeyV: () => desk && thing.value?.video && !asking.value && toggle(thing.value.video),
  Escape: () => (asking.value = undefined),
  Space: () => player.value?.toggle(),
  KeyM: () => player.value?.mute(),
  ArrowDown: down, ArrowUp: () => step(-1), ArrowRight: () => side(1), ArrowLeft: () => side(-1),
})

function waited(iso: string) {
  const min = Math.max(1, Math.floor((Date.now() - Date.parse(iso)) / 60000))
  return min < 60 ? `${min} 分钟` : min < 1440 ? `${Math.floor(min / 60)} 小时` : `${Math.floor(min / 1440)} 天`
}
const parts = computed(() => (item.text_before === null ? [{ text: item.text, change: null }] : diff(item.text_before, item.text)))
function count(list: { change: string | null }[], gone: number) {
  const n = list.filter(t => t.change === 'new').length
  return [n && `+${n}`, gone && `−${gone}`].filter(Boolean).join(' ')
}
// What is different from the last verdict: in the post itself, and in all.
const inPost = computed(() => {
  const pictures = count(item.pictures, item.pictures_gone), films = count(item.film ? [item.film] : [], item.films_gone)
  return [item.text_before !== null && '正文', pictures && `图片 ${pictures}`, films && `短片 ${films}`].filter(Boolean)
})
const changes = computed(() => {
  const videos = count(item.videos, item.videos_gone.length)
  return [...inPost.value, videos && `文件夹里的${what.value} ${videos}`].filter(Boolean).join('，') || '没有，和上次一样'
})
// Users read it as it stands here: pale beside what is to be judged.
const known = computed(() => desk && item.online && !item.rejected && !inPost.value.length)

const time = computed(() => {
  if (!desk) return item.published_at && `发布时间 ${when(item.published_at)}`
  // Only new videos move it.
  const moves = !item.published_at || unmarked.value.some(v => v.status === 5)
  return `通过后的发布时间 ${when(moves ? item.waiting_since! : item.published_at!)}`
})
// What the red button does, for this one. At the desk only what was sent in is refused, and what is online stays.
const no = computed(() => {
  if (!desk && item.kind === 'paid') return `谁都看不到${item.saves ? `，买过的 ${item.saves} 人要人工退款` : ''}`
  if (!desk) return `谁都看不到${item.saves && item.media ? `，保存过的 ${item.saves} 人也一样` : ''}`
  if (item.online) return item.hidden ? '帖子照旧隐藏' : '用户继续看旧版'
  return item.down_reason ? '帖子仍然下架' : '用户看不到，KOL 看到原因'
})
const day = computed(() => {
  const [, d] = when(item.day.date).match(/^(\S+) /)!
  return `${d}发的帖`
})
const state = computed(() => (item.online ? { kol: 'KOL 自己隐藏了', stopped: 'KOL 已停用，帖子一起隐藏', no: '用户看得到' }[item.hidden ?? 'no']
  : item.down_reason ? '已下架，用户看不到' : '还没上线过'))
const last = computed(() => item.rejected ?? item.refusal) // the refusal before this
</script>

<template>
  <div class="item">
    <section class="post">
      <header>
        <img v-if="item.kol.avatar_url" v-picture="item.kol.avatar_url" alt="" />
        <b>{{ item.kol.name }}</b>
        <span class="tag kind" :class="item.kind">{{ kinds[item.kind] }}{{ item.price ? ` ¥${item.price}` : '' }}</span>
        <span v-if="desk" class="tag label">{{ labels[item.label!] }}</span>
        <span v-if="desk" class="muted">等了 {{ waited(item.waiting_since!) }}</span>
        <span v-else class="tag">{{ state }}</span>
      </header>
      <p v-if="last" class="err">{{ item.refusal?.undo === 'undone' ? '撤回了的' : '上次' }}不通过：{{ last.reason }}（{{ when(last.at) }} {{ last.by }}）</p>
      <p v-if="!desk && item.waiting_since">正在等审核，要到【待审核】里审</p>
      <p v-if="!desk && item.grade !== null && (item.waiting_since || last)">下面是上次通过的那一版</p>
      <p v-if="desk && item.label !== 'new'">改动：{{ changes }}</p>
      <p v-if="item.videos_gone.length" class="gone" :title="item.videos_gone.join('、')">删掉的{{ what }}：{{ item.videos_gone.join('、') }}</p>
      <p v-if="time" class="muted">{{ time }}</p>
      <div ref="words" class="words" :class="{ old: known }" @scroll="measure">
        <template v-for="(p, i) in parts" :key="i"><ins v-if="p.change === 'new'">{{ p.text }}</ins><del v-else-if="p.change === 'gone'">{{ p.text }}</del><template v-else>{{ p.text }}</template></template>
        <span v-if="!item.text" class="muted">（没有正文）</span>
      </div>
      <p v-if="below" class="more">正文还没完，按 ↓</p>
      <div v-if="item.pictures.length || item.film" class="thumbs" :class="{ old: known, tight }">
        <button v-for="(p, i) in item.pictures" :key="i" :class="{ on: thing?.key === `p${i}` }" @click="shown = `p${i}`">
          <img v-picture="p.small_url" :alt="`第 ${i + 1} 张`" /><span v-if="p.change === 'new'" class="flag">新</span>
        </button>
        <button v-if="item.film" :class="{ on: thing?.key === 'film' }" @click="shown = 'film'">
          <img v-picture="item.film.poster_url" alt="短片" /><span class="flag">{{ item.film.change === 'new' ? '新短片' : '短片' }}</span>
        </button>
      </div>
    </section>

    <section class="board">
      <img v-if="thing?.picture" :key="thing.key" v-picture="thing.picture.url" alt="" />
      <Player v-else-if="thing?.film" ref="player" :key="thing.key" :url="thing.film.url" :poster="thing.film.poster" @end="step(1)" />
      <p v-else class="muted">{{ item.media ? '这条只有文字，文件夹也是空的。' : '这条只有文字。' }}</p>
      <div v-if="thing?.video" class="caption">
        <span>{{ thing.video.title }}<span v-if="why(thing.video)" class="err">　不通过：{{ why(thing.video) }}</span></span>
        <button v-if="markable(thing.video)" @click="toggle(thing.video)">{{ !why(thing.video) ? `只是${one}不通过` : desk ? `撤回，${one}可以` : `放回${one}` }}<kbd v-if="desk">V</kbd></button>
      </div>
    </section>

    <section class="files">
      <table class="day">
        <tr><th :title="`按发布时间算，${day}`">{{ day }}</th><th v-for="h in ['发帖', '进推荐', '顶级', '人上人', '不通过']" :key="h">{{ h }}</th></tr>
        <tr v-for="(row, i) in item.day.rows" :key="i" :class="{ here: i && Object.keys(kinds)[i - 1] === item.kind }">
          <td>{{ i ? Object.values(kinds)[i - 1] : '总共' }}</td><td v-for="(n, j) in row" :key="j" :class="{ zero: !n }">{{ n }}</td>
        </tr>
      </table>
      <header v-if="item.media"><b>{{ item.folder }}</b><span class="muted">{{ some(item.videos.length, item.media) }}</span></header>
      <p v-else class="muted without">普通帖没有文件夹。</p>
      <ol>
        <!-- In the order of the arrow keys. The number is the place in the folder. -->
        <li v-for="{ video: v, change } in things.filter(t => t.video)" :key="v!.id">
          <button :class="{ on: thing?.key === v!.id, old: change === 'same', no: why(v!) }" @click="shown = v!.id">
            <i>{{ item.videos.indexOf(v!) + 1 }}</i>
            <img v-if="v!.cover_url" v-picture="v!.cover_url" alt="" /><span v-else class="none">无封面</span>
            <span class="title" :title="v!.title">{{ v!.title }}</span>
            <span v-if="why(v!)" class="err">不通过</span>
            <span v-else-if="v!.status === 3">已通过</span>
            <span v-else-if="!desk">未审核</span>
            <span v-else-if="change === 'same'">上次看过</span>
            <span v-else-if="change === 'new'" class="fresh">新</span>
            <span v-if="!v!.picture_url" class="length">{{ duration(v!.duration_sec) }}</span>
          </button>
        </li>
      </ol>
    </section>

    <footer :class="{ asking }">
      <p v-if="item.down_reason" class="err down">已下架：{{ item.down_reason }}</p>
      <div class="left"><slot v-if="!asking" name="left" /></div>
      <div v-if="asking" class="verdict">
        <p>{{ asking.video ? `只是「${asking.video.title}」` : '整条' }}<br />不通过，为什么？</p>
        <form v-if="own !== null" @submit.prevent="own.trim() && answer(own.trim())">
          <input ref="ownInput" v-model="own" type="text" maxlength="50" placeholder="写给 KOL 看的原因，回车提交" @keydown.esc="$event.isComposing || (own = null)" />
        </form>
        <template v-else>
          <button v-for="(r, i) in reasons" :key="r" @click="answer(r)"><kbd class="lead">{{ i + 1 }}</kbd>{{ r }}</button>
          <button @click="write"><kbd class="lead">6</kbd>自己写</button>
        </template>
        <button class="quiet" @click="asking = undefined">返回<kbd>Esc</kbd></button>
      </div>
      <div v-else class="verdict">
        <template v-if="desk || item.grade !== null">
          <button v-for="g in grades" :key="g.grade" class="grade" :class="{ was: desk && item.grade === g.grade }" :disabled="locked || !mayPass || !desk && item.grade === g.grade" @click="judge(g.grade)">
            <b><kbd v-if="desk" class="lead">{{ g.grade }}</kbd>{{ g.name }}</b>
            <small>{{ !mayPass ? `没有能看的${what}` : item.grade === g.grade ? (desk ? '原来的等级' : '现在') : ['进推荐，+12 小时', '进推荐', '只在关注和主页'][g.grade - 1] }}</small>
          </button>
        </template>
        <button v-if="desk || item.online" class="grade no" :disabled="locked" @click="ask()">
          <b><kbd v-if="desk" class="lead">4</kbd>{{ desk ? '不通过' : '下架' }}</b><small>{{ no }}</small>
        </button>
        <button v-else-if="item.down_reason" class="grade restore" :disabled="locked" @click="early() || emit('restore')"><b>恢复</b><small>和下架前一样</small></button>
      </div>
      <div class="right"><slot v-if="!asking" name="right" /></div>
    </footer>
  </div>
</template>

<style>
.item { flex: 1; min-height: 0; display: grid; grid-template: minmax(0, 1fr) auto / 420px minmax(0, 1fr) 400px; width: 100%; max-width: 1760px; max-height: 1000px; margin: 0 auto; }
.item > section { min-height: 0; margin: 0; padding: 14px 16px; display: flex; flex-direction: column; }
.item p { margin: 0; }
.item .old { opacity: .6; }
.item .gone { flex: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.item .post header { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
.item .post header img { width: 32px; height: 32px; border-radius: 50%; object-fit: cover; }
.item .post header b { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.item .post header .tag, .item .post header .muted { flex: none; }
.item .label { border-color: var(--clay); color: var(--clay); }
.item .post header .kind { margin: 0; }
.item .words { flex: 0 1 auto; min-height: 72px; margin-top: 8px; overflow-y: auto; font-size: 15px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.item ins { background: var(--good-ground); text-decoration: none; }
.item del { background: var(--danger-ground); color: var(--danger); }
.item .more { color: var(--clay); font-size: 13px; }
.item .thumbs { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; margin-top: 10px; }
.item .thumbs button { position: relative; height: min(120px, 14vh); padding: 0; overflow: hidden; border-width: 2px; background: #f0eee6; }
.item .thumbs.tight { grid-template-columns: repeat(9, 1fr); gap: 3px; }
.item .thumbs.tight button { height: 44px; }
.item .thumbs.tight .flag { left: 0; top: 0; padding: 0 3px; }
.item .thumbs button.on { border-color: var(--ink); }
.item .thumbs img { display: block; width: 100%; height: 100%; object-fit: contain; }
.item .flag { position: absolute; left: 4px; top: 4px; padding: 0 6px; border-radius: 4px; background: rgba(31, 30, 29, .75); color: #fff; font-size: 12px; line-height: 18px; }

.item .board { border: solid var(--line); border-width: 0 1px; }
.item .board > img { flex: 1; min-height: 0; width: 100%; object-fit: contain; }
.item .board .player { flex: 1; }
.item .board > p { margin: auto; }
.item .caption { display: flex; gap: 12px; align-items: center; justify-content: space-between; min-height: 34px; margin-top: 6px; }
.item .caption > span { min-width: 0; overflow: hidden; max-height: 3.3em; }

.item .files { padding: 14px 0 0; }
/* What the KOL has posted that day: small, the folder below needs the room. */
.item .day { flex: none; width: auto; margin: 0 16px 12px; font-size: 13px; }
.item .day th, .item .day td { padding: 2px 0; border: none; text-align: right; }
.item .day th:first-child, .item .day td:first-child { text-align: left; }
.item .day th { font-size: 12px; }
.item .day tr:hover td { background: none; }
.item .day tr:nth-child(2) td { border-bottom: 1px solid var(--line); }
.item .day .here td:first-child { font-weight: 600; }
.item .day .zero { color: #b9b6aa; }
.item .files .without { padding: 10px 16px; border-top: 1px solid var(--line); }
.item .files header { display: flex; gap: 8px; justify-content: space-between; padding: 10px 16px 8px; border: solid var(--line); border-width: 1px 0; }
.item .files header b { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.item .files header .muted { flex: none; }
.item ol { flex: 1; margin: 0; padding: 0; overflow-y: auto; list-style: none; }
.item li button { display: flex; align-items: center; gap: 8px; width: 100%; height: 27px; padding: 0 16px 0 8px; border: none; border-radius: 0; background: none; font-size: 13px; text-align: left; }
.item li button:hover { background: #f5f3ec; }
.item li button.on { background: #ebe8dd; opacity: 1; }
.item li i { width: 22px; flex: none; color: var(--muted); font-style: normal; text-align: right; font-variant-numeric: tabular-nums; }
.item li img, .item li .none { width: 40px; height: 22px; flex: none; border-radius: 3px; object-fit: cover; background: #f0eee6; color: var(--muted); font-size: 10px; line-height: 22px; text-align: center; }
.item li .title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.item li .title ~ span { flex: none; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
.item li .title ~ .fresh { color: var(--clay); }
.item li .title ~ .err { color: var(--danger); }
.item li .no .title { text-decoration: line-through; }

.item footer { grid-column: 1 / -1; display: grid; grid-template-columns: 1fr auto 1fr; gap: 4px 16px; align-items: center; min-height: 72px; padding: 6px 16px; border-top: 1px solid var(--line); }
.item footer.asking { background: var(--danger-ground); }
.item .down { grid-column: 1 / -1; text-align: center; }
.item .left { min-width: 0; }
.item .right { text-align: right; }
.item .verdict { display: flex; gap: 8px; align-items: center; }
.item .verdict p { max-width: 220px; overflow: hidden; color: var(--danger); font-size: 13px; }
.item .verdict form { width: 420px; }
.item .grade { min-width: 116px; padding: 5px 12px; line-height: 1.35; }
.item .grade b, .item .grade small { display: block; }
.item .grade b { font-size: 16px; }
.item .grade small { color: var(--muted); }
.item .grade.was { border-color: var(--ink); box-shadow: inset 0 0 0 1px var(--ink); } /* pressing its key leaves the grade as it is */
.item .grade.no, .item .grade.restore { margin-left: 16px; }
.item .grade.no { border-color: var(--danger); color: var(--danger); }
kbd { display: inline-block; min-width: 18px; margin-left: 6px; padding: 0 4px; border: 1px solid var(--line); border-radius: 4px; background: var(--paper); color: var(--muted); font: 12px/16px inherit; text-align: center; }
kbd.lead { margin: 0 6px 0 0; }

@media (max-width: 1360px) {
  .item { grid-template-columns: 350px minmax(0, 1fr) 330px; }
  .item .grade { min-width: 96px; }
  /* The question above its answers: beside them no room is left for it. */
  .item .asking .verdict { flex-wrap: wrap; }
  .item .verdict p { flex-basis: 100%; max-width: none; white-space: nowrap; text-overflow: ellipsis; }
  .item .verdict br { display: none; }
}
</style>
