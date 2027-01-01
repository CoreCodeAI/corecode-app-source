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
import { useTranslation } from 'react-i18next'

import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuota } from '@/lib/format'

import { formatChargeMoney } from '../lib/format'

/**
 * When the invite bonus is paid, and to whom. An invitee must have paid the
 * list price of the bonus, the same condition the server settles on.
 */
export function useInviteBonusTerms(bonusQuota: number): string {
  const { t, i18n } = useTranslation()
  const { status } = useStatus()
  const money =
    (bonusQuota / ((status?.quota_per_unit as number) || 500000)) *
    ((status?.price as number) || 1)
  return t(
    'When a friend you invite has paid at least {{money}} in total, you each get {{bonus}} within an hour. Your friend gets theirs only if they signed up with Google, GitHub or another third-party account, not directly with an email address.',
    {
      bonus: formatQuota(bonusQuota),
      money: formatChargeMoney(
        money,
        toIntlLocale(i18n.resolvedLanguage || i18n.language)
      ),
    }
  )
}
