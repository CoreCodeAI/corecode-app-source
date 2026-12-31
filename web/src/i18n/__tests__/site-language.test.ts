/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { afterEach, describe, expect, test, vi } from 'vitest'

import {
  shownLanguageCookie,
  siteChoiceCookie,
  siteLanguage,
} from '../site-language'

describe('siteLanguage', () => {
  test('reads the language last shown on the site', () => {
    expect(siteLanguage('iskra_lang=ru', 'iskra_lang')).toBe('ru')
    expect(siteLanguage('a=1; iskra_lang=zh; b=2', 'iskra_lang')).toBe('zhCN')
    expect(siteLanguage('iskra_lang=zh-TW', 'iskra_lang')).toBe('zhTW')
  })

  test('prefers the page last shown over an older explicit pick', () => {
    expect(siteLanguage('NEXT_LOCALE=zh; iskra_lang=ru', 'iskra_lang')).toBe(
      'ru'
    )
  })

  test('falls back to the explicit pick, then to nothing', () => {
    expect(siteLanguage('NEXT_LOCALE=en', 'iskra_lang')).toBe('en')
    expect(siteLanguage('iskra_lang=de; NEXT_LOCALE=zh', 'iskra_lang')).toBe(
      'zhCN'
    )
    expect(siteLanguage('iskra_lang=toString', 'iskra_lang')).toBeUndefined()
    expect(siteLanguage('', 'iskra_lang')).toBeUndefined()
    expect(siteLanguage('xiskra_lang=en', 'iskra_lang')).toBeUndefined()
  })
})

describe('language cookies', () => {
  test('round-trips every interface language through the shown cookie', () => {
    for (const code of ['ru', 'en', 'zhCN', 'zhTW', 'fr', 'ja', 'ko', 'vi']) {
      const cookie = shownLanguageCookie('iskra_lang', code) ?? ''
      expect(cookie).not.toBe('')
      expect(siteLanguage(cookie.split(';')[0], 'iskra_lang')).toBe(code)
    }
    expect(shownLanguageCookie('iskra_lang', 'zhCN')).toMatch(
      /^iskra_lang=zh; path=\//
    )
    expect(shownLanguageCookie('iskra_lang', 'de')).toBeUndefined()
  })

  test('writes the explicit pick only for a language the site has pages in', () => {
    expect(siteChoiceCookie('ru')).toMatch(/^NEXT_LOCALE=ru; path=\//)
    expect(siteChoiceCookie('zhCN')).toMatch(/^NEXT_LOCALE=zh;/)
    expect(siteChoiceCookie('ja')).toBeUndefined()
  })
})

// test-setup.ts already initialized the shared instance in English; give
// config.ts a fresh one so its detector runs as it does in the browser.
async function startConsole() {
  vi.resetModules()
  vi.doMock('i18next', async () => {
    const actual = await vi.importActual<typeof import('i18next')>('i18next')
    return { default: actual.default.createInstance() }
  })
  const { default: i18n, i18nReady } = await import('../config')
  await i18nReady
  vi.doUnmock('i18next')
  return i18n
}

function browserLanguages(languages: string[]) {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)
  vi.spyOn(navigator, 'language', 'get').mockReturnValue(languages[0])
}

function iskraAttributes() {
  const root = document.documentElement
  root.setAttribute('data-site-default-language', 'ru')
  root.setAttribute('data-site-language-cookie', 'iskra_lang')
}

function onefareAttributes() {
  const root = document.documentElement
  root.setAttribute('data-site-theme', 'onefare')
  root.setAttribute('data-site-default-language', 'en')
  root.setAttribute('data-site-language-cookie', 'onefare_lang')
}

describe('console start-up language', () => {
  afterEach(() => {
    localStorage.removeItem('i18nextLng')
    for (const name of [
      'iskra_lang',
      'onefare_lang',
      'NEXT_LOCALE',
      'i18next',
    ]) {
      document.cookie = `${name}=; path=/; max-age=0`
    }
    const root = document.documentElement
    root.removeAttribute('data-site-theme')
    root.removeAttribute('data-site-default-language')
    root.removeAttribute('data-site-language-cookie')
    vi.restoreAllMocks()
  })

  test('CoreCode: ignores the site cookie and follows the browser', async () => {
    browserLanguages(['ja-JP'])
    document.cookie = 'iskra_lang=ru; path=/'
    const i18n = await startConsole()
    expect(i18n.language).toBe('ja')
  })

  test('Iskra: follows the Russian home page over a Chinese pick cached earlier', async () => {
    iskraAttributes()
    localStorage.setItem('i18nextLng', 'zhCN')
    document.cookie = 'iskra_lang=ru; path=/'
    const i18n = await startConsole()
    expect(i18n.language).toBe('ru')
  })

  test('Iskra: is Russian when nothing names a language it serves', async () => {
    iskraAttributes()
    browserLanguages(['de-DE'])
    const i18n = await startConsole()
    expect(i18n.language).toBe('ru')
  })

  // Its pages are in English only, so a Chinese browser that comes from one of
  // them must not land in a Chinese console.
  test('Onefare: is English in a Chinese browser, even after an earlier Chinese visit', async () => {
    onefareAttributes()
    browserLanguages(['zh-CN'])
    localStorage.setItem('i18nextLng', 'zhCN')
    document.cookie = 'i18next=zhCN; path=/'
    const i18n = await startConsole()
    expect(i18n.language).toBe('en')
  })

  test('Onefare: keeps a language picked in the console', async () => {
    onefareAttributes()
    const first = await startConsole()
    await first.changeLanguage('ja')
    const next = await startConsole()
    expect(next.language).toBe('ja')
  })
})
