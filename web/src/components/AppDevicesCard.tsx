import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { UsbGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useAppDevices,
  useGrantAppDevice,
  useRevokeAppDevice,
} from '../queries/appDevices'
import { LoadError } from './LoadError'

// USB, video and GPU devices an instance admin has given this app.
export function AppDevicesCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appDevices')
  const current = useAppDevices(appName)
  const grant = useGrantAppDevice(appName)
  const revoke = useRevokeAppDevice(appName)
  const [path, setPath] = useState('')
  const [confirming, setConfirming] = useState(false)
  const devices = current.data?.devices ?? []
  const supported = current.data?.supported ?? false

  const fail = (err: Error) =>
    toast.add({ title: t('failed'), description: err.message, type: 'error' })
  const confirm = () =>
    grant.mutate(path.trim(), {
      onSuccess: () => {
        setPath('')
        setConfirming(false)
        toast.add({ title: t('granted'), type: 'success' })
      },
      onError: (err: Error) => {
        setConfirming(false)
        fail(err)
      },
    })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {current.isError ? (
          <LoadError
            error={current.error}
            onRetry={() => void current.refetch()}
          />
        ) : devices.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : null}
        <ul className="space-y-2">
          {devices.map((d) => (
            <li key={d.path} className="flex flex-wrap items-center gap-2">
              <UsbGlassIcon className="size-4" aria-hidden />
              <span className="font-mono text-xs">{d.path}</span>
              <Badge variant="outline">{t(`class.${d.class}`)}</Badge>
              {d.active ? null : (
                <Badge variant="destructive" title={d.reason}>
                  {t(d.still_attached ? 'stillAttached' : 'inactive')}
                </Badge>
              )}
              <Button
                variant="outline"
                size="sm"
                className="ml-auto"
                disabled={revoke.isPending || d.still_attached}
                onClick={() => {
                  revoke.mutate(d.path, {
                    onSuccess: () =>
                      toast.add({ title: t('revoked'), type: 'success' }),
                    onError: fail,
                  })
                }}
              >
                {t('revoke')}
              </Button>
              {!d.active && d.reason ? (
                <p className="basis-full text-xs text-muted-foreground">
                  {d.reason}
                </p>
              ) : null}
            </li>
          ))}
        </ul>
        {current.data && !supported ? (
          <p className="text-sm text-muted-foreground">{t('unsupported')}</p>
        ) : null}
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (path.trim()) setConfirming(true)
          }}
        >
          <Input
            aria-label={t('pathLabel')}
            placeholder="/dev/ttyUSB0"
            className="font-mono"
            value={path}
            onChange={(e) => {
              setPath(e.target.value)
            }}
          />
          <Button type="submit" disabled={!supported || !path.trim()}>
            {t('grant')}
          </Button>
        </form>
        <p className="text-xs text-muted-foreground">{t('adminOnly')}</p>
      </CardContent>
      <ModalShell
        open={confirming}
        onOpenChange={setConfirming}
        size="md"
        title={t('confirmTitle')}
        subtitle={t('confirmDescription', { app: appName })}
        focusBody
      >
        <div className="grid gap-4">
          <p className="rounded-md bg-muted px-3 py-2 font-mono text-xs">
            {path.trim()}
          </p>
          <ModalFooter>
            <Button
              variant="outline"
              onClick={() => {
                setConfirming(false)
              }}
            >
              {t('cancel')}
            </Button>
            <Button disabled={grant.isPending} onClick={confirm}>
              {t('grant')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </Card>
  )
}

export default AppDevicesCard

// ref: 2eecf93938c9
