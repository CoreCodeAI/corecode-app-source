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
export type CampaignVocabularyEntry = {
  value: string
  label: string
  default_medium?: string
}

export type CampaignLink = {
  id: number
  slug: string
  source: string
  medium: string
  campaign: string
  content: string
  term: string
  target_path: string
  /** The invite code the link carries as `?aff=`; '' for none. */
  aff_code: string
  note: string
  created_by: number
  created_at: number
  /** Unix seconds; 0 while the link is active. */
  archived_at: number
}

export type CampaignLinksPage = {
  links: CampaignLink[]
  sources: CampaignVocabularyEntry[]
  media: CampaignVocabularyEntry[]
  target_paths: string[]
  campaigns: string[]
  /**
   * The promotion channels' invite codes, to suggest. Absent from a server
   * that cannot store a link's invite code yet.
   */
  aff_codes?: string[]
}

export type CampaignLinkInput = {
  slug: string
  source: string
  medium: string
  campaign: string
  content: string
  term: string
  target_path: string
  aff_code: string
  note: string
}

export type CampaignTouchFigures = {
  registered: number
  paid: number
  paid_amount: number
}

export type CampaignStatsRow = {
  key: string
  first: CampaignTouchFigures
  last: CampaignTouchFigures
}

export type CampaignLinkStats = {
  since: number
  registered: number
  /** Keyed by the link's id, as a string. */
  by_link: CampaignStatsRow[]
  by_campaign: CampaignStatsRow[]
  by_source: CampaignStatsRow[]
  /** Absent from a server that does not count clicks yet. */
  clicks?: CampaignLinkClicks
}

export type CampaignClickRow = {
  /** The link's id, as in `by_link`. A link without a click has no row. */
  key: string
  clicks: number
  /** The Beijing days with a click, as YYYY-MM-DD, newest first. */
  days: { day: string; clicks: number }[]
}

export type CampaignLinkClicks = {
  /** The first Beijing day with a counted click, or '' before one. */
  counted_since: string
  by_link: CampaignClickRow[]
}

export type CampaignStatsDays = 7 | 30 | 90 | 0
export type CampaignTouch = 'first' | 'last'
