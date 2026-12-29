// The end-to-end tests of web/shell and web/discover leave the app for a while. page.clock.install() comes first, before
// the page is opened. This folder has no packages of its own, so here is what it needs of Playwright's Page.
type Page = {
  frames(): { evaluate(run: (state: string) => void, state: string): Promise<void> }[]
  clock: { fastForward(ms: number): Promise<void> }
}

const show = (page: Page, state: 'visible' | 'hidden') => Promise.all(page.frames().map(f => f.evaluate(state => {
  Object.defineProperty(document, 'visibilityState', { value: state, configurable: true })
  Object.defineProperty(document, 'hidden', { value: state === 'hidden', configurable: true })
  document.dispatchEvent(new Event('visibilitychange'))
}, state)))

// The user is in another app. Timers go on meanwhile, as they do on Android.
export async function away(page: Page, minutes: number) {
  await show(page, 'hidden')
  await page.clock.fastForward(minutes * 60_000 - 20_000)
  await page.clock.fastForward(20_000)
  await show(page, 'visible')
}

// The phone stopped the page before it heard that it is left, and it hears of it at the return.
export async function frozen(page: Page, minutes: number) {
  await page.clock.fastForward(minutes * 60_000)
  await show(page, 'hidden')
  await show(page, 'visible')
}

// The user looks at the page all the time.
export async function stay(page: Page, minutes: number) {
  for (let i = 0; i < minutes; i += 10) await page.clock.fastForward(10 * 60_000)
}
