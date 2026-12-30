// Preview only: runs in the frame of the shell, before the app: the drive API, localStorage, the 发现 page and the payment
// company. What it needs comes from the page around it (world.js, stage.js).
(function () {
  const W = (window.__WORLD__ = parent.__WORLD__)
  parent.__PHONE__.history.join(window)
  const store = parent.__PHONE__.store
  // The list that a phone has from the server: here for the mailbox in it.
  store.domains = `${btoa(JSON.stringify({ v: 1, drive: location.origin, backups: [], mail: 'qiuzhu@youxiang.example' }))}.`
  Object.defineProperty(window, 'localStorage', { value: { getItem: k => store[k] ?? null, setItem: (k, v) => void (store[k] = String(v)), removeItem: k => void delete store[k] } })
  Object.defineProperty(document, 'hidden', { get: () => parent.document.hidden || frameElement.closest('[hidden]') !== null })
  Object.defineProperty(document, 'visibilityState', { get: () => (document.hidden ? 'hidden' : 'visible') })

  // An iPhone has no MediaSource, and the player would ask a server for the playlist (build.mjs, plainFilms).
  window.MediaSource ??= class {}

  // The page has no domain: its origin is the word "null", which the app must be able to take for an address.
  const RealURL = URL
  window.URL = class extends RealURL {
    constructor(url, base) { super(url === 'null' ? 'https://drive.demo' : url, base) }
  }
  const realFetch = window.fetch.bind(window)
  window.fetch = async (input, init = {}) => {
    const url = String(input), at = url.indexOf('/api/v1/')
    if (at < 0 || /^(blob|data):/.test(url)) return realFetch(input, init)
    if (W.phone.offline) throw new TypeError('Failed to fetch')
    const { status, body } = await W.answer('drive', init.method ?? 'GET', url.slice(at + 7), init.body ? JSON.parse(init.body) : {}, (init.headers?.Authorization ?? '').slice(7))
    return new Response(status === 204 ? null : body, { status, headers: { 'Content-Type': 'application/json' } })
  }

  // The 发现 page is on another domain in production. Here it is written into the iframe that asks for it, and what the two
  // say to each other arrives with the origins it will have there.
  const src = Object.getOwnPropertyDescriptor(HTMLIFrameElement.prototype, 'src')
  Object.defineProperty(HTMLIFrameElement.prototype, 'src', {
    ...src, set(url) {
      if (url !== 'https://discover.demo') return src.set.call(this, url)
      this.srcdoc = '<p>'
      this.addEventListener('load', () => {
        const d = this.contentDocument
        d.open()
        this.contentWindow.__DEMO_SHELL__ = ['https://drive.demo']
        d.write(parent.__DEMO_FIND__)
        d.close()
        parent.__PHONE__.paint()
      }, { once: true })
    },
  })
  const realPost = window.postMessage.bind(window)
  window.postMessage = (m, target) => target !== 'https://drive.demo' ? realPost(m, target)
    : dispatchEvent(new MessageEvent('message', { data: m, origin: 'https://discover.demo', source: document.querySelector('.discover iframe').contentWindow }))

  // Stands for WeChat, Alipay and the payment company, and covers the app as they would. Coming back is a visibilitychange,
  // as on a phone; or a restart, when the phone has stopped the app.
  window.__DEMO_PAY__ = id => {
    const order = W.orders.find(o => o.id === id), { p } = order
    const over = document.createElement('div')
    over.id = 'demo-pay'
    const back = () => (over.remove(), document.dispatchEvent(new Event('visibilitychange')))
    const paid = (sec, then) => () => {
      order.arrives = Date.now() + sec * 1000
      then?.()
      back()
    }
    const ways = [
      ['付款成功', '回来后自动变成“支付成功”', paid(0)],
      ['付款成功，但 10 秒后才到账', `先等着，到账自动变成“支付成功”。${p ? '点【重新支付】用的还是同一笔订单，不会付两次' : ''}`, paid(10)],
      ['没付款，直接回来', '点【刷新支付结果】会说还没收到；点【重新支付】再来', back],
      ...(p ? [
        ['付款时 KOL 把帖子隐藏了', '照样交付', paid(0, () => W.hide(p))],
        ['付款时帖子被违规下架了', '不交付，提示找管理员退款', paid(0, () => W.takeDown(p))],
        ['付款时 KOL 把价格改成 ¥999', '还是按下单时的价格收', paid(0, () => (p.price = 999))],
      ] : []),
      ['到账金额和订单不符', p ? '不交付，让用户找管理员' : '不开通，让用户找管理员', () => ((order.mismatch = true), back())],
    ]
    over.innerHTML = '<p class="title"></p><p>第三方支付还没接入。选一种情况，看回到 App 之后会怎样：</p>'
    over.firstChild.textContent = `演示：这里会跳到${order.method === 'alipay' ? '支付宝' : '微信'}付 ¥${order.price}`
    for (const [title, hint, go] of ways) {
      const b = document.createElement('button'), t = document.createElement('b')
      t.textContent = title
      b.append(t, hint)
      b.onclick = go
      over.append(b)
    }
    document.body.append(over)
  }
  document.head.append(Object.assign(document.createElement('style'), { textContent: `
#demo-pay { position: fixed; inset: 0; z-index: 200; overflow-y: auto; margin: 0 auto; max-width: 480px; padding: 32px 20px 24px; border: 2px dashed #c6613f; background: #fff8f3; font: 13px/1.6 -apple-system, 'PingFang SC', system-ui, sans-serif; color: #73726c; }
#demo-pay .title { color: #c6613f; font-size: 17px; font-weight: 600; }
#demo-pay button { display: block; width: 100%; margin-top: 10px; padding: 10px 14px; border: 1px solid #e5e2d9; border-radius: 8px; background: #fff; color: inherit; font: inherit; text-align: left; white-space: normal; cursor: pointer; }
#demo-pay button b { display: block; color: #1f1e1d; font-size: 15px; }` }))
})()
