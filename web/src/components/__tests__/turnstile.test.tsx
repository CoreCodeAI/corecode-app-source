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
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'

import { Turnstile } from '../turnstile'

beforeAll(async () => {
  await i18next.use(initReactI18next).init({ lng: 'en', resources: {} })
})

beforeEach(async () => {
  await i18next.changeLanguage('en')
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  document.querySelector('#cf-turnstile')?.remove()
  delete window.turnstile
})

it('loads the script once and renders when it arrives', () => {
  const { container } = render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  const script = document.querySelector('#cf-turnstile')
  expect(script).toHaveAttribute(
    'src',
    'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
  )

  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  script?.dispatchEvent(new Event('load'))

  expect(renderWidget).toHaveBeenCalledWith(
    container.firstChild?.firstChild,
    expect.objectContaining({ sitekey: 'site' })
  )
})

// The sign-in page swaps forms while the script may still be loading; the
// widget that mounts second still renders once the script arrives.
it('renders a widget that mounts while another widget is loading the script', () => {
  const first = render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  first.unmount()
  const { container } = render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  expect(document.querySelectorAll('#cf-turnstile')).toHaveLength(1)

  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  document.querySelector('#cf-turnstile')?.dispatchEvent(new Event('load'))

  expect(renderWidget).toHaveBeenCalledTimes(1)
  expect(renderWidget).toHaveBeenCalledWith(
    container.firstChild?.firstChild,
    expect.objectContaining({ sitekey: 'site' })
  )
})

// Without a language the widget speaks the browser's: a visitor reading the
// console in Russian with a Chinese browser got a Chinese check.
it.each([
  ['ru', 'ru'],
  ['zhCN', 'zh-cn'],
  ['zhTW', 'zh-tw'],
])('asks for the widget in the console language %s', async (code, asked) => {
  await i18next.changeLanguage(code)
  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }

  render(<Turnstile siteKey='site' onVerify={vi.fn()} />)

  expect(renderWidget).toHaveBeenCalledWith(
    expect.anything(),
    expect.objectContaining({ language: asked })
  )
})

it('replaces the widget when the console language changes', async () => {
  const renderWidget = vi.fn().mockReturnValueOnce('first')
  const removeWidget = vi.fn()
  window.turnstile = { render: renderWidget, remove: removeWidget }
  render(<Turnstile siteKey='site' onVerify={vi.fn()} />)

  await act(() => i18next.changeLanguage('ru'))

  expect(removeWidget).toHaveBeenCalledWith('first')
  expect(renderWidget).toHaveBeenCalledTimes(2)
  expect(renderWidget).toHaveBeenLastCalledWith(
    expect.anything(),
    expect.objectContaining({ language: 'ru' })
  )
})

// Callers pass inline callbacks, so a parent's re-render must not restart a
// check the visitor is in the middle of.
it('keeps the widget across new callbacks and reports to the latest one', () => {
  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  const stale = vi.fn()
  const latest = vi.fn()
  const view = render(<Turnstile siteKey='site' onVerify={stale} />)

  view.rerender(<Turnstile siteKey='site' onVerify={latest} />)
  renderWidget.mock.calls[0]?.[1].callback('token')

  expect(renderWidget).toHaveBeenCalledTimes(1)
  expect(latest).toHaveBeenCalledWith('token')
  expect(stale).not.toHaveBeenCalled()
})

function scriptTag() {
  return document.querySelector('#cf-turnstile')
}

function failScript() {
  act(() => {
    scriptTag()?.dispatchEvent(new Event('error'))
  })
}

function wait(ms: number) {
  act(() => {
    vi.advanceTimersByTime(ms)
  })
}

// A proxy or an ad blocker that stops the script used to leave an empty space
// and a form that said "initializing" until the page was reloaded.
it('loads the script again by itself after a failed load', () => {
  vi.useFakeTimers()
  render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  const first = scriptTag()

  failScript()
  wait(5_000)

  expect(scriptTag()).not.toBeNull()
  expect(scriptTag()).not.toBe(first)
  expect(screen.queryByRole('alert')).toBeNull()

  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  act(() => {
    scriptTag()?.dispatchEvent(new Event('load'))
  })
  expect(renderWidget).toHaveBeenCalledTimes(1)
})

it('explains the failure and loads again on Retry once its own attempts run out', () => {
  vi.useFakeTimers()
  const onFailedChange = vi.fn()
  render(
    <Turnstile
      siteKey='site'
      onVerify={vi.fn()}
      onFailedChange={onFailedChange}
    />
  )
  failScript()
  wait(5_000)
  failScript()
  wait(5_000)
  failScript()

  expect(screen.getByRole('alert')).toBeInTheDocument()
  expect(onFailedChange).toHaveBeenLastCalledWith(true)
  expect(scriptTag()).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(onFailedChange).toHaveBeenLastCalledWith(false)
  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  act(() => {
    scriptTag()?.dispatchEvent(new Event('load'))
  })
  expect(renderWidget).toHaveBeenCalledTimes(1)
})

it('explains a load that hangs, and still renders when the script arrives late', () => {
  vi.useFakeTimers()
  render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  wait(9_000)
  expect(screen.queryByRole('alert')).toBeNull()
  wait(2_000)
  expect(screen.getByRole('alert')).toBeInTheDocument()

  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  act(() => {
    scriptTag()?.dispatchEvent(new Event('load'))
  })
  expect(renderWidget).toHaveBeenCalledTimes(1)
  expect(screen.queryByRole('alert')).toBeNull()
})

it('loads a fresh script when an earlier one failed with no widget mounted', () => {
  const first = render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  const dead = scriptTag()
  first.unmount()
  dead?.dispatchEvent(new Event('error'))

  render(<Turnstile siteKey='site' onVerify={vi.fn()} />)

  expect(scriptTag()).not.toBeNull()
  expect(scriptTag()).not.toBe(dead)
})

it('explains a check that keeps failing until it produces a token', () => {
  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  const onVerify = vi.fn()
  render(<Turnstile siteKey='site' onVerify={onVerify} />)
  const options = renderWidget.mock.calls[0]?.[1]

  // Turnstile retries by itself, so one error is not worth a message.
  act(() => options['error-callback']('300010'))
  expect(screen.queryByRole('alert')).toBeNull()
  act(() => options['error-callback']('300010'))
  expect(screen.getByRole('alert')).toBeInTheDocument()

  act(() => options.callback('token'))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(onVerify).toHaveBeenCalledWith('token')
})

it('points to the sign-in buttons only on a form that has them', () => {
  const renderWidget = vi.fn()
  window.turnstile = { render: renderWidget }
  const view = render(<Turnstile siteKey='site' onVerify={vi.fn()} />)
  act(() => renderWidget.mock.calls[0]?.[1]['unsupported-callback']())
  expect(screen.getByRole('alert')).not.toHaveTextContent(/sign-in button/)

  view.rerender(
    <Turnstile siteKey='site' onVerify={vi.fn()} signInButtonsAbove />
  )
  expect(screen.getByRole('alert')).toHaveTextContent(/sign-in button/)
})
