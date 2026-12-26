import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import {
  useAppProtection,
  useSetAppProtection,
} from '../../queries/appProtection'

export function AppLockBanner({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('settingsKit')
  const { data } = useAppProtection(appName)
  if (!data?.protected) return null
  return (
    <Alert variant="warning" role="status">
      <AlertDescription className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1 wrap-anywhere">
          {t('appLock.banner', { reason: data.protection?.reason ?? '' })}
        </span>
        <Link
          to="/apps/$name/deploy-settings"
          params={{ name: appName }}
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
        >
          {t('appLock.manage')}
        </Link>
      </AlertDescription>
    </Alert>
  )
}

export function AppLockCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('settingsKit')
  const canWrite = useCanWriteSensitive()
  const { data, error } = useAppProtection(appName)
  const set = useSetAppProtection(appName)
  const [reason, setReason] = useState('')
  const locked = data?.protected === true
  const failure = set.error ?? error

  return (
    <Card>
      <CardContent className="space-y-3 p-5">
        <div>
          <h3 className="flex items-center gap-2 text-sm font-semibold">
            <LockGlassIcon className="size-5" aria-hidden="true" />
            {t('appLock.title')}
          </h3>
          <p className="text-xs text-muted-foreground">{t('appLock.intro')}</p>
        </div>
        {locked ? (
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="min-w-0 text-sm wrap-anywhere">
              {t('appLock.locked', { reason: data.protection?.reason ?? '' })}
            </p>
            {canWrite ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={set.isPending}
                onClick={() => {
                  set.mutate(null)
                }}
              >
                {t('appLock.unlock')}
              </Button>
            ) : null}
          </div>
        ) : canWrite && data ? (
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (reason.trim() === '') return
              set.mutate(reason.trim(), {
                onSuccess: () => {
                  setReason('')
                },
              })
            }}
          >
            <Input
              value={reason}
              aria-label={t('appLock.reason')}
              placeholder={t('appLock.reason')}
              className="min-w-0 flex-1"
              onChange={(e) => {
                setReason(e.target.value)
              }}
            />
            <Button
              type="submit"
              size="sm"
              disabled={reason.trim() === '' || set.isPending}
            >
              {t('appLock.lock')}
            </Button>
          </form>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('appLock.unlocked')}
          </p>
        )}
        {failure ? (
          <p role="alert" className="text-sm text-destructive">
            {failure.message}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: e9407be1f572
