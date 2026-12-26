import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FlameGlassIcon, PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { CodeBlock } from '@/components/ui/code-block'
import { toast } from '@/components/ui/toast'
import { Badge } from '@/components/ui/badge'
import { checkSource } from '@/lib/cidr'
import type {
  DatabaseNetwork,
  DatabaseRule,
  RulesPlan,
} from '../../types/databaseAccess'
import {
  useApplyRules,
  usePreviewRules,
  useRemoveRules,
} from '../../queries/databaseAccess'

const LOCAL_SOURCE = '172.16.0.0/12'

interface DraftRule extends DatabaseRule {
  key: number
}

function RulesEditor({
  databaseName,
  rules,
  port,
  passwordRequired,
}: {
  databaseName: string
  rules: DatabaseNetwork['rules']
  port?: number
  passwordRequired?: boolean
}) {
  const { t } = useTranslation('databaseAccess')
  const preview = usePreviewRules(databaseName)
  const apply = useApplyRules(databaseName)
  const remove = useRemoveRules(databaseName)
  const [draft, setDraft] = useState<DraftRule[]>(() =>
    rules.allow
      .filter((r) => r.source !== LOCAL_SOURCE)
      .map((r, i) => ({ ...r, key: i })),
  )
  const [local, setLocal] = useState(
    rules.allow.some((r) => r.source === LOCAL_SOURCE),
  )
  const [counter, setCounter] = useState(draft.length)
  const [plan, setPlan] = useState<RulesPlan | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [clearing, setClearing] = useState(false)

  const filled = draft.filter((r) => r.source.trim() !== '')
  const input = {
    allow: filled.map((r) => ({
      source: r.source.trim(),
      description: r.description?.trim() ?? '',
    })),
    local_containers: local,
  }
  const allValid = filled.every((r) => checkSource(r.source).valid)
  const canPreview = (filled.length > 0 || local) && allValid

  function edit(key: number, patch: Partial<DatabaseRule>) {
    setPlan(null)
    setDraft((d) => d.map((r) => (r.key === key ? { ...r, ...patch } : r)))
  }

  function fail(err: Error) {
    toast.add({
      title: t('rules.failedToast'),
      description: err.message,
      type: 'error',
    })
  }

  return (
    <div className="space-y-3">
      {rules.missing && rules.missing.length > 0 ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('rules.driftMissing', { sources: rules.missing.join(', ') })}
          </AlertDescription>
        </Alert>
      ) : null}
      {rules.extra && rules.extra.length > 0 ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('rules.driftExtra', { sources: rules.extra.join(', ') })}
          </AlertDescription>
        </Alert>
      ) : null}
      {!rules.active && draft.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('rules.empty')}</p>
      ) : null}
      <div className="space-y-2">
        {draft.map((r) => (
          <div key={r.key} className="flex flex-wrap items-center gap-2">
            <Input
              aria-label={t('rules.source')}
              aria-invalid={
                r.source.trim() !== '' && !checkSource(r.source).valid
                  ? true
                  : undefined
              }
              placeholder="203.0.113.7 or 10.0.0.0/8"
              className="w-56 font-mono"
              value={r.source}
              onChange={(e) => edit(r.key, { source: e.target.value })}
            />
            {r.source.trim() !== '' && !checkSource(r.source).valid ? (
              <span role="alert" className="text-xs text-destructive">
                {t('rules.sourceInvalid')}
              </span>
            ) : checkSource(r.source).rfc1918 ? (
              <Badge variant="muted">{t('rules.sourcePrivate')}</Badge>
            ) : null}
            <Input
              aria-label={t('rules.description_')}
              placeholder={t('rules.descriptionPlaceholder')}
              className="w-64"
              value={r.description ?? ''}
              maxLength={120}
              onChange={(e) => edit(r.key, { description: e.target.value })}
            />
            <Button
              variant="ghost"
              size="sm"
              aria-label={t('rules.remove')}
              onClick={() => {
                setPlan(null)
                setDraft((d) => d.filter((x) => x.key !== r.key))
              }}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
          </div>
        ))}
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            setPlan(null)
            setDraft((d) => [...d, { key: counter, source: '' }])
            setCounter((c) => c + 1)
          }}
        >
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('rules.add')}
        </Button>
      </div>
      <label className="flex items-center gap-2 text-sm">
        <Checkbox
          checked={local}
          onCheckedChange={(v) => {
            setLocal(v === true)
            setPlan(null)
          }}
        />
        <span>{t('rules.localContainers')}</span>
      </label>
      {plan ? (
        <div className="space-y-2">
          <p className="text-xs font-medium">{t('rules.previewTitle')}</p>
          <CodeBlock code={plan.commands.join('\n')} language="bash" />
          <Alert>
            <AlertTitle>{t('rules.effect')}</AlertTitle>
            <AlertDescription>{plan.drops}</AlertDescription>
          </Alert>
          {plan.warnings.map((w) => (
            <Alert key={w} variant="destructive">
              <AlertDescription>{w}</AlertDescription>
            </Alert>
          ))}
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={confirmed}
              onCheckedChange={(v) => setConfirmed(v === true)}
            />
            <span>{t('rules.confirm')}</span>
          </label>
        </div>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          variant="outline"
          disabled={!canPreview || preview.isPending}
          onClick={() => {
            setConfirmed(false)
            preview.mutate(input, { onSuccess: setPlan, onError: fail })
          }}
        >
          {t('rules.preview')}
        </Button>
        <Button
          disabled={!plan || !confirmed || apply.isPending}
          onClick={() =>
            apply.mutate(input, {
              onSuccess: () => {
                toast.add({ title: t('rules.appliedToast'), type: 'success' })
                setPlan(null)
                setConfirmed(false)
              },
              onError: fail,
            })
          }
        >
          {t('rules.apply')}
        </Button>
        {rules.active ? (
          <Button
            variant="ghost"
            disabled={remove.isPending}
            onClick={() => setClearing(true)}
          >
            {t('rules.clear')}
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={clearing}
        onOpenChange={setClearing}
        title={t('rules.clearTitle')}
        description={
          port === undefined
            ? t('rules.clearBodyUnpublished')
            : passwordRequired === false
              ? t('rules.clearBodyNoPassword', { port })
              : t('rules.clearBody', { port })
        }
        confirmLabel={t('rules.clear')}
        tone="destructive"
        onConfirm={() => {
          setClearing(false)
          remove.mutate(undefined, {
            onSuccess: () => {
              toast.add({ title: t('rules.clearedToast'), type: 'success' })
              setDraft([])
              setLocal(false)
            },
            onError: fail,
          })
        }}
      />
    </div>
  )
}

/** AllowedSourcesCard is the security group: an inbound rule editor for the published port, applied through the host firewall. */
export function AllowedSourcesCard({
  databaseName,
  network,
}: {
  databaseName: string
  network: DatabaseNetwork
}) {
  const { t } = useTranslation('databaseAccess')
  const { rules } = network
  const noPort = !network.published

  return (
    <Card>
      <CardHeader className="space-y-1">
        <CardTitle className="flex items-center gap-1.5 text-sm">
          <FlameGlassIcon className="size-5" aria-hidden="true" />
          {t('rules.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('rules.description')}
        </p>
      </CardHeader>
      <CardContent>
        {noPort ? (
          <p className="text-sm text-muted-foreground">{t('rules.noPort')}</p>
        ) : !rules.can_restrict && !rules.active ? (
          <p className="text-sm text-muted-foreground">
            {t('rules.cannot', { reason: rules.cannot_restrict_reason ?? '' })}
          </p>
        ) : (
          <RulesEditor
            key={JSON.stringify(rules.allow)}
            databaseName={databaseName}
            rules={rules}
            port={network.published?.host_port}
            passwordRequired={network.password_required}
          />
        )}
      </CardContent>
    </Card>
  )
}
