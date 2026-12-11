import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { toast } from '@/components/ui/toast'
import { BrandTile } from '../BrandLogoBadge'
import {
  useApplyPrivateAccess,
  useRevertPrivateAccess,
  usePrivateAccess,
  type PrivateAccessApplyResult,
  type PrivateAccessExposure,
  type PrivateAccessStatus,
} from '../../queries/privateAccess'
import { SettingsFormAlerts } from '../SettingsCard'

// Product names, not translated copy.
const TAILSCALE = 'Tailscale'
const WIREGUARD = 'WireGuard'

export function PrivateAccessCard() {
  const { data: status } = usePrivateAccess()
  if (!status) return null
  return <PrivateAccessBody status={status} />
}

function ExposureList({ items }: { items: PrivateAccessExposure[] }) {
  return (
    <ul className="flex flex-wrap gap-x-4 gap-y-1">
      {items.map((e) => (
        <li key={`${e.app}-${e.kind}-${e.detail}`} className="text-xs">
          <span className="font-medium">{e.app}</span>{' '}
          <code className="font-mono text-muted-foreground">{e.detail}</code>
        </li>
      ))}
    </ul>
  )
}

function PrivateAccessBody({ status }: { status: PrivateAccessStatus }) {
  const { t } = useTranslation('settings')
  const apply = useApplyPrivateAccess()
  const revert = useRevertPrivateAccess()
  const [picked, setPicked] = useState<string[]>([])
  const [result, setResult] = useState<PrivateAccessApplyResult | null>(null)
  const link = status.links.find((l) => l.name === status.selected)
  const movable = status.apps.filter((a) => a.eligible)

  function toggle(app: string, on: boolean) {
    setPicked((cur) => (on ? [...cur, app] : cur.filter((a) => a !== app)))
  }

  function run() {
    apply.mutate(picked, {
      onSuccess: (r) => {
        setResult(r)
        setPicked([])
        toast.add({ title: t('privateAccess.applied'), type: 'success' })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <BrandTile name="tailscale" label={TAILSCALE} size="xs" />
          <BrandTile name="wireguard" label={WIREGUARD} size="xs" />
          {t('privateAccess.title')}
          {link ? <Badge variant="outline">{link.name}</Badge> : null}
        </CardTitle>
        <CardDescription>{t('privateAccess.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4 text-sm">
        {!status.detected ? (
          <p className="text-muted-foreground">{t('privateAccess.none')}</p>
        ) : (
          <div className="space-y-2">
            <p>
              {t('privateAccess.address')}{' '}
              <code className="font-mono">{status.address}</code>
            </p>
            {status.dashboard_url ? (
              <p>
                {t('privateAccess.dashboard')}{' '}
                <a
                  className="underline underline-offset-4"
                  href={status.dashboard_url}
                >
                  {status.dashboard_url}
                </a>
              </p>
            ) : (
              <p className="text-muted-foreground">
                {t('privateAccess.dashboardOff')}
              </p>
            )}
            <ul className="flex flex-wrap gap-x-4 gap-y-1">
              {status.urls.map((u) => (
                <li key={u.app}>
                  <a className="underline underline-offset-4" href={u.url}>
                    {u.app}
                  </a>
                </li>
              ))}
            </ul>
          </div>
        )}

        <div className="space-y-1">
          <p className="font-medium">
            {t('privateAccess.publicNow', { count: status.public.length })}
          </p>
          <ExposureList items={status.public} />
        </div>

        {status.rebound.length > 0 ? (
          <div className="space-y-2">
            <p className="font-medium">{t('privateAccess.reboundTitle')}</p>
            <ul className="space-y-1">
              {status.rebound.map((b) => (
                <li key={b.app} className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">{b.app}</span>
                  <code className="font-mono text-muted-foreground">
                    {b.address}
                  </code>
                  {b.stale ? (
                    <Badge variant="destructive">
                      {t('privateAccess.stale')}
                    </Badge>
                  ) : null}
                  <Button
                    variant={b.stale ? 'default' : 'outline'}
                    size="sm"
                    disabled={revert.isPending}
                    onClick={() =>
                      revert.mutate([b.app], {
                        onSuccess: () =>
                          toast.add({
                            title: t('privateAccess.reverted'),
                            type: 'success',
                          }),
                      })
                    }
                  >
                    {t('privateAccess.revert')}
                  </Button>
                </li>
              ))}
            </ul>
          </div>
        ) : null}

        {status.detected && movable.length > 0 ? (
          <div className="space-y-2">
            <p className="font-medium">{t('privateAccess.moveTitle')}</p>
            {!status.enabled ? (
              <p className="text-muted-foreground">
                {t('privateAccess.disabled')}{' '}
                <Link
                  to="/settings/security-runtime"
                  className="underline underline-offset-4"
                >
                  {t('privateAccess.openSettings')}
                </Link>
              </p>
            ) : null}
            <ul className="flex flex-wrap gap-x-4 gap-y-1">
              {movable.map((a) => (
                <li key={a.app} className="flex items-center gap-2">
                  <Checkbox
                    checked={picked.includes(a.app)}
                    disabled={!status.enabled}
                    onCheckedChange={(on) => toggle(a.app, on === true)}
                    aria-label={a.app}
                  />
                  {a.app}
                </li>
              ))}
            </ul>
            <Button
              onClick={run}
              disabled={
                !status.enabled || picked.length === 0 || apply.isPending
              }
            >
              {t('privateAccess.apply')}
            </Button>
          </div>
        ) : null}

        {result ? (
          <div className="space-y-1" role="status">
            <p className="font-medium">
              {result.diff.added.length === 0
                ? t('privateAccess.nothingNew')
                : t('privateAccess.newPublic')}
            </p>
            <p className="text-muted-foreground">
              {t('privateAccess.removed', {
                count: result.diff.removed.length,
              })}
            </p>
            <ExposureList items={result.diff.removed} />
          </div>
        ) : null}

        <SettingsFormAlerts
          alerts={[
            apply.isError && { key: 'apply', message: apply.error.message },
            revert.isError && {
              key: 'revert',
              message: revert.error.message,
            },
          ]}
        />
      </CardContent>
    </Card>
  )
}

// ref: 2abe27283ea7
