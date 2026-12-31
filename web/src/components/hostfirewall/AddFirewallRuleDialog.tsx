import { type FormEvent, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { cidrProblem } from '../../lib/formChecks'
import { Input } from '@/components/ui/input'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useExposure } from '../../queries/exposure'
import {
  firewallRuleListQueryOptions,
  useCreateFirewallRule,
} from '../../queries/firewallRules'
import { useHostFirewall } from '../../queries/hostFirewall'
import type {
  FirewallRuleAction,
  FirewallRuleProtocol,
} from '../../types/firewallRule'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { BrandIcon } from '../BrandIcon'
import { publishedRows } from './firewallState'
import { isKeptPort, ruleOutcome } from './ruleOutcome'
import { isDatabasePort, PRIVATE_RANGES, rulePresets } from './rulePresets'

type Who = 'anyone' | 'private' | 'custom'

const SSH_PORT = 22

// A deny rule, or an allow rule scoped to one source CIDR, always risks
// closing a port something still needs: the warning below is shown
// unconditionally while that shape is selected, not only once the
// server has already refused an unsafe one (safetyCheck below), so the
// warning is available before, not just after, a mistake.
function CloseWarning({
  action,
  sourceCIDR,
}: {
  action: FirewallRuleAction
  sourceCIDR: string
}) {
  const { t } = useTranslation(['settings', 'firewallSsh'])
  if (action !== 'deny' && sourceCIDR.trim() === '') {
    return null
  }
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon
        className="text-tone-warning"
        size="1.7em"
        aria-hidden="true"
      />
      <AlertTitle>
        {action === 'deny'
          ? t('firewallRules.closeTitle')
          : t('firewallRules.restrictTitle')}
      </AlertTitle>
      <AlertDescription>
        {action === 'deny'
          ? t('firewallSsh:closeBody')
          : t('firewallSsh:restrictBody')}
      </AlertDescription>
    </Alert>
  )
}

export function AddFirewallRuleDialog() {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger render={<Button />}>
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('firewallRules.addRule')}
        </DialogTrigger>
      }
      focusBody
    >
      {open ? <AddRuleForm onClose={() => setOpen(false)} /> : null}
    </ModalShell>
  )
}

// Mounted only while open, so every opening starts from a clean form.
function AddRuleForm({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation(['settings', 'firewallSsh', 'formChecks'])
  const exposure = useExposure(false)
  const host = useHostFirewall()
  const saved = useQuery(firewallRuleListQueryOptions())
  const createRule = useCreateFirewallRule()
  const [port, setPort] = useState('')
  const [protocol, setProtocol] = useState<FirewallRuleProtocol>('tcp')
  const [whoChoice, setWhoChoice] = useState<Who | null>(null)
  const [range, setRange] = useState<string>(PRIVATE_RANGES[0])
  const [custom, setCustom] = useState('')
  const [action, setAction] = useState<FirewallRuleAction>('allow')
  const [label, setLabel] = useState('')
  const [labelTyped, setLabelTyped] = useState(false)

  const presets = rulePresets(publishedRows(exposure.data, host.data))
  const portNum = Number(port)
  const selected = presets.find(
    (p) => p.port === portNum && p.protocol === protocol,
  )
  // A database is never opened to everyone unless the operator picks that.
  const who: Who =
    whoChoice ??
    (action === 'allow' && isDatabasePort(portNum, presets)
      ? 'private'
      : 'anyone')
  const sourceCIDR =
    who === 'anyone' ? '' : who === 'private' ? range : custom.trim()
  const cidrIssue = who === 'custom' ? cidrProblem(custom) : null
  const incomplete =
    port.trim() === '' ||
    (who === 'custom' && !sourceCIDR) ||
    cidrIssue !== null
  const narrows = action === 'deny' || sourceCIDR !== ''
  const kept = isKeptPort(host.data, portNum, protocol)
  // The server does not guard SSH, so the operator has to own that risk.
  const risksSSH =
    protocol === 'tcp' && narrows && (portNum === SSH_PORT || kept)
  const outcome = incomplete
    ? null
    : ruleOutcome(
        { port: portNum, protocol, action, sourceCIDR },
        host.data,
        saved.data,
      )
  // Keyed to the rule's shape, so editing the rule asks again.
  const ruleKey = `${action}|${sourceCIDR}`
  const [confirmedKey, setConfirmedKey] = useState<string | null>(null)
  const confirmed = confirmedKey === ruleKey
  const blocked = incomplete || (risksSSH && !confirmed)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (blocked) return
    createRule.mutate(
      {
        port: portNum,
        protocol,
        source_cidr: sourceCIDR || undefined,
        action,
        label: label.trim() || undefined,
      },
      {
        onSuccess: () => {
          toast.add({
            title: t('firewallRules.createdToast', { port: portNum }),
            type: 'success',
          })
          onClose()
        },
      },
    )
  }

  const summary = incomplete
    ? t('firewallRules.summaryPick')
    : t(
        action === 'deny'
          ? 'firewallRules.summaryDeny'
          : 'firewallRules.summaryAllow',
        {
          protocol: protocol.toUpperCase(),
          port: portNum,
          source: sourceCIDR || t('firewallRules.sourceAnyone'),
        },
      )

  return (
    <form onSubmit={handleSubmit} className="space-y-3">
      <ModalHeader>
        <DialogTitle>{t('firewallRules.addTitle')}</DialogTitle>
        <DialogDescription>{t('firewallRules.addBody')}</DialogDescription>
      </ModalHeader>

      <div
        role="group"
        aria-label={t('firewallRules.presets')}
        className="flex flex-wrap gap-1.5"
      >
        {presets.map((p) => (
          <Button
            key={p.key}
            type="button"
            size="sm"
            variant="outline"
            aria-pressed={selected?.key === p.key}
            className={cn(
              'max-w-full',
              selected?.key === p.key && 'bg-state-selected',
            )}
            onClick={() => {
              setPort(String(p.port))
              setProtocol(p.protocol)
              setWhoChoice(null)
              if (!labelTyped) setLabel(p.name)
            }}
          >
            {p.logo ? <BrandIcon name={p.logo} className="size-4" /> : null}
            <span className="wrap-anywhere">{p.name}</span>
            <span className="font-mono text-muted-foreground">{p.port}</span>
          </Button>
        ))}
      </div>

      <div className="flex flex-wrap items-end gap-3">
        <Field className="min-w-32 flex-1">
          <FieldLabel htmlFor="fw-port">
            {t('firewallRules.cols.port')}
          </FieldLabel>
          <Input
            id="fw-port"
            type="number"
            min={1}
            max={65535}
            value={port}
            onChange={(e) => {
              setPort(e.target.value)
              // A preset's name would mislabel a port typed by hand.
              if (!labelTyped) setLabel('')
            }}
          />
        </Field>
        <SegmentedControl<FirewallRuleProtocol>
          aria-label={t('firewallRules.cols.protocol')}
          value={protocol}
          onValueChange={setProtocol}
          options={[
            { value: 'tcp', label: 'TCP' },
            { value: 'udp', label: 'UDP' },
          ]}
        />
        <SegmentedControl<FirewallRuleAction>
          aria-label={t('firewallRules.cols.action')}
          value={action}
          onValueChange={setAction}
          options={[
            { value: 'allow', label: t('firewallRules.allow') },
            { value: 'deny', label: t('firewallRules.deny') },
          ]}
        />
      </div>

      <div className="space-y-2">
        <p className="text-sm font-medium">{t('firewallRules.who')}</p>
        <SegmentedControl<Who>
          aria-label={t('firewallRules.who')}
          value={who}
          onValueChange={setWhoChoice}
          className="w-full"
          options={[
            { value: 'anyone', label: t('firewallRules.whoAnyone') },
            { value: 'private', label: t('firewallRules.whoPrivate') },
            { value: 'custom', label: t('firewallRules.whoCustom') },
          ]}
        />
        {who === 'private' ? (
          <SegmentedControl<string>
            aria-label={t('firewallRules.range')}
            value={range}
            onValueChange={setRange}
            className="w-full font-mono"
            options={PRIVATE_RANGES.map((r) => ({ value: r, label: r }))}
          />
        ) : null}
        {who === 'custom' ? (
          <Field>
            <FieldLabel htmlFor="fw-source-cidr">
              {t('firewallRules.cidr')}
            </FieldLabel>
            <Input
              id="fw-source-cidr"
              value={custom}
              onChange={(e) => {
                setCustom(e.target.value)
              }}
              placeholder="203.0.113.0/24"
              aria-invalid={cidrIssue !== null}
            />
            {cidrIssue ? (
              <FieldError>{t(`formChecks:${cidrIssue}`)}</FieldError>
            ) : null}
          </Field>
        ) : null}
      </div>

      <Field>
        <FieldLabel htmlFor="fw-label">
          {t('firewallRules.labelOptional')}
        </FieldLabel>
        <Input
          id="fw-label"
          value={label}
          onChange={(e) => {
            setLabel(e.target.value)
            setLabelTyped(true)
          }}
          placeholder={t('firewallRules.labelPlaceholder')}
        />
      </Field>

      <p role="status" className="text-sm font-medium">
        {summary}
      </p>
      {outcome ? (
        <p className="text-xs text-muted-foreground">
          {t(`firewallSsh:outcome.${outcome.key}`, {
            port: portNum,
            sources: outcome.key === 'only' ? outcome.sources : '',
          })}
        </p>
      ) : null}
      {kept && narrows ? (
        <p role="alert" className="text-sm text-tone-warning">
          {t('firewallSsh:kept', { port: portNum })}
        </p>
      ) : null}
      {selected?.published ? (
        <p className="text-xs text-muted-foreground">
          {t('firewallRules.dockerNote')}
        </p>
      ) : null}

      <CloseWarning action={action} sourceCIDR={sourceCIDR} />

      {risksSSH ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            required
            className="mt-0.5"
            checked={confirmed}
            onCheckedChange={(v) => setConfirmedKey(v ? ruleKey : null)}
          />
          <span>
            {t(
              portNum === SSH_PORT
                ? 'firewallSsh:confirm'
                : 'firewallSsh:confirmKept',
              { port: portNum },
            )}
          </span>
        </label>
      ) : null}

      {createRule.isError ? <ApiErrorAlert error={createRule.error} /> : null}

      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('firewallRules.cancel')}
        </Button>
        <Button
          type="submit"
          variant={action === 'deny' ? 'destructive' : 'default'}
          disabled={createRule.isPending || blocked}
        >
          {createRule.isPending
            ? t('firewallRules.adding')
            : action === 'deny'
              ? t('firewallRules.addDeny')
              : t('firewallRules.addRule')}
        </Button>
      </ModalFooter>
    </form>
  )
}
