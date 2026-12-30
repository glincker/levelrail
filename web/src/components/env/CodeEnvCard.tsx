import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  useFixEnvCode,
  useScanEnvCode,
  type EnvCodeFix,
} from '../../queries/envCodeScan'
import { useEnvWarningToast } from '../../hooks/useEnvWarningToast'

export function CodeEnvCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('envEditor')
  const scan = useScanEnvCode(appName)
  const fix = useFixEnvCode(appName)
  const [values, setValues] = useState<Record<string, string>>({})
  const [done, setDone] = useState<string[]>([])
  const data = scan.data
  const showWarnings = useEnvWarningToast()
  const missing = data?.missing.filter((m) => !done.includes(m.key)) ?? []
  const unused = data?.unused.filter((u) => !done.includes(u.key)) ?? []

  const apply = (change: EnvCodeFix) => {
    fix.mutate(change, {
      onSuccess: (warnings) => {
        showWarnings(warnings)
        setDone((d) => [...d, change.key])
        setValues((v) => ({ ...v, [change.key]: '' }))
        fix.reset()
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('codeScan.title')}</CardTitle>
        <CardDescription>{t('codeScan.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={scan.isPending}
          onClick={() => {
            setDone([])
            scan.mutate()
          }}
        >
          {scan.isPending ? t('codeScan.scanning') : t('codeScan.scan')}
        </Button>
        {scan.error ? (
          <p role="alert" className="text-sm text-destructive">
            {scan.error.message}
          </p>
        ) : null}
        {data && missing.length === 0 && unused.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('codeScan.clean')}</p>
        ) : null}
        {data?.truncated ? (
          <p className="text-xs text-muted-foreground">
            {t('codeScan.truncated')}
          </p>
        ) : null}
        {missing.length > 0 ? (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {missing.map((m) => (
              <li key={m.key} className="flex flex-wrap items-center gap-2 p-2">
                <div className="min-w-0 flex-1">
                  <p className="font-mono text-sm break-all">
                    {m.key}{' '}
                    <Badge variant="warning">{t('codeScan.missing')}</Badge>
                  </p>
                  <p className="text-xs break-all text-muted-foreground">
                    {m.file}:{m.line}
                  </p>
                </div>
                <Input
                  type={m.secret ? 'password' : 'text'}
                  autoComplete="off"
                  aria-label={t('codeScan.value', { key: m.key })}
                  value={values[m.key] ?? ''}
                  className="w-48 font-mono"
                  onChange={(e) => {
                    setValues((v) => ({ ...v, [m.key]: e.target.value }))
                  }}
                />
                <Button
                  type="button"
                  size="sm"
                  disabled={!values[m.key] || fix.isPending}
                  onClick={() => {
                    apply({
                      action: 'add',
                      key: m.key,
                      value: values[m.key] ?? '',
                      secret: m.secret,
                    })
                  }}
                >
                  {t('codeScan.add')}
                </Button>
              </li>
            ))}
          </ul>
        ) : null}
        {unused.length > 0 ? (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {unused.map((u) => (
              <li
                key={u.key}
                className="flex flex-wrap items-center justify-between gap-2 p-2"
              >
                <p className="font-mono text-sm break-all">
                  {u.key}{' '}
                  <Badge variant="outline">{t('codeScan.unused')}</Badge>
                </p>
                {u.kind === 'plain' || u.kind === 'secret' ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={fix.isPending}
                    onClick={() => {
                      apply({
                        action: 'remove',
                        key: u.key,
                        secret: u.kind === 'secret',
                      })
                    }}
                  >
                    {t('codeScan.remove')}
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 7c3460f83361
