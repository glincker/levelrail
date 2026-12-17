import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useAbilities } from '@/hooks/useAbilities'
import { useChangeSSHGuard, useSSHGuard } from '../../queries/sshGuard'

/** NodeSSHGuardCard blocks sources of repeated SSH login failures on one node. */
export function NodeSSHGuardCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('sshGuard')
  const id = useId()
  const { can } = useAbilities()
  const canChange = can('root')
  const guard = useSSHGuard(nodeId)
  const change = useChangeSSHGuard(nodeId)
  const [cidr, setCidr] = useState('')

  function onAllow(e: FormEvent) {
    e.preventDefault()
    if (cidr.trim() === '') return
    change.mutate(
      { kind: 'allow', cidr: cidr.trim() },
      {
        onSuccess: () => {
          setCidr('')
        },
      },
    )
  }

  const data = guard.data

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ShieldGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('description')}
          {data
            ? ` ${t('policy', {
                failures: data.max_failures,
                window: Math.round(data.window_seconds / 60),
                block: Math.round(data.block_seconds / 60),
              })}`
            : ''}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        {guard.isPending ? (
          <p className="text-sm text-muted-foreground">{t('loading')}</p>
        ) : null}
        {guard.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {guard.error.message}
          </p>
        ) : null}
        {change.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {change.error.message}
          </p>
        ) : null}
        {data ? (
          <>
            <div className="flex items-center gap-2">
              <Switch
                id={`${id}-enabled`}
                checked={data.enabled}
                disabled={
                  !canChange ||
                  change.isPending ||
                  (!data.enabled && !data.supported)
                }
                onCheckedChange={(enabled: boolean) => {
                  change.mutate({ kind: 'enable', enabled })
                }}
              />
              <Label htmlFor={`${id}-enabled`}>{t('enable')}</Label>
            </div>
            {data.supported ? null : (
              <p className="text-sm text-muted-foreground">
                {t('unsupported', { reason: data.reason ?? '' })}
              </p>
            )}
            {data.blocks.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('noBlocks')}</p>
            ) : (
              <ul className="divide-y rounded-md border">
                {data.blocks.map((b) => (
                  <li
                    key={b.ip}
                    className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm"
                  >
                    <span className="font-mono break-all">{b.ip}</span>
                    <Badge variant="warning">
                      {t('remaining', {
                        minutes: Math.ceil(b.remaining_seconds / 60),
                      })}
                    </Badge>
                    {canChange ? (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="ml-auto"
                        disabled={change.isPending}
                        onClick={() => {
                          change.mutate({ kind: 'unblock', ip: b.ip })
                        }}
                      >
                        {t('unblock')}
                      </Button>
                    ) : null}
                  </li>
                ))}
              </ul>
            )}
            {canChange && data.blocks.length > 0 ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={change.isPending}
                onClick={() => {
                  change.mutate({ kind: 'unblockAll' })
                }}
              >
                {t('unblockAll')}
              </Button>
            ) : null}
            <div className="space-y-2">
              <p className="text-sm font-medium">{t('allowlist')}</p>
              <p className="text-xs text-muted-foreground">
                {t('allowlistHint')}
              </p>
              <ul className="flex flex-wrap gap-2">
                {data.allowlist.map((entry) => (
                  <li key={entry} className="flex items-center gap-1">
                    <Badge variant="muted">{entry}</Badge>
                    {canChange ? (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-label={t('remove', { entry })}
                        onClick={() => {
                          change.mutate({ kind: 'disallow', cidr: entry })
                        }}
                      >
                        <TrashGlassIcon className="size-4" aria-hidden="true" />
                      </Button>
                    ) : null}
                  </li>
                ))}
              </ul>
              {canChange ? (
                <form onSubmit={onAllow} className="flex items-end gap-2">
                  <div className="flex flex-col gap-1">
                    <Label htmlFor={`${id}-cidr`}>{t('cidr')}</Label>
                    <Input
                      id={`${id}-cidr`}
                      value={cidr}
                      placeholder="203.0.113.0/24"
                      onChange={(e) => {
                        setCidr(e.target.value)
                      }}
                    />
                  </div>
                  <Button type="submit" size="sm" disabled={change.isPending}>
                    {t('allow')}
                  </Button>
                </form>
              ) : null}
            </div>
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 1e5bec6bd36c
