// Preview only: the page around the phone and the three back offices. The dark bar on top is not part of the product.
(function () {
  const W = window.__WORLD__
  const names = { phone: '用户手机', kol: 'KOL 后台', review: '审核后台', admin: '管理后台' }
  window.__STORES__ = Object.fromEntries(Object.entries(W.first).map(([office, person]) => [office, { [`${office}_token`]: W.enter(office, person) }]))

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
  const load = office => window.__DEMO_WRITE__(frames[office], window.__DEMO_OFFICES__[office], () => office === now && frames[office].contentWindow.focus())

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

  const phone = window.__DEMO_PHONE__(frames.phone, document.getElementById('acts'), text => (document.getElementById('came').textContent = text))
  holder.querySelector('.key').onclick = () => phone.history.go(-1)

  // A click on the bar takes the keys away from the back office: give them back.
  addEventListener('keydown', e => {
    if (now === 'phone') return
    const w = frames[now].contentWindow
    w.focus()
    w.document.dispatchEvent(new w.KeyboardEvent('keydown', { code: e.code, key: e.key, bubbles: true, cancelable: true }))
  })
  Object.keys(window.__DEMO_OFFICES__).forEach(load)
  open('phone')
})()
