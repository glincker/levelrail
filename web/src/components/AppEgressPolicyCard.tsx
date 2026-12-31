import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleQuestionMarkGlassIcon,
  LockGlassIcon,
  LockOpenGlassIcon,
  PlusGlassIcon,
  TriangleAlertGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { HelpLink } from '@/components/HelpLink'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Field, FieldError, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import type { VariantProps } from 'class-variance-authority'
import type { ConditionStatus } from '../types/deploy'
import {
  useAppEgressPolicy,
  useClearAppEgressPolicy,
  useSetAppEgressPolicy,
  type EgressAllowRule,
} from '../queries/appEgress'
import { useDeployStatus } from '../queries/deploys'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import {
  addedEgressRules,
  egressRuleKey,
  formatEgressPorts,
  parseEgressPorts,
} from '../lib/egressRules'
import { AppEgressLogPreview } from './AppEgressLogPreview'
import { EgressProposalPanel } from './EgressProposalPanel'

// original keeps fields this form does not edit, so saving never drops them.
type RuleRow = { host: string; ports: string; original?: EgressAllowRule }

function toRuleRows(allow: EgressAllowRule[] | undefined): RuleRow[] {
  if (!allow || allow.length === 0) return [{ host: '', ports: '' }]
  return allow.map((a) => ({
    host: a.host,
    ports: formatEgressPorts(a),
    original: a,
  }))
}

// Appends rules saved elsewhere to the open form, leaving the user's edits alone.
function appendRuleRows(rows: RuleRow[], added: EgressAllowRule[]): RuleRow[] {
  const kept = rows.filter((r) => r.host.trim() !== '' || r.ports.trim() !== '')
  const typed = new Set(kept.map((r) => `${r.host.trim()}:${r.ports.trim()}`))
  const fresh = added.filter((a) => !typed.has(egressRuleKey(a)))
  return fresh.length === 0 ? rows : [...kept, ...toRuleRows(fresh)]
}

function rulesKey(rows: RuleRow[]): string {
  return rows
    .map((r) => `${r.host.trim()}:${r.ports.trim()}`)
    .filter((k) => k !== ':')
    .sort()
    .join('|')
}

// Translated status for EgressPolicyReady's own reason strings
// (internal/reconcile/application/egress.go): what an operator should
// take away, not the raw machine reason.
const STATUS_BADGE_VARIANT: Record<
  ConditionStatus,
  VariantProps<typeof badgeVariants>['variant']
> = {
  True: 'success',
  False: 'destructive',
  Unknown: 'muted',
}

const STATUS_ICON = {
  True: CircleCheckGlassIcon,
  False: CircleAlertGlassIcon,
  Unknown: CircleQuestionMarkGlassIcon,
}

function liveStatusKey(
  reason: string,
): `egress.card.status.${'enforced' | 'notEnforced' | 'nothingRunning' | 'notConfigured'}` {
  switch (reason) {
    case 'PoliciesApplied':
      return 'egress.card.status.enforced'
    case 'PolicyApplyFailed':
      return 'egress.card.status.notEnforced'
    case 'NoRunningTargets':
      return 'egress.card.status.nothingRunning'
    case 'NotConfigured':
    default:
      return 'egress.card.status.notConfigured'
  }
}

// AppEgressPolicyCard is the outbound half of the Network page
// (network.tsx), rendered below AppNetworkPanel's own inbound
// traffic-path card: GET/PUT/DELETE /api/v1/apps/{name}/egress-policy
// (internal/api/apps_egress.go), an opt-in allowlist that restricts this
// app's container to only reach the declared host:port pairs. A separate
// card, not a section folded into AppNetworkPanel, since that panel's own
// framing ("how traffic reaches this app") is inbound-only and egress is
// a genuinely different mechanism (a sidecar container, not Caddy).
//
// Unconfigured (no policy saved) means unrestricted egress, unchanged
// from today; this card never implies otherwise. Live enforcement status
// (EgressPolicyReady) is read from the same conditions query the parent
// layout route already primes (routes/apps/$name.tsx's loader), so
// rendering this needs no extra request.
export function AppEgressPolicyCard({ appName }: { appName: string }) {
  const { t } = useTranslation('network')
  const policyQuery = useAppEgressPolicy(appName)
  const { data: conditions } = useDeployStatus(appName)
  const setPolicy = useSetAppEgressPolicy(appName)
  const clearPolicy = useClearAppEgressPolicy(appName)
  const [editing, setEditing] = useState(false)
  const [rows, setRows] = useState<RuleRow[]>([{ host: '', ports: '' }])
  const [confirmClearOpen, setConfirmClearOpen] = useState(false)
  const [logOpen, setLogOpen] = useState(false)
  const [proposalOpen, setProposalOpen] = useState(false)
  // Stored rules the open form already accounts for.
  const [seen, setSeen] = useState<ReadonlySet<string>>(new Set())
  const stored = policyQuery.data?.allow
  if (editing && stored) {
    const added = addedEgressRules(seen, stored)
    if (added.length > 0) {
      setSeen(new Set([...seen, ...added.map(egressRuleKey)]))
      setRows((prev) => appendRuleRows(prev, added))
    }
  }

  const unsavedGuard = useUnsavedGuard(
    editing && rulesKey(rows) !== rulesKey(toRuleRows(stored)),
  )

  if (policyQuery.isLoading) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <LockOpenGlassIcon className="size-5" />
            {t('egress.card.title')}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <Skeleton className="h-16 w-full" />
        </CardContent>
      </Card>
    )
  }

  const policy = policyQuery.data
  const configured = policy?.mode === 'allowlist'
  const egressCondition = conditions.find((c) => c.Type === 'EgressPolicyReady')
  const pending = setPolicy.isPending || clearPolicy.isPending

  function startEditing() {
    setRows(toRuleRows(policy?.allow))
    setSeen(new Set((policy?.allow ?? []).map(egressRuleKey)))
    setEditing(true)
  }

  function cancelEditing() {
    setEditing(false)
    setPolicy.reset()
  }

  function updateRow(index: number, patch: Partial<RuleRow>) {
    setRows((prev) =>
      prev.map((r, i) => (i === index ? { ...r, ...patch } : r)),
    )
  }

  function removeRow(index: number) {
    setRows((prev) => prev.filter((_, i) => i !== index))
  }

  function addRow() {
    setRows((prev) => [...prev, { host: '', ports: '' }])
  }

  function rowError(row: RuleRow): string | undefined {
    if (row.host.trim().length === 0) return t('egress.card.hostRequired')
    if (!parseEgressPorts(row.ports)) return t('egress.rules.portsError')
    return undefined
  }

  const rowErrors = rows.map(rowError)
  const hasErrors = rowErrors.some((e) => e !== undefined) || rows.length === 0

  function handleSave() {
    if (hasErrors) return
    const allow = rows.flatMap((r) => {
      const ports = parseEgressPorts(r.ports)
      if (!ports) return []
      return [
        {
          ...r.original,
          host: r.host.trim(),
          port: ports.port,
          port_end: ports.port_end,
        },
      ]
    })
    setPolicy.mutate(
      { mode: 'allowlist', allow },
      {
        onSuccess: () => {
          setEditing(false)
          toast.add({
            title: t('egress.card.saved'),
            description: t('egress.card.savedDescription'),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: t('egress.card.saveFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleClear() {
    clearPolicy.mutate(undefined, {
      onSuccess: () => {
        setConfirmClearOpen(false)
        setEditing(false)
        toast.add({
          title: t('egress.card.removed'),
          description: t('egress.card.removedDescription', { app: appName }),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('egress.card.clearFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {configured ? (
            <LockGlassIcon className="size-5" />
          ) : (
            <LockOpenGlassIcon className="size-5" />
          )}
          {t('egress.card.title')}
          <HelpLink
            path="/deploying-apps-configure#outbound-network-egress-allowlist"
            label={t('egress.card.guide')}
          />
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Badge variant={configured ? 'default' : 'muted'}>
              {configured
                ? t('egress.card.allowlistMode')
                : t('egress.card.unrestricted')}
            </Badge>
            {configured && egressCondition ? (
              <StatusBadge
                status={egressCondition.Status}
                reason={egressCondition.Reason}
              />
            ) : null}
          </div>
          {!editing ? (
            <div className="flex items-center gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={startEditing}
              >
                {configured
                  ? t('egress.card.editRules')
                  : t('egress.card.restrict')}
              </Button>
              {configured ? (
                <ModalShell
                  open={confirmClearOpen}
                  onOpenChange={setConfirmClearOpen}
                  size="sm"
                  trigger={
                    <DialogTrigger
                      render={
                        <Button type="button" size="sm" variant="outline" />
                      }
                    >
                      {t('egress.card.clear')}
                    </DialogTrigger>
                  }
                  focusBody
                >
                  <div className="grid gap-4">
                    <ModalHeader>
                      <DialogTitle className="flex items-center gap-1.5 text-destructive">
                        <TriangleAlertGlassIcon
                          className="size-6 text-tone-warning"
                          aria-hidden="true"
                        />
                        {t('egress.card.clearTitle')}
                      </DialogTitle>
                      <DialogDescription>
                        {t('egress.card.clearDescription', { app: appName })}
                      </DialogDescription>
                    </ModalHeader>
                    <ModalFooter>
                      <Button
                        type="button"
                        variant="outline"
                        onClick={() => setConfirmClearOpen(false)}
                      >
                        {t('egress.card.cancel')}
                      </Button>
                      <Button
                        type="button"
                        variant="destructive"
                        disabled={clearPolicy.isPending}
                        onClick={handleClear}
                      >
                        {clearPolicy.isPending
                          ? t('egress.card.clearing')
                          : t('egress.card.clearAllowlist')}
                      </Button>
                    </ModalFooter>
                  </div>
                </ModalShell>
              ) : null}
            </div>
          ) : null}
        </div>

        {!editing && configured && policy?.allow && policy.allow.length > 0 ? (
          <ul className="flex flex-wrap gap-2">
            {policy.allow.map((rule) => (
              <li key={`${rule.host}:${formatEgressPorts(rule)}`}>
                <Badge variant="outline" className="font-mono">
                  {rule.host}:{formatEgressPorts(rule)}
                </Badge>
              </li>
            ))}
          </ul>
        ) : null}

        {!editing && configured && egressCondition?.Message ? (
          <p className="text-sm text-muted-foreground">
            {egressCondition.Message}
          </p>
        ) : null}

        {!editing && configured ? (
          <div className="space-y-2">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-expanded={logOpen}
              onClick={() => setLogOpen((open) => !open)}
            >
              <ChevronDownGlassIcon
                aria-hidden="true"
                className={logOpen ? 'size-4' : 'size-4 -rotate-90'}
              />
              {t('egress.log.toggle')}
            </Button>
            {logOpen ? <AppEgressLogPreview appName={appName} /> : null}
          </div>
        ) : null}

        {!editing ? (
          <div className="space-y-2">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-expanded={proposalOpen}
              onClick={() => setProposalOpen((open) => !open)}
            >
              <ChevronDownGlassIcon
                aria-hidden="true"
                className={proposalOpen ? 'size-4' : 'size-4 -rotate-90'}
              />
              {t('egress.proposal.toggle')}
            </Button>
            {proposalOpen ? <EgressProposalPanel appName={appName} /> : null}
          </div>
        ) : null}

        {editing ? (
          <div className="space-y-3">
            <FieldGroup className="gap-2">
              {rows.map((row, index) => (
                <Field key={index} orientation="responsive">
                  <div className="flex-1">
                    <Input
                      value={row.host}
                      onChange={(e) =>
                        updateRow(index, { host: e.target.value })
                      }
                      className="font-mono"
                      placeholder="api.example.com"
                      aria-label={t('egress.card.allowedHost')}
                    />
                  </div>
                  <div className="flex flex-1 items-start gap-2">
                    <Input
                      value={row.ports}
                      onChange={(e) =>
                        updateRow(index, { ports: e.target.value })
                      }
                      inputMode="numeric"
                      className="w-36 font-mono"
                      placeholder={t('egress.rules.portsPlaceholder')}
                      aria-label={t('egress.rules.portsLabel')}
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      onClick={() => removeRow(index)}
                      disabled={rows.length === 1}
                    >
                      <XGlassIcon size="1.4em" />
                      <span className="sr-only">
                        {t('egress.card.removeRule')}
                      </span>
                    </Button>
                  </div>
                  <FieldError
                    errors={
                      rowErrors[index]
                        ? [{ message: rowErrors[index] }]
                        : undefined
                    }
                  />
                </Field>
              ))}
            </FieldGroup>
            <Button type="button" variant="outline" size="sm" onClick={addRow}>
              <PlusGlassIcon size="1.4em" />
              {t('egress.card.addRule')}
            </Button>
            <p className="text-sm text-muted-foreground">
              {t('egress.card.editNote')}
            </p>
            <div className="flex items-center gap-2">
              <Button
                type="button"
                size="sm"
                disabled={pending || hasErrors}
                onClick={handleSave}
              >
                {setPolicy.isPending
                  ? t('egress.card.saving')
                  : t('egress.card.save')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={pending}
                onClick={cancelEditing}
              >
                {t('egress.card.cancel')}
              </Button>
            </div>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">
            {configured
              ? t('egress.card.configuredNote')
              : t('egress.card.openNote')}
          </p>
        )}
      </CardContent>
      {unsavedGuard}
    </Card>
  )
}

function StatusBadge({
  status,
  reason,
}: {
  status: ConditionStatus
  reason: string
}) {
  const { t } = useTranslation('network')
  const Icon = STATUS_ICON[status]
  return (
    <Badge variant={STATUS_BADGE_VARIANT[status]} className="rounded-full">
      <Icon className="size-3.5" />
      {t(liveStatusKey(reason))}
    </Badge>
  )
}
