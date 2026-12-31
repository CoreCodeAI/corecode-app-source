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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it } from 'vitest'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { OnefareHeader } from '../onefare-header'

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.reset()
})

async function renderHeader() {
  const router = createRouter({
    routeTree: createRootRoute({ component: () => <OnefareHeader /> }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await act(async () => {
    render(<RouterProvider router={router} />)
  })
}

function menu() {
  const nav = document.querySelector<HTMLElement>("[data-slot='onefare-nav']")
  return within(nav as HTMLElement)
    .getAllByRole('link')
    .map((link) => [link.textContent, link.getAttribute('href')])
}

it("shows a visitor the site's menu and sign-in, in the same tab", async () => {
  await renderHeader()
  expect(menu()).toEqual([
    ['Models', '/stations'],
    ['Pricing', '/fares'],
    ['Docs', '/docs'],
    ['Help', '/help'],
    ['Sign in', '/sign-in'],
  ])
  expect(document.querySelector('[target]')).toBeNull()
})

it('offers the console instead once signed in', async () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'alice', role: ROLE.USER })
  await renderHeader()
  expect(menu().at(-1)).toEqual(['Console', '/dashboard'])
})

it('opens the phone menu from its button and closes it with Escape', async () => {
  const user = userEvent.setup()
  await renderHeader()
  const button = screen.getByRole('button', { name: 'Menu' })
  const list = document.querySelector(
    `#${button.getAttribute('aria-controls')}`
  )
  expect(list).toHaveAttribute('hidden')
  await user.click(button)
  expect(button).toHaveAttribute('aria-expanded', 'true')
  expect(list).not.toHaveAttribute('hidden')
  await user.keyboard('{Escape}')
  expect(list).toHaveAttribute('hidden')
})
