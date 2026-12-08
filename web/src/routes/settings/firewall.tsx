import { createFileRoute } from '@tanstack/react-router'
import { type FormEvent, useState } from 'react'
import {
  BanGlassIcon,
  CircleCheckGlassIcon,
  EllipsisGlassIcon,
  PlusGlassIcon,
  ShieldGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  firewallRuleListQueryOptions,
  useCreateFirewallRule,
  useDeleteFirewallRule,
  useFirewallRules,
} from '../../queries/firewallRules'
import {
  systemDoctorQueryOptions,
  useSystemDoctor,
} from '../../queries/systemDoctor'
import type {
  FirewallRule,
  FirewallRuleAction,
  FirewallRuleProtocol,
} from '../../types/firewallRule'
import { DoctorCheckRow } from '@/components/DoctorCheckRow'
import { HostFirewallCard } from '@/components/HostFirewallCard'
import { ExposureCard } from '@/components/exposure/ExposureCard'
import { DataListRow } from '@/components/ui/data-list-row'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { InfoTip } from '@/components/ui/info-tip'
import { SectionCard } from '@/components/ui/section-card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { toast } from '@/components/ui/toast'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import { ApiErrorAlert } from '../../components/ApiErrorAlert'
import { formatDateTime } from '@/lib/formatDate'

// Settings-level, not tied to one app: a firewall rule is host-wide, the
// same "account/platform scope, not routes/apps/" reasoning
// registry-credentials.tsx's own doc comment gives for its resource.
export const Route = createFileRoute('/settings/firewall')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(firewallRuleListQueryOptions()),
      queryClient.ensureQueryData(systemDoctorQueryOptions()),
    ]),
  component: FirewallPage,
  pendingComponent: FirewallPending,
})

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

function FirewallPage() {
  const { t } = useTranslation('settings')
  const { data: rules } = useFirewallRules()
  const { data: doctor } = useSystemDoctor()
  const firewallCheck = doctor.checks.find((c) => c.code === 'firewall')

  return (
    <PageTemplate
      icon={<ShieldGlassIcon size="1.4em" />}
      title={t('firewallPage.title')}
      description={t('firewallPage.description')}
      actions={<AddFirewallRuleDialog />}
    >
      <HostFirewallCard />
      <ExposureCard />

      {firewallCheck ? (
        <SectionCard
          icon={<ShieldGlassIcon className="size-5" />}
          title={t('firewallRules.liveStatus')}
          help={
            <InfoTip label={t('firewallRules.liveStatus')}>
              {t('firewallRules.liveStatusNote')}
            </InfoTip>
          }
        >
          <DoctorCheckRow check={firewallCheck} />
        </SectionCard>
      ) : null}

      {rules.length === 0 ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<ShieldGlassIcon className="size-6" />}
          title={t('firewallRules.emptyTitle')}
          description={t('firewallRules.emptyBody')}
          action={<AddFirewallRuleDialog />}
        />
      ) : (
        <SectionCard
          icon={<ShieldGlassIcon className="size-5" />}
          title={t('firewallRules.rulesTitle')}
          description={t('firewallRules.rulesCount', { count: rules.length })}
        >
          <ul aria-label={t('a11y.tables.firewallRules', { ns: 'common' })}>
            {rules.map((rule) => (
              <FirewallRuleRow key={rule.id} rule={rule} />
            ))}
          </ul>
        </SectionCard>
      )}
    </PageTemplate>
  )
}

function FirewallRuleRow({ rule }: { rule: FirewallRule }) {
  const { t } = useTranslation('settings')
  const [removeOpen, setRemoveOpen] = useState(false)
  const target = `${rule.port}/${rule.protocol.toUpperCase()}`
  const subtitle = [
    rule.source_cidr || t('firewallRules.anywhere'),
    rule.label,
    formatDate(rule.created_at),
  ]
    .filter(Boolean)
    .join(' · ')
  return (
    <>
      <DataListRow
        leading={
          rule.action === 'deny' ? (
            <BanGlassIcon className="size-5 text-tone-danger" />
          ) : (
            <CircleCheckGlassIcon className="size-5 text-tone-success" />
          )
        }
        title={<span className="font-mono">{target}</span>}
        subtitle={subtitle}
        status={<ActionBadge action={rule.action} />}
        menu={
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('firewallRules.rowActions', { target })}
                />
              }
            >
              <EllipsisGlassIcon size="1.4em" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem
                className="text-destructive"
                onClick={() => {
                  setRemoveOpen(true)
                }}
              >
                <TrashGlassIcon size="1.4em" aria-hidden="true" />
                {t('firewallRules.remove')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />
      <DeleteFirewallRuleDialog
        rule={rule}
        open={removeOpen}
        onOpenChange={setRemoveOpen}
      />
    </>
  )
}

function ActionBadge({ action }: { action: FirewallRuleAction }) {
  const { t } = useTranslation('settings')
  return (
    <Badge variant={action === 'deny' ? 'destructive' : 'success'}>
      {action === 'deny' ? t('firewallRules.deny') : t('firewallRules.allow')}
    </Badge>
  )
}

function FirewallPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="firewall" />
      <TableSkeleton columnCount={7} />
    </div>
  )
}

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
  const { t } = useTranslation('settings')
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
          ? t('firewallRules.closeBody')
          : t('firewallRules.restrictBody')}
      </AlertDescription>
    </Alert>
  )
}

function AddFirewallRuleDialog() {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  const [port, setPort] = useState('')
  const [protocol, setProtocol] = useState<FirewallRuleProtocol>('tcp')
  const [sourceCIDR, setSourceCIDR] = useState('')
  const [action, setAction] = useState<FirewallRuleAction>('allow')
  const [label, setLabel] = useState('')
  const createRule = useCreateFirewallRule()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setPort('')
      setProtocol('tcp')
      setSourceCIDR('')
      setAction('allow')
      setLabel('')
      createRule.reset()
    }
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const portNum = Number(port)
    createRule.mutate(
      {
        port: portNum,
        protocol,
        source_cidr: sourceCIDR.trim() || undefined,
        action,
        label: label.trim() || undefined,
      },
      {
        onSuccess: () => {
          toast.add({
            title: t('firewallRules.createdToast', { port: portNum }),
            type: 'success',
          })
          handleOpenChange(false)
        },
      },
    )
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger render={<Button />}>
        <PlusGlassIcon size="1.4em" aria-hidden="true" />
        {t('firewallRules.addRule')}
      </DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <form onSubmit={handleSubmit} className="space-y-3">
          <DialogHeader>
            <DialogTitle>{t('firewallRules.addTitle')}</DialogTitle>
            <DialogDescription>{t('firewallRules.addBody')}</DialogDescription>
          </DialogHeader>

          <Field>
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
              }}
              placeholder="8443"
            />
          </Field>

          <div className="grid grid-cols-2 gap-3">
            <Field>
              <FieldLabel htmlFor="fw-protocol">
                {t('firewallRules.cols.protocol')}
              </FieldLabel>
              <Select
                value={protocol}
                onValueChange={(value) => {
                  setProtocol((value as FirewallRuleProtocol) ?? 'tcp')
                }}
              >
                <SelectTrigger id="fw-protocol" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="tcp">TCP</SelectItem>
                  <SelectItem value="udp">UDP</SelectItem>
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel htmlFor="fw-action">
                {t('firewallRules.cols.action')}
              </FieldLabel>
              <Select
                value={action}
                onValueChange={(value) => {
                  setAction((value as FirewallRuleAction) ?? 'allow')
                }}
              >
                <SelectTrigger id="fw-action" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="allow">
                    {t('firewallRules.allow')}
                  </SelectItem>
                  <SelectItem value="deny">
                    {t('firewallRules.deny')}
                  </SelectItem>
                </SelectContent>
              </Select>
            </Field>
          </div>

          <Field>
            <FieldLabel htmlFor="fw-source-cidr">
              {t('firewallRules.sourceCidr')}
            </FieldLabel>
            <Input
              id="fw-source-cidr"
              value={sourceCIDR}
              onChange={(e) => {
                setSourceCIDR(e.target.value)
              }}
              placeholder={t('firewallRules.sourceCidrPlaceholder')}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="fw-label">
              {t('firewallRules.labelOptional')}
            </FieldLabel>
            <Input
              id="fw-label"
              value={label}
              onChange={(e) => {
                setLabel(e.target.value)
              }}
              placeholder={t('firewallRules.labelPlaceholder')}
            />
          </Field>

          <CloseWarning action={action} sourceCIDR={sourceCIDR} />

          {createRule.isError ? (
            <ApiErrorAlert error={createRule.error} />
          ) : null}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('firewallRules.cancel')}
            </Button>
            <Button
              type="submit"
              variant={action === 'deny' ? 'destructive' : 'default'}
              disabled={createRule.isPending || port.trim() === ''}
            >
              {createRule.isPending
                ? t('firewallRules.adding')
                : action === 'deny'
                  ? t('firewallRules.addDeny')
                  : t('firewallRules.addRule')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function DeleteFirewallRuleDialog({
  rule,
  open,
  onOpenChange,
}: {
  rule: FirewallRule
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('settings')
  const setOpen = onOpenChange
  const deleteRule = useDeleteFirewallRule()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteRule.reset()
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <TriangleAlertGlassIcon
              className="size-6 text-destructive"
              aria-hidden="true"
            />
            {t('firewallRules.removeTitle')}
          </DialogTitle>
          <DialogDescription>
            {rule.action === 'allow'
              ? t('firewallRules.removeAllowBody', {
                  port: rule.port,
                  protocol: rule.protocol,
                })
              : t('firewallRules.removeDenyBody', {
                  port: rule.port,
                  protocol: rule.protocol,
                })}
          </DialogDescription>
        </DialogHeader>
        {deleteRule.isError ? <ApiErrorAlert error={deleteRule.error} /> : null}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('firewallRules.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={deleteRule.isPending}
            onClick={() => {
              deleteRule.mutate(rule.id, {
                onSuccess: () => {
                  toast.add({
                    title: t('firewallRules.removedToast'),
                    type: 'success',
                  })
                  setOpen(false)
                },
              })
            }}
          >
            {deleteRule.isPending
              ? t('firewallRules.removing')
              : t('firewallRules.remove')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
