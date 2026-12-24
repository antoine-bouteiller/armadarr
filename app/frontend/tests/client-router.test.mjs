import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'

import { chromium } from 'playwright'
import { createServer } from 'vite'

let base = ''
let server = undefined
const label = 'Search movies, series and people'
const movies = Array.from({ length: 37 }, (_unused, index) => ({ kind: 1, name: `Movie ${index + 1}`, tmdbId: index + 1 }))
const person = { kind: 3, name: 'Ana Ruiz', tmdbId: 7 }
let browser = undefined

before(async () => {
  server = await createServer({
    logLevel: 'error',
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { host: '127.0.0.1', port: 0 },
  })
  await server.listen()
  base = server.resolvedUrls.local[0].replace(/\/$/, '')
  browser = await chromium.launch({ channel: 'chromium' })
  // Vite compiles on first request, which would otherwise eat into the first test's timeouts.
  const warm = await browser.newPage()
  await warm.goto(`${base}/requests`, { timeout: 60_000, waitUntil: 'networkidle' })
  await warm.close()
})
after(async () => {
  await browser?.close()
  await server?.close()
})

const setup = async (context, width, { locale = 'en-US', surface = 1, overrides = {} } = {}) => {
  const page = await browser.newPage({ locale, reducedMotion: 'reduce', viewport: { height: 640, width } })
  context.after(() => page.close())
  page.setDefaultTimeout(10_000)
  const calls = []
  const responses = {
    GetIndexerStats: {},
    GetLibraryOverview: {},
    GetPlacement: { defaults: { qualityProfileId: 1, rootFolderId: 1 } },
    GetSession: { surface },
    GetSubtitleProviderStats: {},
    GetTitle: { title: { kind: 1, name: 'Movie 37', tmdbId: 37 } },
    GetTranslationProviderStats: {},
    ListDiscover: {},
    ListIndexers: { indexers: [{ id: 2, name: 'Knaben' }] },
    ListIssues: {},
    ListMyRequests: {},
    ListPersonTitles: { name: person.name, titles: movies },
    ListRequests: {},
    ListSubtitleProviders: {
      providers: [
        { id: 1, kind: 1, name: 'OpenSubtitles.com' },
        { id: 2, kind: 2, name: 'Subvault' },
      ],
    },
    ListTranslationProviders: {},
    SearchGlobal: { rows: [...movies, person] },
  }
  await page.route('**/api/**', async (route) => {
    const method = new URL(route.request().url()).pathname.split('/').pop()
    calls.push(method)
    const status = method in responses ? 200 : 501
    const json = method in overrides ? await overrides[method]() : (responses[method] ?? { code: 'unimplemented', message: method })
    await route.fulfill({ json, status })
  })
  return { calls, page }
}

const url = (page, path) => page.waitForURL(`${base}${path}`, { timeout: 10_000 })
const focus = (locator) => locator.and(locator.page().locator(':focus')).waitFor()
const panel = (page) => page.getByRole('region', { name: 'Search results' })
const scroll = (page) => panel(page).evaluate((el) => el.scrollTop)
const opener = (page) => page.getByRole('link', { exact: true, name: label })
const start = async (page) => {
  await page.goto(`${base}/requests`)
  await page.getByRole('heading', { name: 'No requests' }).waitFor()
}

for (const [surface, name, expected] of [
  [1, 'public', 0],
  [2, 'private', 1],
]) {
  void test(`the real ${name} root layout makes ${expected} ListRequests calls`, async (context) => {
    const { calls, page } = await setup(context, 861, { surface })
    await page.goto(`${base}/discover`)
    await page.getByRole('heading', { exact: true, name: 'Discover' }).waitFor()
    await page.waitForLoadState('networkidle')
    assert.equal(calls.filter((call) => call === 'ListRequests').length, expected)
    assert.equal(calls.filter((call) => call === 'GetSession').length, 1)
    assert.equal(calls.filter((call) => call === 'ListDiscover').length, 1)
    assert.equal(await page.getByRole('group', { name: 'Language' }).count(), 0)
    if (surface === 1) {
      await page.goto(`${base}/settings/users`)
      await page.getByText(/\/settings\/users/).waitFor()
      await page.waitForLoadState('networkidle')
      assert.equal(calls.includes('ListUsers'), false)
      assert.equal(calls.includes('ListRequests'), false)
    }
  })
}

void test('the old Indexers page preserves the query and opens the Indexers settings area', async (context) => {
  const { page } = await setup(context, 1280, { surface: 2 })
  await page.goto(`${base}/indexers?focus=2&keep=a%20b`)
  await url(page, '/settings/indexers?focus=2&keep=a%20b')
  const settings = page.getByRole('navigation', { exact: true, name: 'Settings' })
  const area = settings.getByRole('link', { name: 'Indexers' })
  await area.and(settings.locator('[aria-current="page"]')).waitFor()
  await focus(page.getByRole('listitem', { name: 'Knaben' }))
})

void test('subtitle settings focus the linked provider above the translation section', async (context) => {
  const { page } = await setup(context, 1280, { surface: 2 })
  await page.goto(`${base}/settings/subtitles?focus=2`)
  await focus(page.getByRole('listitem', { name: 'Subvault' }))
  const headings = page.getByRole('heading', { name: /^(?:Subtitle providers|Translation)$/ })
  assert.deepEqual(await headings.allTextContents(), ['Subtitle providers', 'Translation'])
})

void test('the public root redirects before any private Home data is read', async (context) => {
  const { calls, page } = await setup(context, 390)
  await page.goto(`${base}/`)
  await url(page, '/requests')
  await page.getByRole('heading', { name: 'No requests' }).waitFor()
  assert.deepEqual(
    calls.filter((method) => ['ListIssues', 'ListRequests', 'GetLibraryOverview', 'WatchQueue', 'WatchSystemStatus'].includes(method)),
    []
  )
})

void test('the private root opens both Home streams and shares its requests listing with the navigation', async (context) => {
  const { calls, page } = await setup(context, 1440, {
    overrides: {
      ListRequests: () => ({ requests: [1, 2, 1].map((status, index) => ({ request: { id: index + 1, name: `Requested ${index}`, status } })) }),
    },
    surface: 2,
  })
  const streams = Promise.all(['WatchQueue', 'WatchSystemStatus'].map((method) => page.waitForRequest(`**/${method}`)))
  await page.goto(`${base}/`)
  await page.getByRole('heading', { exact: true, name: 'Home' }).waitFor()
  await page.getByText('No titles added yet.').waitFor()
  await page.getByRole('region', { name: 'Needs you' }).getByText('2 requests to approve').waitFor()
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { exact: true, name: 'Requests 2' }).waitFor()
  await streams
  assert.equal(await page.title(), 'Home · Armadarr')
  for (const method of ['ListIssues', 'ListRequests', 'GetLibraryOverview']) {
    assert.equal(calls.filter((call) => call === method).length, 1, method)
  }
})

void test('the locale picker saves changes without a document reload from the sidebar or More', async (context) => {
  let stored = ''
  const { page } = await setup(context, 861, {
    locale: 'fr-CA',
    overrides: { GetSession: () => ({ locale: stored, localeEditable: true, surface: 1 }) },
  })
  const updates = []
  await page.route('**/armadarr.v1.SessionService/UpdateLocale', async (route) => {
    const { locale = '' } = route.request().postDataJSON()
    updates.push(locale)
    if (locale === 'fr') {
      await route.fulfill({ json: { code: 'unavailable', message: 'Update refused' }, status: 503 })
    } else {
      stored = locale
      await route.fulfill({ json: {} })
    }
  })
  await page.goto(`${base}/discover`)
  await page.getByRole('heading', { exact: true, name: 'Découvrir' }).waitFor()
  assert.equal(await page.locator('html').getAttribute('lang'), 'fr')
  const loadedAt = await page.evaluate(() => performance.timeOrigin)

  await page.getByRole('group', { name: 'Langue' }).getByRole('button', { name: 'English' }).click()
  await page.getByRole('heading', { exact: true, name: 'Discover' }).waitFor()
  assert.equal(await page.locator('html').getAttribute('lang'), 'en')
  assert.equal(await page.evaluate(() => performance.timeOrigin), loadedAt)

  await page.setViewportSize({ height: 640, width: 860 })
  await page.getByRole('button', { name: 'More' }).click()
  const picker = page.getByRole('dialog').getByRole('group', { name: 'Language' })
  await picker.getByRole('button', { name: 'Français' }).click()
  await page.getByText('Update refused', { exact: false }).waitFor()
  assert.equal(await page.locator('html').getAttribute('lang'), 'en')
  assert.equal(await picker.getByRole('button', { name: 'English' }).getAttribute('aria-pressed'), 'true')

  await picker.getByRole('button', { name: 'Automatic' }).click()
  await page.getByRole('heading', { exact: true, name: 'Découvrir' }).waitFor()
  assert.equal(await page.locator('html').getAttribute('lang'), 'fr')
  assert.equal(await page.evaluate(() => performance.timeOrigin), loadedAt)
  assert.deepEqual(updates, ['en', 'fr', ''])
})

void test('the title header prefers the server overview and falls back to the localized catalog overview', async (context) => {
  let locale = 'fr'
  let overview = 'Résumé en direct'
  const overviews = { en: 'English summary', fr: 'Résumé du catalogue' }
  const { page } = await setup(context, 861, {
    overrides: {
      GetPlacement: () => ({ libraryId: 1 }),
      GetSession: () => ({ locale, surface: 2 }),
      GetTitle: () => ({ title: { kind: 1, name: 'Dune', overview, tmdbId: 37 } }),
    },
    surface: 2,
  })
  await page.route('**/armadarr.v1.LibraryService/GetMovie', (route) =>
    route.fulfill({ json: { movie: { overview: 'Catalog summary', overviews, summary: { id: 1, title: 'Dune' } } } })
  )
  await page.goto(`${base}/movie/37`)
  await page.getByRole('heading', { exact: true, name: 'Dune' }).waitFor()
  await page.getByText(overview, { exact: true }).waitFor()
  assert.equal(await page.getByText(overviews.fr, { exact: true }).count(), 0)

  overview = ''

  locale = 'en'
  await page.reload()
  await page.getByRole('heading', { exact: true, name: 'Dune' }).waitFor()
  await page.getByText(overviews.en, { exact: true }).waitFor()

  locale = 'fr'
  delete overviews.fr
  await page.reload()
  await page.getByText('Catalog summary', { exact: true }).waitFor()
})

void test('at 860px Back restores scroll and focus while the credits read is held', async (context) => {
  const read = Promise.withResolvers()
  const enteredCredits = Promise.withResolvers()
  const { page } = await setup(context, 860, {
    overrides: {
      ListPersonTitles: () => {
        enteredCredits.resolve()
        return read.promise
      },
    },
  })
  context.after(() => read.resolve({ name: 'Ana Ruiz', titles: movies }))
  await start(page)
  await opener(page).click()
  await page.getByRole('textbox', { name: 'Search' }).fill('dune')
  await url(page, '/discover/search?q=dune')
  const row = panel(page).getByRole('button', { name: /Ana Ruiz/ })
  await row.scrollIntoViewIfNeeded()
  const previous = await scroll(page)
  assert.ok(previous > 500)
  await row.click()
  await url(page, '/discover/search?q=dune&person=7')
  await enteredCredits.promise
  await page.goBack()
  await url(page, '/discover/search?q=dune')
  await row.waitFor()
  await focus(row)
  assert.equal(await scroll(page), previous)
})

void test('at 860px reload and title Back preserve the search entry, and Cancel focuses its opener', async (context) => {
  const { calls, page } = await setup(context, 860, { surface: 2 })
  await start(page)
  await opener(page).click()
  const field = page.getByRole('textbox', { name: 'Search' })
  await field.fill('dun')
  await url(page, '/discover/search?q=dun')
  await field.fill('dune')
  await url(page, '/discover/search?q=dune')
  await panel(page)
    .getByRole('button', { name: /Ana Ruiz/ })
    .click()
  await url(page, '/discover/search?q=dune&person=7')
  await page.reload()
  await panel(page).getByText('Ana Ruiz · 37 titles').waitFor()
  const row = panel(page).getByRole('link', { name: /Movie 37/ })
  await row.scrollIntoViewIfNeeded()
  const previous = await scroll(page)
  assert.ok(previous > 500)
  await row.click()
  await url(page, '/movie/37')
  await page.getByRole('button', { name: 'Back to credits' }).click()
  await url(page, '/discover/search?q=dune&person=7')
  await focus(row)
  assert.equal(await scroll(page), previous)
  await page.getByRole('button', { name: 'Cancel' }).click()
  await url(page, '/requests')
  await focus(opener(page))
  assert.equal(
    calls.some((call) => /^Create.*Request$/.test(call)),
    false
  )
})

for (const width of [860, 861]) {
  void test(`at ${width}px Cancel from a directly loaded search leaves no search results behind`, async (context) => {
    const { page } = await setup(context, width)
    await start(page)
    await page.goto(`${base}/discover/search?q=dune`)
    await panel(page)
      .getByRole('button', { name: /Ana Ruiz/ })
      .click()
    await url(page, '/discover/search?q=dune&person=7')
    await page.reload()
    await panel(page).getByText('Ana Ruiz · 37 titles').waitFor()
    await page.getByRole('button', { name: 'Cancel' }).click()
    await url(page, '/discover')
    await page.goBack()
    await url(page, '/requests')
  })
}

void test('at 861px Escape closes the dropdown and typing reopens it', async (context) => {
  const { page } = await setup(context, 861)
  await start(page)
  const field = page.getByPlaceholder(label)
  await field.fill('dun')
  await panel(page).getByText('38 results').waitFor()
  await field.press('Escape')
  await panel(page).waitFor({ state: 'hidden' })
  await field.press('e')
  await panel(page).getByText('38 results').waitFor()
  assert.equal(new URL(page.url()).pathname, '/requests')
})

void test('at 861px the combobox announces the active option and Enter opens its title', async (context) => {
  const { calls, page } = await setup(context, 861)
  await start(page)
  const field = page.getByRole('combobox', { name: 'Search' })
  await page.keyboard.press('Control+k')
  await focus(field)
  await field.fill('dune')
  const list = panel(page).getByRole('listbox')
  const first = list.getByRole('option', { name: /^Movie 1 Movie$/ })
  await first.waitFor()
  assert.equal(await field.getAttribute('aria-expanded'), 'true')
  assert.equal(await field.getAttribute('aria-controls'), await list.getAttribute('id'))
  await field.press('ArrowDown')
  assert.equal(await field.getAttribute('aria-activedescendant'), await first.getAttribute('id'))
  assert.equal(await first.getAttribute('aria-selected'), 'true')
  await focus(field)
  await field.press('Enter')
  await url(page, '/movie/1')
  await page.goBack()
  await url(page, '/requests')
  await page.reload()
  await page.getByRole('heading', { name: 'No requests' }).waitFor()
  assert.equal(await field.getAttribute('aria-expanded'), 'false')
  assert.equal(calls.includes('ListRequests'), false)
  assert.equal(
    calls.some((call) => /^Create.*Request$/.test(call)),
    false
  )
})

void test('crossing to 860px cancels the discarded dropdown debounce', async (context) => {
  const { calls, page } = await setup(context, 861)
  await start(page)
  const time = new Date('2026-12-11T12:00:00Z')
  await page.clock.install({ time })
  await page.clock.pauseAt(new Date(time.getTime() + 1000))
  await page.getByPlaceholder(label).evaluate((input) => {
    input.value = 'dun'
    input.dispatchEvent(new InputEvent('input', { bubbles: true }))
  })
  await page.setViewportSize({ height: 640, width: 860 })
  await page.clock.runFor(32)
  await opener(page).waitFor()
  const fired = page.waitForRequest(/SearchGlobal/, { timeout: 1000 }).then(
    () => true,
    () => false
  )
  await page.clock.runFor(250)
  assert.equal(await fired, false)
  assert.equal(calls.includes('SearchGlobal'), false)
})

void test('at 860px going Forward from search to a title leaves focus off the search link', async (context) => {
  const { page } = await setup(context, 860)
  await start(page)
  await opener(page).click()
  await page.getByRole('textbox', { name: 'Search' }).fill('dune')
  await url(page, '/discover/search?q=dune')
  await panel(page)
    .getByRole('link', { name: /Movie 37/ })
    .click()
  await url(page, '/movie/37')
  await page.goBack()
  await url(page, '/discover/search?q=dune')
  await page.goForward()
  await url(page, '/movie/37')
  await page.getByRole('heading', { name: 'Movie 37' }).waitFor()
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  assert.equal(await opener(page).evaluate((link) => link === document.activeElement), false)
})

void test('at 861px Back to results restores dropdown scroll without changing the address', async (context) => {
  const { page } = await setup(context, 861)
  await start(page)
  const field = page.getByRole('combobox', { name: 'Search' })
  await field.fill('dune')
  const personOption = panel(page).getByRole('option', { name: /Ana Ruiz/ })
  await personOption.scrollIntoViewIfNeeded()
  const previous = await scroll(page)
  assert.ok(previous > 500)
  await personOption.click()
  await panel(page).getByText('Ana Ruiz · 37 titles').waitFor()
  await panel(page).getByRole('button', { name: 'Back to results' }).click()
  await personOption.waitFor()
  await focus(field)
  assert.equal(await field.getAttribute('aria-activedescendant'), await personOption.getAttribute('id'))
  assert.equal(await scroll(page), previous)
  await url(page, '/requests')
})
