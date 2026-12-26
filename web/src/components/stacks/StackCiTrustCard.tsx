import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { toast } from '@/components/ui/toast'
import { SkeletonLine } from '@/components/kit'
import type { CIProvider } from '../../lib/ciProviders'
import {
  stackTrustsQueryOptions,
  useAddStackTrust,
  useRemoveStackTrust,
  type StackTrust,
  type StackTrustInput,
} from '../../queries/stackTrusts'
import { CIProviderPicker } from '../CITrustForm'

const GITHUB_ISSUER = 'https://token.actions.githubusercontent.com'
const GITLAB_ISSUER = 'https://gitlab.com'
const CIRCLECI_ISSUER = 'https://oidc.circleci.com/org/'

type Access = 'plan' | 'apply'

const EMPTY = {
  repository: '',
  refPattern: 'refs/heads/main',
  environment: '',
  subject: '',
  issuer: GITLAB_ISSUER,
  orgId: '',
}

function issuerOf(provider: CIProvider, issuer?: string): string {
  return provider === 'github' ? GITHUB_ISSUER : (issuer ?? '')
}

function TrustRow({
  trust,
  onRemove,
}: Readonly<{ trust: StackTrust; onRemove: () => void }>) {
  const { t: ta } = useTranslation('stacks')
  const rows = [
    [ta('ciTrust.issuer'), issuerOf(trust.provider, trust.issuer)],
    [ta('ciTrust.repository'), trust.repository],
    [ta('ciTrust.subject'), trust.subject_pattern],
    [ta('ciTrust.ref'), trust.ref_pattern],
    [ta('ciTrust.environment'), trust.environment],
    [ta('ciTrust.verbs'), trust.verbs.join(', ')],
  ].filter(([, value]) => value)
  return (
    <li className="flex flex-wrap items-start justify-between gap-2 rounded-md border border-border p-3">
      <dl className="min-w-0 flex-1 space-y-0.5 text-xs">
        {rows.map(([label, value]) => (
          <div key={label} className="flex flex-wrap gap-x-2">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="min-w-0 font-mono break-all">{value}</dd>
          </div>
        ))}
      </dl>
      <Button type="button" variant="outline" size="sm" onClick={onRemove}>
        {ta('ciTrust.remove')}
      </Button>
    </li>
  )
}

function TextField({
  id,
  label,
  value,
  onChange,
  placeholder,
}: Readonly<{
  id: string
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
}>) {
  return (
    <div className="grid gap-1">
      <Label htmlFor={id} className="text-xs text-muted-foreground">
        {label}
      </Label>
      <Input
        id={id}
        className="font-mono"
        spellCheck={false}
        value={value}
        placeholder={placeholder}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    </div>
  )
}

function AddTrustForm({ name }: Readonly<{ name: string }>) {
  const { t: ta } = useTranslation('stacks')
  const add = useAddStackTrust(name)
  const [provider, setProvider] = useState<CIProvider>('github')
  const [access, setAccess] = useState<Access>('plan')
  const [fields, setFields] = useState(EMPTY)
  const set = (key: keyof typeof EMPTY) => (value: string) => {
    setFields((prev) => ({ ...prev, [key]: value }))
  }

  const issuer =
    provider === 'circleci'
      ? `${CIRCLECI_ISSUER}${fields.orgId.trim()}`
      : issuerOf(provider, fields.issuer.trim())
  const required = [fields.repository, fields.refPattern]
  if (provider === 'github') required.push(fields.subject)
  if (provider === 'gitlab') required.push(fields.issuer)
  if (provider === 'circleci') required.push(fields.orgId)
  const ready = required.every((v) => v.trim() !== '')
  const wildcard =
    (provider === 'github' && fields.subject.includes('*')) ||
    fields.refPattern.includes('*')

  function submit() {
    const input: StackTrustInput = {
      provider,
      repository: fields.repository.trim(),
      ref_pattern: fields.refPattern.trim(),
      environment: fields.environment.trim(),
      verbs: access === 'apply' ? ['plan', 'apply'] : ['plan'],
    }
    if (provider === 'github') input.subject_pattern = fields.subject.trim()
    if (provider === 'gitlab') input.issuer = fields.issuer.trim()
    if (provider === 'circleci') input.org_id = fields.orgId.trim()
    add.mutate(input, {
      onSuccess: (trust) => {
        setFields(EMPTY)
        toast.add({
          title: ta('ciTrust.added'),
          description: trust.warning,
          type: trust.warning ? 'warning' : 'success',
        })
      },
    })
  }

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (ready) submit()
      }}
    >
      <div className="flex flex-wrap items-center gap-2">
        <CIProviderPicker provider={provider} onChange={setProvider} />
        <SegmentedControl
          aria-label={ta('ciTrust.verbs')}
          value={access}
          onValueChange={setAccess}
          options={[
            { value: 'plan', label: ta('ciTrust.planOnly') },
            { value: 'apply', label: ta('ciTrust.planApply') },
          ]}
        />
      </div>
      <div className="grid gap-2 sm:grid-cols-2">
        {provider === 'circleci' ? (
          <TextField
            id="trust-org"
            label={ta('ciTrust.orgId')}
            value={fields.orgId}
            onChange={set('orgId')}
          />
        ) : null}
        {provider === 'gitlab' ? (
          <TextField
            id="trust-issuer"
            label={ta('ciTrust.issuer')}
            value={fields.issuer}
            onChange={set('issuer')}
          />
        ) : null}
        <TextField
          id="trust-repository"
          label={ta('ciTrust.repository')}
          value={fields.repository}
          onChange={set('repository')}
          placeholder={provider === 'circleci' ? undefined : 'owner/name'}
        />
        {provider === 'github' ? (
          <TextField
            id="trust-subject"
            label={ta('ciTrust.subject')}
            value={fields.subject}
            onChange={set('subject')}
            placeholder="repo:owner/name:environment:production"
          />
        ) : null}
        <TextField
          id="trust-ref"
          label={ta('ciTrust.ref')}
          value={fields.refPattern}
          onChange={set('refPattern')}
        />
        <TextField
          id="trust-environment"
          label={ta('ciTrust.environment')}
          value={fields.environment}
          onChange={set('environment')}
        />
      </div>
      <p className="text-xs break-all text-muted-foreground">
        {ta('ciTrust.issuer')}: <span className="font-mono">{issuer}</span>
      </p>
      {access === 'apply' ? (
        <p className="text-xs text-muted-foreground">
          {ta('ciTrust.applyRules')}
        </p>
      ) : null}
      {wildcard ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{ta('ciTrust.wildcard')}</AlertDescription>
        </Alert>
      ) : null}
      {add.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {add.error.message}
        </p>
      ) : null}
      <Button
        type="submit"
        size="sm"
        writeAction
        disabled={!ready || add.isPending}
      >
        {ta('ciTrust.add')}
      </Button>
    </form>
  )
}

// Root only on the server, so the caller renders it for root alone.
export function StackCiTrustCard({ name }: Readonly<{ name: string }>) {
  const { t: ta } = useTranslation('stacks')
  const { t: tCommon } = useTranslation('common')
  const trusts = useQuery(stackTrustsQueryOptions(name))
  const remove = useRemoveStackTrust(name)
  const [removing, setRemoving] = useState<StackTrust | null>(null)

  let list
  if (trusts.isError) {
    list = (
      <div className="space-y-2">
        <p role="alert" className="text-sm text-destructive">
          {ta('ciTrust.loadFailed', { error: trusts.error.message })}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void trusts.refetch()}
        >
          {tCommon('routeError.unreachable.retry')}
        </Button>
      </div>
    )
  } else if (!trusts.data) {
    list = <SkeletonLine />
  } else if (trusts.data.length === 0) {
    list = (
      <p className="text-sm text-muted-foreground">{ta('ciTrust.empty')}</p>
    )
  } else {
    list = (
      <ul className="space-y-2">
        {trusts.data.map((trust) => (
          <TrustRow
            key={trust.id}
            trust={trust}
            onRemove={() => {
              remove.reset()
              setRemoving(trust)
            }}
          />
        ))}
      </ul>
    )
  }

  return (
    <section
      aria-label={ta('ciTrust.title')}
      className="space-y-3 rounded-lg border border-border p-4"
    >
      <div>
        <h3 className="text-sm font-semibold">{ta('ciTrust.title')}</h3>
        <p className="text-xs text-muted-foreground">{ta('ciTrust.hint')}</p>
      </div>
      {list}
      <AddTrustForm name={name} />
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        tone="destructive"
        title={ta('ciTrust.removeTitle')}
        description={ta('ciTrust.removeBody', {
          repository: removing?.repository ?? '',
        })}
        confirmLabel={ta('ciTrust.remove')}
        pending={remove.isPending}
        error={remove.isError ? remove.error.message : null}
        onConfirm={() => {
          if (!removing) return
          remove.mutate(removing.id, {
            onSuccess: () => {
              setRemoving(null)
              toast.add({ title: ta('ciTrust.removed'), type: 'success' })
            },
          })
        }}
      />
    </section>
  )
}

// ref: 210bab143638
