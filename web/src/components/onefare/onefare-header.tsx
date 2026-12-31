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
import { Link } from '@tanstack/react-router'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { onefareNavLinks } from '@/lib/onefare-nav'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

export type OnefareHeaderProps = {
  className?: string
  /** Controls after the menu: language, theme, account. */
  children?: ReactNode
}

const MENU_ID = 'onefare-menu'

/**
 * The black sign onefare.dev's own pages carry, on the console's public and
 * sign-in pages. styles/onefare.css draws it (data-slot='onefare-header').
 */
export function OnefareHeader(props: OnefareHeaderProps) {
  const { t } = useTranslation()
  const signedIn = useAuthStore((s) => !!s.auth.user)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open])

  const links = (
    <>
      {onefareNavLinks(t).map((link) => (
        <a key={link.href} href={link.href}>
          {link.title}
        </a>
      ))}
      {signedIn ? (
        <Link to='/dashboard'>{t('Console')}</Link>
      ) : (
        <Link to='/sign-in'>{t('Sign in')}</Link>
      )}
    </>
  )

  return (
    <header data-slot='onefare-header' className={cn(props.className)}>
      <div data-slot='onefare-header-row'>
        <a href='/' data-slot='onefare-brand'>
          <svg viewBox='0 0 30 30' aria-hidden='true'>
            <path
              fill='currentColor'
              fillRule='evenodd'
              d='M15 0a15 15 0 1 1 0 30 15 15 0 0 1 0-30Zm1.9 6.4-6.7 3v3.3l3.2-1.2v12h3.5Z'
            />
          </svg>
          Onefare
        </a>
        <nav data-slot='onefare-nav'>{links}</nav>
        <div className='flex items-center gap-1'>{props.children}</div>
        <button
          type='button'
          data-slot='onefare-menu-button'
          aria-expanded={open}
          aria-controls={MENU_ID}
          onClick={() => setOpen((value) => !value)}
        >
          {t('Menu')}
        </button>
      </div>
      <nav id={MENU_ID} hidden={!open} data-slot='onefare-menu'>
        {links}
      </nav>
    </header>
  )
}
