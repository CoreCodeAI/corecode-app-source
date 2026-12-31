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
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthLayout } from '../auth-layout'

vi.mock('@tanstack/react-router', () => ({
  Link: (props: { children: React.ReactNode }) => <a>{props.children}</a>,
}))
vi.mock('@/components/language-switcher', () => ({
  LanguageSwitcher: () => null,
}))
vi.mock('@/components/theme-switch', () => ({ ThemeSwitch: () => null }))

function renderLayout(theme?: string) {
  if (theme) document.documentElement.setAttribute('data-site-theme', theme)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AuthLayout>
        <p>sign-up form</p>
      </AuthLayout>
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  document.documentElement.removeAttribute('data-site-theme')
})

describe('AuthLayout', () => {
  it('pitches the Claude relay beside the form on CoreCode', () => {
    renderLayout()
    expect(screen.getByText('sign-up form')).toBeInTheDocument()
    expect(screen.getByRole('complementary')).toBeInTheDocument()
    expect(screen.getAllByText('nothing mixed in.').length).toBeGreaterThan(0)
  })

  it('shows Onefare the form without any of it', () => {
    renderLayout('onefare')
    expect(screen.getByText('sign-up form')).toBeInTheDocument()
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
    expect(screen.queryByText(/Claude/)).not.toBeInTheDocument()
    expect(screen.queryByText('nothing mixed in.')).not.toBeInTheDocument()
  })
})
