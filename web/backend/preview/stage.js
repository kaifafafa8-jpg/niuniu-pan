// Preview only: the page around the phone and the three back offices. The dark bar on top is not part of the product.
(function () {
  const W = window.__WORLD__
  const names = { phone: '用户手机', kol: 'KOL 后台', review: '审核后台', admin: '管理后台' }
  window.__STORES__ = Object.fromEntries(Object.entries(W.first).map(([office, person]) => [office, { [`${office}_token`]: W.enter(office, person) }]))

  const [regular, novice] = W.users
  const loginOf = u => ({ recovery_code: u.code, session_token: u.token })
  const phone = (window.__PHONE__ = { history: window.__DEMO_HISTORY__(), store: loginOf(regular) })
  const holder = document.getElementById('phone')

  const bar = document.getElementById('bar'), frames = {}, tabs = {}
  const add = (text, className, act) => {
    const b = Object.assign(document.createElement(act ? 'button' : 'span'), { textContent: text, className })
    if (act) b.onclick = act
    bar.append(b)
    return b
  }
  let now
  function open(office) {
    now = office
    for (const o in frames) {
      ;(o === 'phone' ? holder : frames[o]).hidden = o !== office
      tabs[o].classList.toggle('on', o === office)
      frames[o].contentDocument.dispatchEvent(new Event('visibilitychange')) // as when somebody leaves a page or comes back to it
    }
    acts.forEach(b => (b.hidden = office !== 'review'))
    if (office !== 'phone') out(office)
    frames[office].contentWindow.focus()
  }
  // Written into an empty frame: opened from disk, a page has no address of its own to give to a frame.
  function load(office) {
    const frame = frames[office]
    frame.srcdoc = '<p>'
    frame.addEventListener('load', () => {
      const d = frame.contentDocument
      d.open()
      d.write(office === 'phone' ? window.__DEMO_SHELL_PAGE__ : window.__DEMO_OFFICES__[office])
      d.close()
      if (office === now) frame.contentWindow.focus()
    }, { once: true })
  }

  for (const office in names) {
    tabs[office] = add(names[office], 'tab', () => open(office))
    frames[office] = Object.assign(document.createElement('iframe'), { title: names[office], hidden: office !== 'phone' })
    office === 'phone' ? holder.querySelector('.body').prepend(frames.phone) : document.body.append(frames[office])
  }
  bar.append(document.createElement('i'))

  // The post on the review desk: the production build tells it only to itself, so look into what Vue has drawn.
  function onDesk() {
    const find = v => v && (v.component ? (v.props?.item && 'desk' in v.props ? v.props.item.id : find(v.component.subTree)) : Array.isArray(v.children) ? v.children.reduce((id, c) => id ?? find(c), undefined) : undefined)
    return find(frames.review.contentDocument.getElementById('app')._vnode)
  }
  let timer
  const say = window.__DEMO_SAY__ = text => {
    clearTimeout(timer)
    said.textContent = text
    timer = setTimeout(() => (said.textContent = ''), 12000)
  }
  const acts = [['又来一条新帖', 'more'], ['KOL 取消后改了又提交', 'edit'], ['KOL 取消了送审', 'cancel'], ['同事抢先审了这条', 'other']].map(([text, act]) =>
    add(text, 'act', () => {
      const id = onDesk()
      if (act !== 'more' && !id) return say('先打开【待审核】。')
      say(W.act[act](id))
      frames.review.contentWindow.focus()
    }))
  const said = add('', '')
  said.id = 'said'

  // How to get in again, for whoever has logged out.
  const out = window.__DEMO_OUT__ = office => {
    const { account, temporary, password } = W.first[office]
    if (office === now && !window.__STORES__[office][`${office}_token`])
      say(`演示：账号 ${account}，密码${temporary ? '是管理后台给的临时密码' : password ? '是你刚才设的' : '随便填'}，验证码随便填 6 位。`)
  }

  // After an account was made or reset: try its first login with the password that is on the screen.
  let trial
  window.__DEMO_LOGIN__ = (office, person, made) => {
    trial?.remove()
    trial = add(`用「${person.name}」的临时密码登录看看`, 'act', () => {
      trial.remove()
      delete window.__STORES__[office][`${office}_token`]
      load(office)
      open(office)
      frames[office].addEventListener('load', () => setTimeout(() => {
        const d = frames[office].contentDocument
        for (const [id, text] of [['account', made.account], ['password', made.password]]) {
          const input = d.getElementById(id)
          input.value = text
          input.dispatchEvent(new Event('input'))
        }
        say('演示：验证码随便填 6 位数字都能过，填 000000 可以看到出错的样子。')
      }, 300), { once: true })
    })
    bar.insertBefore(trial, end)
  }
  const end = add('重新开始', 'act end', () => location.reload())

  // What can be made to happen to the user of the phone. restart: the app starts anew, as somebody else or not.
  holder.querySelector('.key').onclick = () => phone.history.go(-1)
  const user = () => W.users.find(u => u.token === phone.store.session_token) ?? regular
  const restart = u => {
    phone.store = loginOf(u)
    load('phone')
  }
  const came = document.getElementById('came')
  const buttons = [
    [() => (user() === regular ? '换成从没买过的新用户' : '换回买过的老用户'), () => (user() === regular ? '【网盘】没有分栏；也不是大会员' : '买过 6 个资源，是大会员'), () => {
      restart(user() === regular ? novice : regular)
      return user() === regular ? '已换成买过的老用户。' : '已换成新用户。'
    }],
    [() => `大会员：${user().until > Date.now() ? '是' : '不是'}，点一下切换`, () => '买过的付费资源，不是大会员也能看', () => {
      user().until = user().until > Date.now() ? 0 : Date.now() + 210 * 864e5
      restart(user())
      return user().until ? '现在是大会员。' : '现在不是大会员：打开【已保存】的视频要开通，【已购买】的直接能看。'
    }],
    [() => '给买过的一个资源加新内容', () => '看 KOL 和文件夹上的红点', () => W.shop.grow(user())],
    [() => '违规下架买过的一个资源', () => '看标题后面的（已下架）和点开后的提示', () => W.shop.down(user())],
    [() => `断网：${W.phone.offline ? '开' : '关'}，点一下切换`, () => '看加载失败和重试', () => ((W.phone.offline = !W.phone.offline), '')],
  ]
  let away = 0
  function drawActs() {
    document.getElementById('acts').replaceChildren(...buttons.map(([title, hint, act]) => {
      const b = document.createElement('button')
      b.append(Object.assign(document.createElement('b'), { textContent: title() }), hint())
      b.onclick = () => {
        came.textContent = act()
        drawActs()
        // As when the user comes back after a long time (web/away.ts): what is on the screen loads anew.
        const { Date, document } = frames.phone.contentWindow, real = Date.now
        const later = (away += 36e5)
        Date.now = () => real() + later
        document.dispatchEvent(new Event('visibilitychange'))
        Date.now = real
      }
      return b
    }))
  }
  drawActs()

  // A click on the bar takes the keys away from the back office: give them back.
  addEventListener('keydown', e => {
    if (now === 'phone') return
    const w = frames[now].contentWindow
    w.focus()
    w.document.dispatchEvent(new w.KeyboardEvent('keydown', { code: e.code, key: e.key, bubbles: true, cancelable: true }))
  })
  Object.keys(names).forEach(load)
  open('phone')
})()
