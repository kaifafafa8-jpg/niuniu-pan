// Preview only: the phone of the user, for both pages that show one (stage.js, alone.js): who is logged in there, and what
// can be made to happen to them.

// Written into an empty frame: opened from disk, a page has no address of its own to give to a frame.
window.__DEMO_WRITE__ = function (frame, html, then) {
  frame.srcdoc = '<p>'
  frame.addEventListener('load', () => {
    const d = frame.contentDocument
    d.open()
    d.write(html)
    d.close()
    then?.()
  }, { once: true })
}

// acts: where the buttons go. say: tells what one of them has done. pushed: see history.js.
window.__DEMO_PHONE__ = function (frame, acts, say, pushed) {
  const W = window.__WORLD__
  const [regular, novice] = W.users
  const loginOf = u => ({ recovery_code: u.code, session_token: u.token })
  // Two colours for what costs money, to choose from: the one of the app and this one.
  let green = false
  function paint() {
    const shell = frame.contentDocument, find = shell.querySelector('.discover iframe')?.contentDocument
    for (const d of [shell, find]) d?.documentElement?.style.setProperty('--pay', green ? '#37815b' : '')
  }
  const phone = (window.__PHONE__ = { history: window.__DEMO_HISTORY__(pushed), store: loginOf(regular), paint })
  const load = () => window.__DEMO_WRITE__(frame, window.__DEMO_SHELL_PAGE__)
  const user = () => W.users.find(u => u.token === phone.store.session_token) ?? regular
  // The app starts anew, as somebody else or not.
  const restart = u => {
    phone.store = loginOf(u)
    load()
  }
  // [title, hint, what it does, whether what is on the screen stays as it is]
  const buttons = [
    [() => `付款按钮：${green ? '绿色' : '蓝色'}，点一下换成${green ? '蓝色' : '绿色'}`, () => '两个颜色选一个，画面停在原处，方便对比', () => {
      green = !green
      paint()
      return `付款按钮现在是${green ? '绿色' : '蓝色'}。`
    }, true],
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
    [() => (W.shop.emptied() ? 'KOL 给它补了内容，审核通过' : 'KOL 删空一个没买过的付费文件夹'), () => (W.shop.emptied() ? '又可以买了' : '看点【购买资源】后的提示'), () => W.shop.empty(user())],
    [() => `断网：${W.phone.offline ? '开' : '关'}，点一下切换`, () => '看加载失败和重试', () => ((W.phone.offline = !W.phone.offline) ? '断网了。' : '网络恢复了。')],
  ]
  let away = 0
  function draw() {
    acts.replaceChildren(...buttons.map(([title, hint, act, stays]) => {
      const b = document.createElement('button')
      b.append(Object.assign(document.createElement('b'), { textContent: title() }), hint())
      b.onclick = () => {
        say(act())
        draw()
        if (stays) return
        // As when the user comes back after a long time (web/away.ts): what is on the screen loads anew.
        const { Date, document } = frame.contentWindow, real = Date.now
        const later = (away += 36e5)
        Date.now = () => real() + later
        document.dispatchEvent(new Event('visibilitychange'))
        Date.now = real
      }
      return b
    }))
  }
  draw()
  load()
  return phone
}
