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
import type { TFunction } from 'i18next'

/**
 * CoreCode fork: the menu of onefare.dev's own pages (NAV in that repository's
 * src/layouts/Base.astro), so the site and the console show the same one. The
 * pages are static files beside the console, outside its router.
 */
export function onefareNavLinks(t: TFunction) {
  return [
    { title: t('Models'), href: '/stations', external: true, sameTab: true },
    { title: t('Pricing'), href: '/fares', external: true, sameTab: true },
    { title: t('Docs'), href: '/docs', external: true, sameTab: true },
    { title: t('Help'), href: '/help', external: true, sameTab: true },
  ]
}
