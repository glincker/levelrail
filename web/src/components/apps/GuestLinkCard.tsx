import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { formatDateTime } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { useAppLoginGate } from '../../queries/appLoginGate'
import {
  type GuestLink,
  useCreateGuestLink,
  useGuestLinks,
  useRevokeGuestLink,
} from '../../queries/guestLinks'
import { TruncatedText } from '@/components/ui/TruncatedText'

const DURATIONS = ['1d', '7d', '30d'] as const

// Creates, lists and revokes guest links of one app, or of one preview when prNumber is set.
export function GuestLinkPanel({
  appName,
  prNumber,
}: {
  appName: string
  prNumber?: number
}) {
  const { t } = useTranslation('domains')
  const { data: links, error } = useGuestLinks(appName, true, prNumber)
  const create = useCreateGuestLink(appName, prNumber)
  const revoke = useRevokeGuestLink(appName, prNumber)
  const [label, setLabel] = useState('')
  const [expiresIn, setExpiresIn] = useState('7d')

  const fail = (err: Error) => toast.add({ title: err.message, type: 'error' })
  const url = create.data?.url
  const active = (links ?? []).filter((l) => l.status === 'active')
  const date = (l: GuestLink) => formatDateTime(l.expires_at)

  return (
    <div className="space-y-2">
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate(
            { label: label.trim(), expires_in: expiresIn },
            { onSuccess: () => setLabel(''), onError: fail },
          )
        }}
      >
        <Input
          className="max-w-56"
          aria-label={t('guestLink.label')}
          placeholder={t('guestLink.label')}
          maxLength={80}
          value={label}
          onChange={(e) => setLabel(e.target.value)}
        />
        <NativeSelect
          aria-label={t('guestLink.expires')}
          value={expiresIn}
          onChange={(e) => setExpiresIn(e.target.value)}
        >
          {DURATIONS.map((d) => (
            <option key={d} value={d}>
              {t(`guestLink.duration.${d}`)}
            </option>
          ))}
        </NativeSelect>
        <Button type="submit" disabled={!label.trim() || create.isPending}>
          {t('guestLink.create')}
        </Button>
      </form>
      {url ? (
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">{t('guestLink.once')}</p>
          <div className="flex items-center gap-2">
            <TruncatedText
              as="code"
              text={url}
              className="min-w-0 flex-1 truncate rounded bg-background px-2 py-1 text-xs"
            />
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                void copyText(url, undefined, { title: t('guestLink.copied') })
              }}
            >
              {t('guestLink.copy')}
            </Button>
          </div>
        </div>
      ) : null}
      {active.map((link) => (
        <div
          key={link.id}
          className="flex flex-wrap items-center justify-between gap-2 text-sm"
        >
          <span className="min-w-0 truncate">
            {link.label}
            <span className="ml-2 text-xs text-muted-foreground">
              {t('guestLink.until', { date: date(link) })}
            </span>
          </span>
          <ConfirmAction
            title={t('guestLink.revokeTitle', { label: link.label })}
            consequences={[t('guestLink.revokeConsequence')]}
            confirmLabel={t('guestLink.revoke')}
            pending={revoke.isPending}
            onConfirm={(close) =>
              revoke.mutate(link.id, {
                onSuccess: () => {
                  create.reset()
                  close()
                },
                onError: fail,
              })
            }
            trigger={(openDialog) => (
              <Button variant="ghost" size="sm" onClick={openDialog}>
                {t('guestLink.revoke')}
              </Button>
            )}
          />
        </div>
      ))}
    </div>
  )
}

// Invites someone to this one app without giving them a dashboard account.
export function GuestLinkCard({ appName }: { appName: string }) {
  const { t } = useTranslation('domains')
  const { data: gate } = useAppLoginGate(appName)
  if (!gate?.enabled || gate.inherited_from) return null

  return (
    <div className="space-y-2 rounded-md border border-border bg-muted/30 p-3">
      <div>
        <p className="text-sm font-medium">{t('guestLink.title')}</p>
        <p className="text-xs text-muted-foreground">
          {t('guestLink.description')}
        </p>
      </div>
      <GuestLinkPanel appName={appName} />
    </div>
  )
}

// ref: 4324be0166b8
