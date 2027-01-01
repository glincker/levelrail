import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { RelativeTime } from '@/components/kit'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { copyText } from '@/lib/clipboard'
import { LoadError } from './LoadError'
import {
  type DomainApiKey,
  useCreateDomainApiKey,
  useDomainApiKeys,
  useDomainApiKeyUsage,
  useRevokeDomainApiKey,
  useRotateDomainApiKey,
} from '../queries/domainApiKeys'

const EMPTY = { name: '', rpm: '', quota: '', days: '' }
const DAY_MS = 86_400_000
const NUMERIC = ['rpm', 'quota', 'days'] as const

// Empty means the default; anything else has to be a positive whole number.
function invalidNumber(value: string): boolean {
  const v = value.trim()
  return v !== '' && !(/^\d+$/.test(v) && Number(v) > 0)
}

function Usage({
  appName,
  domain,
  id,
}: {
  appName: string
  domain: string
  id: string
}) {
  const { t } = useTranslation('domainApiKeys')
  const usage = useDomainApiKeyUsage(appName, domain, id)
  if (usage.error) {
    return <p className="text-destructive">{usage.error.message}</p>
  }
  if (!usage.data) {
    return <Skeleton className="h-4 w-40" />
  }
  if (usage.data.length === 0) {
    return <p className="text-muted-foreground">{t('noUsage')}</p>
  }
  return (
    <ul className="text-muted-foreground">
      {usage.data.map((d) => (
        <li key={d.day}>
          {t('usageDay', {
            day: d.day,
            allowed: d.allowed,
            limited: d.limited,
          })}
        </li>
      ))}
    </ul>
  )
}

export function DomainApiKeyList({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { t } = useTranslation('domainApiKeys')
  const tDynamic = useUntypedNamespaceT('domainApiKeys')
  const keys = useDomainApiKeys(appName, domain)
  const create = useCreateDomainApiKey(appName, domain)
  const rotate = useRotateDomainApiKey(appName, domain)
  const revoke = useRevokeDomainApiKey(appName, domain)
  const [form, setForm] = useState(EMPTY)
  const [checked, setChecked] = useState(false)
  const [revealed, setRevealed] = useState<string | null>(null)
  const [usageOf, setUsageOf] = useState<string | null>(null)
  const [confirm, setConfirm] = useState<{
    action: 'rotate' | 'revoke'
    key: DomainApiKey
  } | null>(null)
  const action = confirm?.action === 'rotate' ? rotate : revoke

  function submit(e: React.FormEvent) {
    e.preventDefault()
    setChecked(true)
    if (NUMERIC.some((n) => invalidNumber(form[n]))) return
    const days = Number(form.days)
    create.mutate(
      {
        name: form.name.trim(),
        rpm: Number(form.rpm) || undefined,
        daily_quota: Number(form.quota) || undefined,
        expires_at:
          days > 0
            ? new Date(Date.now() + days * DAY_MS).toISOString()
            : undefined,
      },
      {
        onSuccess: (res) => {
          setForm(EMPTY)
          setChecked(false)
          setRevealed(res.api_key)
          create.reset()
        },
      },
    )
  }

  function runConfirmed() {
    if (!confirm) return
    if (confirm.action === 'revoke') {
      revoke.mutate(confirm.key.id, { onSuccess: () => setConfirm(null) })
      return
    }
    rotate.mutate(confirm.key.id, {
      onSuccess: (res) => {
        setConfirm(null)
        setRevealed(res.api_key)
        rotate.reset()
      },
    })
  }

  const field = (name: keyof typeof EMPTY, label: string, numeric = true) => {
    const id = `api-key-${name}-${domain}`
    const invalid = checked && numeric && invalidNumber(form[name])
    return (
      <Field>
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <Input
          id={id}
          autoComplete="off"
          inputMode={numeric ? 'numeric' : undefined}
          aria-invalid={invalid || undefined}
          aria-describedby={invalid ? `${id}-error` : undefined}
          value={form[name]}
          onChange={(e) => setForm({ ...form, [name]: e.target.value })}
          disabled={create.isPending}
        />
        {invalid ? (
          <p
            id={`${id}-error`}
            role="alert"
            className="text-xs text-destructive"
          >
            {t('notPositive')}
          </p>
        ) : null}
      </Field>
    )
  }

  return (
    <div className="space-y-3 border-t border-border pt-3">
      {keys.error ? (
        <LoadError error={keys.error} onRetry={() => void keys.refetch()} />
      ) : null}
      {keys.isPending ? (
        <p className="text-xs text-muted-foreground">{t('loading')}</p>
      ) : null}
      {keys.data?.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('empty')}</p>
      ) : null}
      <ul className="divide-y divide-border">
        {keys.data?.map((k) => (
          <li key={k.id} className="space-y-1 py-2 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium">{k.name}</span>
              <code className="font-mono text-muted-foreground">
                {k.key_prefix}
              </code>
              <Badge variant={k.status === 'active' ? 'success' : 'muted'}>
                {tDynamic(`state.${k.status}`)}
              </Badge>
              <span className="text-muted-foreground">
                {k.last_used_at ? (
                  <RelativeTime at={k.last_used_at} />
                ) : (
                  t('neverUsed')
                )}
              </span>
              <span className="ml-auto flex gap-1">
                <Button
                  type="button"
                  size="xs"
                  variant="ghost"
                  aria-expanded={usageOf === k.id}
                  onClick={() => setUsageOf(usageOf === k.id ? null : k.id)}
                >
                  {t('usage')}
                </Button>
                {k.status === 'active' ? (
                  <Button
                    type="button"
                    size="xs"
                    variant="ghost"
                    onClick={() => setConfirm({ action: 'rotate', key: k })}
                  >
                    {t('rotate')}
                  </Button>
                ) : null}
                {k.status === 'revoked' ? null : (
                  <Button
                    type="button"
                    size="xs"
                    variant="ghost"
                    onClick={() => setConfirm({ action: 'revoke', key: k })}
                  >
                    {t('revoke')}
                  </Button>
                )}
              </span>
            </div>
            {usageOf === k.id ? (
              <Usage appName={appName} domain={domain} id={k.id} />
            ) : null}
          </li>
        ))}
      </ul>
      <form onSubmit={submit} className="space-y-2">
        <div className="grid gap-2 sm:grid-cols-2">
          {field('name', t('name'), false)}
          {field('rpm', t('rpm'))}
          {field('quota', t('quota'))}
          {field('days', t('days'))}
        </div>
        {create.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{create.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={create.isPending || form.name.trim() === ''}
        >
          {t('create')}
        </Button>
      </form>
      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={(next) => {
          if (!next) {
            setConfirm(null)
            rotate.reset()
            revoke.reset()
          }
        }}
        title={
          confirm?.action === 'rotate'
            ? t('rotateTitle', { name: confirm.key.name })
            : t('revokeTitle', { name: confirm?.key.name ?? '' })
        }
        description={
          confirm?.action === 'rotate' ? t('rotateBody') : t('revokeBody')
        }
        confirmLabel={confirm?.action === 'rotate' ? t('rotate') : t('revoke')}
        tone="destructive"
        pending={action.isPending}
        error={action.error?.message}
        onConfirm={runConfirmed}
      />
      {revealed ? (
        <ModalShell
          open
          onOpenChange={(next) => {
            if (!next) setRevealed(null)
          }}
          size="md"
          keepOpenOnOutsidePress
          title={t('revealTitle')}
          subtitle={t('revealBody')}
        >
          <div className="flex items-center gap-2 rounded-md border border-border bg-muted p-2">
            <code className="min-w-0 flex-1 break-all font-mono text-xs">
              {revealed}
            </code>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                void copyText(revealed, undefined, { title: t('copied') })
              }}
            >
              <CopyGlassIcon size="1.4em" aria-hidden="true" />
              {t('copy')}
            </Button>
          </div>
        </ModalShell>
      ) : null}
    </div>
  )
}
