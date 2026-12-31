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
/** The media's names, as translation keys; the server's labels are the tags themselves. */
export const MEDIUM_LABEL_KEYS: Record<string, string> = {
  social: 'Social media',
  forum: 'Forum',
  community: 'Community',
  video: 'Video',
  email: 'Email campaign',
  cpc: 'Paid search',
  paid_social: 'Paid social',
  referral: 'Partner referral',
  qr: 'QR code',
}

/** The landing pages' names, as translation keys. */
export const TARGET_LABEL_KEYS: Record<string, string> = {
  '/sign-up': 'Sign up',
  '/pricing': 'Pricing',
  '/docs/': 'Docs',
  '/docs/video': 'Docs',
}

/**
 * The home pages other than `/`, named by their own language in every
 * language. The language of `/` depends on the site.
 */
export const HOME_LANGUAGES: Record<string, string> = {
  '/en/': 'English',
  '/en': 'English',
  '/zh': '简体中文',
  '/ja/': '日本語',
  '/ko/': '한국어',
  '/ru/': 'Русский',
  '/zh-tw/': '繁體中文',
}
