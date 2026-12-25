import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useAbilities } from '../hooks/useAbilities'
import {
  useMutePipelineTest,
  useUnmutePipelineTest,
} from '../queries/pipelineTests'
import type { PipelineTestMute } from '../types/pipelineTests'
import { formatDateTime } from '../lib/formatDate'

const DEFAULT_MUTE_DAYS = 7

export function MuteTestButton({
  appName,
  pipelineName,
  testId,
  testName,
  maxDays,
}: {
  appName: string
  pipelineName: string
  testId: number
  testName: string
  maxDays: number
}) {
  const { t } = useTranslation('pipelines')
  const { can } = useAbilities()
  const mute = useMutePipelineTest(appName, pipelineName)
  const [open, setOpen] = useState(false)
  const [reason, setReason] = useState('')
  const [days, setDays] = useState(Math.min(DEFAULT_MUTE_DAYS, maxDays))
  const valid = reason.trim() !== '' && days >= 1 && days <= maxDays

  if (!can('deploy')) {
    return (
      <p className="text-xs text-muted-foreground">{t('testMute.noAccess')}</p>
    )
  }
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        {t('testMute.mute')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) mute.reset()
        }}
        size="sm"
        title={t('testMute.title')}
        subtitle={t('testMute.explain')}
        focusBody
        keepOpenOnOutsidePress
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!valid) return
            mute.mutate(
              { testId, reason: reason.trim(), days },
              { onSuccess: () => setOpen(false) },
            )
          }}
        >
          <p className="text-sm break-words text-foreground">{testName}</p>
          <div className="space-y-1">
            <Label htmlFor="mute-reason">{t('testMute.reason')}</Label>
            <Input
              id="mute-reason"
              value={reason}
              maxLength={500}
              required
              onChange={(e) => setReason(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="mute-days">
              {t('testMute.days', { max: maxDays })}
            </Label>
            <Input
              id="mute-days"
              type="number"
              min={1}
              max={maxDays}
              value={days}
              required
              onChange={(e) => setDays(Number(e.target.value))}
              className="w-28"
            />
          </div>
          {mute.error ? (
            <Alert variant="destructive">
              <AlertDescription>{mute.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setOpen(false)}
            >
              {t('testMute.cancel')}
            </Button>
            <Button type="submit" disabled={!valid || mute.isPending}>
              {t('testMute.confirm')}
            </Button>
          </ModalFooter>
        </form>
      </ModalShell>
    </>
  )
}

export function PipelineTestMuteList({
  appName,
  pipelineName,
  mutes,
}: {
  appName: string
  pipelineName: string
  mutes: PipelineTestMute[]
}) {
  const { t } = useTranslation('pipelines')
  const { can } = useAbilities()
  const unmute = useUnmutePipelineTest(appName, pipelineName)

  if (mutes.length === 0) return null
  return (
    <section
      aria-label={t('testMute.listTitle')}
      className="space-y-2 rounded-lg border border-border p-3 text-sm"
    >
      <h3 className="font-semibold text-foreground">
        {t('testMute.listTitle')}
      </h3>
      {unmute.error ? (
        <Alert variant="destructive">
          <AlertDescription>{unmute.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <ul className="divide-y divide-border">
        {mutes.map((m) => (
          <li
            key={m.id}
            className="flex flex-wrap items-center justify-between gap-2 py-1.5"
          >
            <span className="min-w-0 break-words text-foreground">
              {[m.class, m.name].filter(Boolean).join(' ')}
              <span className="block text-xs text-muted-foreground">
                {[m.job, m.suite].filter(Boolean).join(' / ')}: {m.reason}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t('testMute.meta', {
                  by: m.created_by,
                  until: formatDateTime(m.expires_at),
                })}
              </span>
            </span>
            <span className="flex items-center gap-2">
              <Badge variant="outline">{t('testMute.badge')}</Badge>
              {can('deploy') ? (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={unmute.isPending}
                  onClick={() => unmute.mutate(m.id)}
                >
                  {t('testMute.unmute')}
                </Button>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: 8de1d8db7e6a
