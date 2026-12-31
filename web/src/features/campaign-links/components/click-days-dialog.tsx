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

import { Dialog } from '@/components/dialog'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import type { CampaignClickRow } from '../types'

/** One link's clicks for each Beijing day that had any, newest first. */
export function ClickDaysDialog(props: {
  title: string
  row: CampaignClickRow
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <Dialog
      open
      onOpenChange={(next) => !next && props.onClose()}
      title={props.title}
      description={t('Clicks by day')}
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Day (Beijing time)')}</TableHead>
            <TableHead className='text-right'>{t('Clicks')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {props.row.days.map((entry) => (
            <TableRow key={entry.day}>
              <TableCell className='font-mono'>{entry.day}</TableCell>
              <TableCell className='text-right'>
                {formatNumber(entry.clicks, locale)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Dialog>
  )
}
