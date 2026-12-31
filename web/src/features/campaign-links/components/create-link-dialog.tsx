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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { handleServerError } from '@/lib/handle-server-error'
import { isIskraSite, isOnefareSite } from '@/lib/site'

import { CAMPAIGN_LINKS_KEY, createCampaignLink } from '../api'
import {
  HOME_LANGUAGES,
  MEDIUM_LABEL_KEYS,
  TARGET_LABEL_KEYS,
} from '../constants'
import {
  fullLink,
  linkDraftProblem,
  normalizeCampaign,
  shortLink,
  suggestSlug,
} from '../lib'
import type {
  CampaignLink,
  CampaignLinkInput,
  CampaignLinksPage,
} from '../types'
import { LinkResult } from './link-result'

const FORM_ID = 'create-campaign-link'

const EMPTY: CampaignLinkInput = {
  slug: '',
  source: '',
  medium: '',
  campaign: '',
  content: '',
  term: '',
  target_path: '/',
  aff_code: '',
  note: '',
}

function Field(props: {
  id: string
  label: string
  hint?: string
  className?: string
  children: ReactNode
}) {
  return (
    <div className={props.className ?? 'flex min-w-0 flex-col gap-2'}>
      <Label htmlFor={props.id}>{props.label}</Label>
      {props.children}
      {props.hint && (
        <p className='text-muted-foreground text-xs'>{props.hint}</p>
      )}
    </div>
  )
}

function LinkPreview(props: { label: string; value: string | null }) {
  const { t } = useTranslation()
  return (
    <div className='bg-muted flex min-w-0 gap-2 rounded-md px-3 py-2 text-sm'>
      <span className='text-muted-foreground shrink-0'>{props.label}</span>
      {props.value ? (
        <code className='min-w-0 flex-1 font-mono break-all'>
          {props.value}
        </code>
      ) : (
        <span>{t('Shown once the channel and campaign are filled in')}</span>
      )}
    </div>
  )
}

/** The form that makes a promotion link, then the link to copy and its QR code. */
export function CreateLinkDialog(props: {
  page: CampaignLinksPage
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // Campaign and placement hold what was typed: rewriting the field while an
  // input method is composing would break it.
  const [input, setInput] = useState<CampaignLinkInput>(EMPTY)
  // The short name follows the other fields until edited by hand.
  const [slugEdited, setSlugEdited] = useState(false)
  const [created, setCreated] = useState<CampaignLink | null>(null)

  const campaign = normalizeCampaign(input.campaign)
  const content = normalizeCampaign(input.content)
  const draft: CampaignLinkInput = {
    ...input,
    campaign,
    content,
    // Only a search ad has a keyword; the field is hidden for other media.
    term: input.medium === 'cpc' ? input.term : '',
    aff_code: input.aff_code.trim(),
    slug: slugEdited
      ? input.slug
      : suggestSlug(input.source, campaign, content),
  }
  const problem = linkDraftProblem(draft, props.page)
  const ready = Boolean(draft.source && draft.medium && campaign)
  const origin = window.location.origin
  const affCodes = props.page.aff_codes
  let rootLanguage = '简体中文'
  if (isIskraSite()) rootLanguage = 'Русский'
  if (isOnefareSite()) rootLanguage = 'English'

  const set = (patch: Partial<CampaignLinkInput>) =>
    setInput((previous) => ({ ...previous, ...patch }))

  const create = useMutation({
    mutationFn: () => createCampaignLink(draft),
    onSuccess: async (link) => {
      toast.success(t('Promotion link created'))
      setCreated(link)
      await queryClient.invalidateQueries({ queryKey: CAMPAIGN_LINKS_KEY })
    },
    onError: (error) =>
      handleServerError(error, t('Failed to create the link')),
  })

  const targetLabel = (path: string) => {
    const language = path === '/' ? rootLanguage : HOME_LANGUAGES[path]
    if (language) return `${t('Home')} · ${language} (${path})`
    const key = TARGET_LABEL_KEYS[path]
    return key ? `${t(key)} (${path})` : path
  }

  const onOpenChange = (open: boolean) => {
    if (!open) props.onClose()
  }

  if (created) {
    return (
      <Dialog
        open
        onOpenChange={onOpenChange}
        title={t('Promotion link created')}
        description={`/c/${created.slug}`}
        footer={
          <>
            <Button
              variant='outline'
              onClick={() => {
                // The next link is usually the same campaign elsewhere.
                setInput({
                  ...EMPTY,
                  campaign: created.campaign,
                  target_path: created.target_path,
                })
                setSlugEdited(false)
                setCreated(null)
              }}
            >
              {t('Create another')}
            </Button>
            <Button onClick={props.onClose}>{t('Done')}</Button>
          </>
        }
      >
        <LinkResult link={created} />
      </Dialog>
    )
  }

  return (
    <Dialog
      open
      onOpenChange={onOpenChange}
      title={t('Create promotion link')}
      description={t(
        'Choose a channel and a campaign to get a short link with utm tags. The tags, invite code and short name cannot be changed once created.'
      )}
      footer={
        <>
          <Button variant='outline' onClick={props.onClose}>
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form={FORM_ID}
            disabled={problem !== null || create.isPending}
          >
            {t('Create')}
          </Button>
        </>
      }
    >
      <form
        id={FORM_ID}
        className='grid gap-4 sm:grid-cols-2'
        onSubmit={(event) => {
          event.preventDefault()
          if (!problem && !create.isPending) create.mutate()
        }}
      >
        <Field id='campaign-link-source' label={t('Channel')}>
          <NativeSelect
            id='campaign-link-source'
            className='w-full'
            value={input.source}
            onChange={(event) => {
              const source = props.page.sources.find(
                (entry) => entry.value === event.target.value
              )
              set({
                source: event.target.value,
                medium: source?.default_medium ?? input.medium,
              })
            }}
          >
            <NativeSelectOption value=''>
              {t('Choose a platform')}
            </NativeSelectOption>
            {props.page.sources.map((entry) => (
              <NativeSelectOption key={entry.value} value={entry.value}>
                {entry.label}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        <Field
          id='campaign-link-medium'
          label={t('Channel type')}
          hint={t('Set by the channel; it rarely needs changing.')}
        >
          <NativeSelect
            id='campaign-link-medium'
            className='w-full'
            value={input.medium}
            onChange={(event) => set({ medium: event.target.value })}
          >
            <NativeSelectOption value=''>
              {t('Choose a medium')}
            </NativeSelectOption>
            {props.page.media.map((entry) => (
              <NativeSelectOption key={entry.value} value={entry.value}>
                {t(MEDIUM_LABEL_KEYS[entry.value] ?? entry.label)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        <Field
          id='campaign-link-campaign'
          label={t('Campaign')}
          className='flex min-w-0 flex-col gap-2 sm:col-span-2'
          hint={t(
            'Use the same name for one campaign on every channel. Saved as {{name}}',
            { name: campaign || '--' }
          )}
        >
          <Input
            id='campaign-link-campaign'
            list='campaign-link-campaigns'
            placeholder='launch_202612'
            value={input.campaign}
            onChange={(event) => set({ campaign: event.target.value })}
          />
          <datalist id='campaign-link-campaigns'>
            {props.page.campaigns.map((value) => (
              <option key={value} value={value} />
            ))}
          </datalist>
        </Field>
        <Field
          id='campaign-link-content'
          label={t('Creative / KOL (optional)')}
          hint={
            content === input.content
              ? undefined
              : t('Saved as {{name}}', { name: content || '--' })
          }
        >
          <Input
            id='campaign-link-content'
            placeholder='pinned_post'
            value={input.content}
            onChange={(event) => set({ content: event.target.value })}
          />
        </Field>
        {affCodes && (
          <Field
            id='campaign-link-aff'
            label={t('Invite code (optional)')}
            hint={t("Sign-ups through the link count as this code's invitees.")}
          >
            <Input
              id='campaign-link-aff'
              list='campaign-link-aff-codes'
              maxLength={32}
              value={input.aff_code}
              onChange={(event) => set({ aff_code: event.target.value })}
            />
            <datalist id='campaign-link-aff-codes'>
              {affCodes.map((value) => (
                <option key={value} value={value} />
              ))}
            </datalist>
          </Field>
        )}
        <Field id='campaign-link-target' label={t('Landing page')}>
          <NativeSelect
            id='campaign-link-target'
            className='w-full'
            value={input.target_path}
            onChange={(event) => set({ target_path: event.target.value })}
          >
            {props.page.target_paths.map((path) => (
              <NativeSelectOption key={path} value={path}>
                {targetLabel(path)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Field>
        {input.medium === 'cpc' && (
          <Field id='campaign-link-term' label={t('Search keyword (optional)')}>
            <Input
              id='campaign-link-term'
              value={input.term}
              onChange={(event) => set({ term: event.target.value })}
            />
          </Field>
        )}
        <Field
          id='campaign-link-slug'
          label={t('Short name')}
          className='flex min-w-0 flex-col gap-2 sm:col-start-1'
        >
          <Input
            id='campaign-link-slug'
            className='font-mono'
            placeholder={t('Filled in for you; can be edited')}
            value={slugEdited || ready ? draft.slug : ''}
            maxLength={40}
            onChange={(event) => {
              setSlugEdited(true)
              set({ slug: event.target.value.toLowerCase() })
            }}
          />
        </Field>
        <Field id='campaign-link-note' label={t('Note (optional)')}>
          <Input
            id='campaign-link-note'
            maxLength={200}
            value={input.note}
            onChange={(event) => set({ note: event.target.value })}
          />
        </Field>
        <div className='flex min-w-0 flex-col gap-3 sm:col-span-2'>
          <LinkPreview
            label={t('Short link')}
            value={ready && draft.slug ? shortLink(origin, draft.slug) : null}
          />
          <LinkPreview
            label={t('Full link')}
            value={ready ? fullLink(origin, draft) : null}
          />
          {ready && problem && (
            <p role='alert' className='text-destructive text-xs'>
              {t(problem)}
            </p>
          )}
        </div>
      </form>
    </Dialog>
  )
}
