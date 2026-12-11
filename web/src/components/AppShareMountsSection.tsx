import { useState, type FormEvent } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useRestartRequiredToast } from '../hooks/useRestartRequiredToast'
import {
  useAppShares,
  useCheckAppShares,
  useSetAppShares,
  type AppShareInput,
  type AppShareMount,
} from '../queries/appShares'
import { useNetworkSharesOptional } from '../queries/networkShares'

const BADGE = {
  ready: 'success',
  error: 'destructive',
  pending: 'muted',
} as const

const toInput = (m: AppShareMount): AppShareInput => ({
  name: m.name,
  share: m.share_id,
  container_path: m.container_path,
  subpath: m.subpath,
  read_only: m.read_only,
})

const EMPTY = { name: '', share: '', path: '', subpath: '' }

// Registered NFS/SMB shares mounted into this app on its own node, with
// the last mount result so an unreachable NAS is visible here.
export function AppShareMountsSection({ appName }: { appName: string }) {
  const { t } = useTranslation('appShares')
  const { data, error } = useAppShares(appName)
  const shares = useNetworkSharesOptional().data ?? []
  const save = useSetAppShares(appName)
  const check = useCheckAppShares(appName)
  const notifyRestartRequired = useRestartRequiredToast()
  const [form, setForm] = useState(EMPTY)
  const [readOnly, setReadOnly] = useState(false)
  const [force, setForce] = useState(false)

  const mounts = data?.mounts ?? []
  const failure = error ?? save.error ?? check.error

  const attach = (e: FormEvent) => {
    e.preventDefault()
    const added: AppShareInput = {
      name: form.name.trim(),
      share: form.share,
      container_path: form.path.trim(),
      subpath: form.subpath.trim() || undefined,
      read_only: readOnly,
    }
    save.mutate(
      { mounts: [...mounts.map(toInput), added], force },
      {
        onSuccess: () => {
          setForm(EMPTY)
          setReadOnly(false)
          setForce(false)
          notifyRestartRequired(appName, t('attached', { name: added.name }))
        },
      },
    )
  }

  const detach = (name: string) => {
    save.mutate(
      {
        mounts: mounts.filter((m) => m.name !== name).map(toInput),
        force: true,
      },
      {
        onSuccess: () =>
          notifyRestartRequired(appName, t('detached', { name })),
      },
    )
  }

  const field = (key: keyof typeof EMPTY, required: boolean) => (
    <div className="space-y-1">
      <Label htmlFor={`share-${key}`}>{t(`field.${key}`)}</Label>
      <Input
        id={`share-${key}`}
        required={required}
        value={form[key]}
        onChange={(e) => setForm({ ...form, [key]: e.target.value })}
      />
    </div>
  )

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>{t('title')}</CardTitle>
        {mounts.length > 0 && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={check.isPending}
            onClick={() => check.mutate()}
          >
            {check.isPending ? t('checking') : t('check')}
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('description')}</p>
        {failure && (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon size="1.7em" />
            <AlertDescription>{failure.message}</AlertDescription>
          </Alert>
        )}
        {mounts.length > 0 && (
          <ul className="divide-y divide-border">
            {mounts.map((m) => (
              <li key={m.name} className="flex items-start gap-3 py-2">
                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="font-medium">{m.name}</span>
                    <Badge variant={BADGE[m.status]}>
                      {t(`status.${m.status}`)}
                    </Badge>
                    {m.read_only && (
                      <Badge variant="outline">{t('readOnly')}</Badge>
                    )}
                  </div>
                  <p className="font-mono text-xs break-all text-muted-foreground">
                    {m.share}
                    {m.subpath ? `/${m.subpath}` : ''} &rarr; {m.container_path}
                  </p>
                  {m.error && (
                    <p className="text-xs break-words text-destructive">
                      {m.error}
                    </p>
                  )}
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  disabled={save.isPending}
                  aria-label={t('detach', { name: m.name })}
                  onClick={() => detach(m.name)}
                >
                  <TrashGlassIcon
                    className="size-5 text-muted-foreground"
                    aria-hidden="true"
                  />
                </Button>
              </li>
            ))}
          </ul>
        )}
        {shares.length === 0 ? (
          <p className="text-sm">
            <Link to="/settings/network-shares" className="underline">
              {t('register')}
            </Link>
          </p>
        ) : (
          <form onSubmit={attach} className="space-y-3">
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              {field('name', true)}
              <div className="space-y-1">
                <Label htmlFor="share-share">{t('field.share')}</Label>
                <NativeSelect
                  id="share-share"
                  className="w-full"
                  required
                  value={form.share}
                  onChange={(e) => setForm({ ...form, share: e.target.value })}
                >
                  <option value="">{t('selectShare')}</option>
                  {shares.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name} ({s.protocol.toUpperCase()})
                    </option>
                  ))}
                </NativeSelect>
              </div>
              {field('path', true)}
              {field('subpath', false)}
            </div>
            <div className="flex flex-wrap items-center gap-4">
              <Label className="flex items-center gap-2">
                <Checkbox checked={readOnly} onCheckedChange={setReadOnly} />
                {t('readOnly')}
              </Label>
              <Label className="flex items-center gap-2">
                <Checkbox checked={force} onCheckedChange={setForce} />
                {t('force')}
              </Label>
              <Button type="submit" size="sm" disabled={save.isPending}>
                {t('attach')}
              </Button>
            </div>
          </form>
        )}
      </CardContent>
    </Card>
  )
}

// ref: f51448206af4
