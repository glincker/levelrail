import { useState } from 'react'
import { useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { useRestartApp, useStartApp, useStopApp } from '@/queries/apps'
import { useCheckImageUpdate } from '@/queries/imageAutoUpdate'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

type PowerAction = 'restart' | 'stop' | 'start'

/** Sources without a run endpoint (deploy, compose update, unknown) get the page link. */
export function RunScheduleAction({ feed }: FixActionProps) {
  const { can } = useAbilities()
  const app = feed.params?.app
  const source = feed.params?.source
  if (app && can('deploy')) {
    if (source === 'image_update') return <CheckImage app={app} />
    if (source === 'restart' || source === 'stop' || source === 'start') {
      return <Power app={app} action={source} />
    }
  }
  return <OpenPage link={feed.link} name={feed.subject} />
}

function OpenPage({ link, name }: Readonly<{ link?: string; name: string }>) {
  const { t } = useTranslation('runNowFix')
  const router = useRouter()
  if (!link) return null
  return (
    <Button
      size="sm"
      aria-label={t('openLabel', { name })}
      onClick={() => {
        router.history.push(link)
      }}
    >
      {t('open')}
    </Button>
  )
}

function CheckImage({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('runNowFix')
  const check = useCheckImageUpdate(app)
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={check.isPending}
        aria-label={t('label', { name: app })}
        onClick={() => {
          check.mutate(
            { apply: false },
            {
              onSuccess: (result) => {
                toast.add({ title: result.last_result ?? t('done') })
                refresh()
              },
            },
          )
        }}
      >
        {t('button')}
      </Button>
      <ActionError error={check.error} />
    </>
  )
}

function Power({
  app,
  action,
}: Readonly<{ app: string; action: PowerAction }>) {
  const { t } = useTranslation('runNowFix')
  const restart = useRestartApp()
  const stop = useStopApp()
  const start = useStartApp()
  const run = { restart, stop, start }[action]
  const refresh = useRefreshFeed()
  const [confirming, setConfirming] = useState(false)
  const runNow = () => {
    run.mutate(app, {
      onSuccess: () => {
        toast.add({ title: t('done'), type: 'success' })
        setConfirming(false)
        refresh()
      },
    })
  }
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={run.isPending}
        aria-label={t('label', { name: app })}
        onClick={() => {
          // Starting is harmless; restart and stop interrupt the app.
          if (action === 'start') runNow()
          else setConfirming(true)
        }}
      >
        {t('button')}
      </Button>
      {confirming && action !== 'start' ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setConfirming(false)
          }}
          title={t(`${action}Title`, { name: app })}
          description={t(`${action}Body`)}
          confirmLabel={t('button')}
          pending={run.isPending}
          error={run.error?.message}
          onConfirm={runNow}
        />
      ) : null}
      <ActionError error={run.error} />
    </>
  )
}
