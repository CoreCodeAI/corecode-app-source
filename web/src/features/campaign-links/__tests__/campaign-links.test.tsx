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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { CampaignLinks } from '..'
import type { CampaignLinkStats, CampaignLinksPage } from '../types'

const page: CampaignLinksPage = {
  links: [
    {
      id: 3,
      slug: 'linuxdo-launch',
      source: 'linuxdo',
      medium: 'forum',
      campaign: 'launch',
      content: '',
      term: '',
      target_path: '/',
      aff_code: '',
      note: 'pinned post',
      created_by: 1,
      created_at: 1764633600,
      archived_at: 0,
    },
  ],
  sources: [
    { value: 'linuxdo', label: 'Linux.do', default_medium: 'forum' },
    { value: 'x', label: 'X', default_medium: 'social' },
  ],
  media: [
    { value: 'forum', label: 'forum' },
    { value: 'social', label: 'social' },
  ],
  target_paths: ['/', '/en/'],
  campaigns: ['launch'],
  aff_codes: ['magpie'],
}

const stats: CampaignLinkStats = {
  since: 0,
  registered: 4,
  by_link: [
    {
      key: '3',
      first: { registered: 2, paid: 1, paid_amount: 15 },
      last: { registered: 1, paid: 0, paid_amount: 0 },
    },
  ],
  by_campaign: [],
  by_source: [],
}

function renderPage(
  role: number,
  data: CampaignLinksPage = page,
  figures: CampaignLinkStats = stats
) {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role })
  const get = vi.spyOn(api, 'get').mockImplementation(async (url: string) => ({
    data: {
      success: true,
      data: url === '/api/campaign-links/stats' ? figures : data,
    },
  }))
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { ...page.links[0], id: 4, slug: 'x-spring' },
    },
  })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const route = createRoute({
    getParentRoute: () => auth,
    path: '/campaign-links/',
    component: CampaignLinks,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([route])]),
    history: createMemoryHistory({ initialEntries: ['/campaign-links/'] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { get, post }
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

async function openDialog(user: ReturnType<typeof userEvent.setup>) {
  const open = await screen.findByRole('button', {
    name: 'Create promotion link',
  })
  await waitFor(() => expect(open).toBeEnabled())
  await user.click(open)
  return within(await screen.findByRole('dialog'))
}

it('previews the links while the form is filled in, then creates the link', async () => {
  const user = userEvent.setup()
  const { post } = renderPage(ROLE.ADMIN)
  const dialog = await openDialog(user)
  const create = dialog.getByRole('button', { name: 'Create' })
  expect(create).toBeDisabled()

  await user.selectOptions(dialog.getByLabelText('Channel'), 'x')
  expect(dialog.getByLabelText('Channel type')).toHaveValue('social')
  await user.type(dialog.getByLabelText('Campaign'), 'Spring Sale')
  await user.type(dialog.getByLabelText('Creative / KOL (optional)'), 'ep3')
  await user.type(dialog.getByLabelText('Invite code (optional)'), 'magpie')

  const origin = window.location.origin
  expect(dialog.getByLabelText('Short name')).toHaveValue('x-spring-sale-ep3')
  expect(dialog.getByText(`${origin}/c/x-spring-sale-ep3`)).toBeVisible()
  expect(
    dialog.getByText(
      `${origin}/?aff=magpie&utm_source=x&utm_medium=social&utm_campaign=spring_sale&utm_content=ep3`
    )
  ).toBeVisible()

  await user.click(create)
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/campaign-links',
      {
        slug: 'x-spring-sale-ep3',
        source: 'x',
        medium: 'social',
        campaign: 'spring_sale',
        content: 'ep3',
        term: '',
        target_path: '/',
        aff_code: 'magpie',
        note: '',
      },
      { skipErrorHandler: true }
    )
  )
  expect(
    await screen.findByRole('button', { name: 'Download QR code' })
  ).toBeVisible()
})

it('refuses tags another link already carries before asking the server', async () => {
  const user = userEvent.setup()
  const { post } = renderPage(ROLE.ADMIN)
  const dialog = await openDialog(user)

  await user.selectOptions(dialog.getByLabelText('Channel'), 'linuxdo')
  await user.type(dialog.getByLabelText('Campaign'), 'launch')
  await user.clear(dialog.getByLabelText('Short name'))
  await user.type(dialog.getByLabelText('Short name'), 'ld-again')

  expect(dialog.getByRole('alert')).toHaveTextContent(
    'Another link already carries these tags'
  )
  expect(dialog.getByRole('button', { name: 'Create' })).toBeDisabled()
  expect(post).not.toHaveBeenCalled()
})

it('offers no invite code on a server that cannot store one', async () => {
  const user = userEvent.setup()
  renderPage(ROLE.ADMIN, { ...page, aff_codes: undefined })
  const dialog = await openDialog(user)

  expect(dialog.getByLabelText('Campaign')).toBeVisible()
  expect(dialog.queryByLabelText('Invite code (optional)')).toBeNull()
})

it('shows the figures only to root', async () => {
  const admin = renderPage(ROLE.ADMIN)
  expect(await screen.findByText('/c/linuxdo-launch')).toBeVisible()
  expect(screen.queryByText('Sign-ups by promotion link')).toBeNull()
  expect(admin.get).not.toHaveBeenCalledWith(
    '/api/campaign-links/stats',
    expect.anything()
  )
  cleanup()
  vi.restoreAllMocks()

  const root = renderPage(ROLE.SUPER_ADMIN)
  expect(await screen.findByText('Sign-ups by promotion link')).toBeVisible()
  await waitFor(() =>
    expect(root.get).toHaveBeenCalledWith('/api/campaign-links/stats', {
      params: { days: 30 },
    })
  )
  expect(await screen.findByText('¥15')).toBeVisible()
})

it('shows each link its clicks and, on request, their days', async () => {
  const user = userEvent.setup()
  renderPage(
    ROLE.SUPER_ADMIN,
    {
      ...page,
      links: [...page.links, { ...page.links[0], id: 4, slug: 'yt' }],
    },
    {
      ...stats,
      by_link: [...stats.by_link, { ...stats.by_link[0], key: '4' }],
      clicks: {
        counted_since: '2026-12-28',
        by_link: [
          {
            key: '3',
            clicks: 1234,
            days: [
              { day: '2026-12-30', clicks: 1200 },
              { day: '2026-12-28', clicks: 34 },
            ],
          },
        ],
      },
    }
  )

  expect(
    await screen.findByRole('columnheader', { name: 'Clicks' })
  ).toBeVisible()
  expect(screen.getByText(/not how many people opened it/)).toHaveTextContent(
    'Clicks have been counted since 2026-12-28.'
  )
  const figures = screen
    .getAllByRole('row')
    .filter((row) => within(row).queryByText('¥15'))
  expect(within(figures[1]).getAllByRole('cell')[1]).toHaveTextContent('0')

  await user.click(within(figures[0]).getByRole('button', { name: '1,234' }))
  const dialog = within(await screen.findByRole('dialog'))
  expect(dialog.getAllByRole('row').map((row) => row.textContent)).toEqual([
    'Day (Beijing time)Clicks',
    '2026-12-301,200',
    '2026-12-2834',
  ])
})

it('leaves clicks out on a server that does not count them', async () => {
  renderPage(ROLE.SUPER_ADMIN)

  expect(await screen.findByText('¥15')).toBeVisible()
  expect(screen.queryByRole('columnheader', { name: 'Clicks' })).toBeNull()
  expect(screen.queryByText(/not how many people opened it/)).toBeNull()
})
