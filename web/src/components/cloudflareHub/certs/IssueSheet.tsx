import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import { useDnsRecords } from '../../../queries/cloudflareDnsEditor'
import {
  useIssueOrigin,
  type CertZone,
  type InstallTarget,
  type IssuePlan,
  type KeyType,
} from '../../../queries/cloudflareCerts'
import { domainsQueryOptions } from '../../../queries/domains'
import { certErrorMessage } from './certErrors'
import {
  DEFAULT_VALIDITY,
  defaultHosts,
  installLabel,
  VALIDITY_MORE,
  VALIDITY_QUICK,
} from './certModel'

const chip = (on: boolean) =>
  cn(
    'inline-flex h-7 items-center rounded-glinr-pill px-3 text-xs font-medium transition-colors motion-reduce:transition-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
    on
      ? 'bg-foreground text-background'
      : 'bg-muted text-muted-foreground hover:text-foreground',
  )

export function IssueSheet({
  zone,
  onClose,
}: Readonly<{ zone: CertZone; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const issue = useIssueOrigin()
  const records = useDnsRecords(zone.zone_id)
  const domains = useQuery({ ...domainsQueryOptions(), retry: false })
  const proxied = (records.data?.items ?? [])
    .filter((r) => r.proxied)
    .map((r) => r.name)
  const [hostsText, setHostsText] = useState<string | null>(null)
  const [keyType, setKeyType] = useState<KeyType>('ecc')
  const [days, setDays] = useState(DEFAULT_VALIDITY)
  const [more, setMore] = useState(false)
  const [target, setTarget] = useState('')
  const [plan, setPlan] = useState<IssuePlan | null>(null)
  const [error, setError] = useState('')
  const hosts = hostsText ?? defaultHosts(zone.zone, proxied).join(', ')
  const targets: InstallTarget[] = (domains.data ?? [])
    .filter((d) => d.kind !== 'standalone' && d.service_name !== '')
    .map((d) => ({ app: d.service_name, domain: d.domain }))
  const install = targets.find((i) => installLabel(i) === target)
  const hostList = hosts
    .split(/[\s,]+/)
    .map((h) => h.trim())
    .filter(Boolean)
  const ready = hostList.length > 0 && install !== undefined
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(certErrorMessage(e, t)),
  )
  const body = (dry_run: boolean) =>
    install
      ? {
          zone_id: zone.zone_id,
          hosts: hostList,
          key_type: keyType,
          validity_days: days,
          install,
          dry_run,
        }
      : null
  const touch = () => {
    setPlan(null)
    setError('')
  }
  const preview = () => {
    const b = body(true)
    if (!b) return
    setError('')
    issue.mutate(b, {
      onSuccess: (r) => setPlan(r as IssuePlan),
      onError: (e) => setError(certErrorMessage(e, t)),
    })
  }
  const apply = () => {
    const b = body(false)
    if (!b) return
    setError('')
    void stepUp.run(async () => {
      await issue.mutateAsync(b)
      toast.add({ type: 'success', title: t('certs.issue.done') })
      onClose()
    }, plan?.step_up?.reason)
  }
  const choices = more ? [...VALIDITY_QUICK, ...VALIDITY_MORE] : VALIDITY_QUICK
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>{t('certs.issue.title')}</SheetTitle>
          <SheetDescription>{zone.zone}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <label className="grid gap-1 text-sm">
            {t('certs.issue.hosts')}
            <Input
              value={hosts}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => {
                setHostsText(e.target.value)
                touch()
              }}
            />
          </label>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm">{t('certs.issue.keyType')}</span>
            <SegmentedControl
              aria-label={t('certs.issue.keyType')}
              value={keyType}
              onValueChange={(v) => {
                setKeyType(v)
                touch()
              }}
              options={[
                { value: 'ecc', label: t('certs.keyType.ecc') },
                { value: 'rsa', label: t('certs.keyType.rsa') },
              ]}
            />
          </div>
          <div
            role="group"
            aria-label={t('certs.issue.validity')}
            className="flex flex-wrap items-center gap-1.5"
          >
            <span className="text-sm">{t('certs.issue.validity')}</span>
            {choices.map((d) => (
              <button
                key={d}
                type="button"
                aria-pressed={days === d}
                className={chip(days === d)}
                onClick={() => {
                  setDays(d)
                  touch()
                }}
              >
                {t('certs.issue.days', { count: d })}
                {d === DEFAULT_VALIDITY
                  ? ` (${t('certs.issue.recommended')})`
                  : ''}
              </button>
            ))}
            {more ? null : (
              <button
                type="button"
                className={chip(false)}
                onClick={() => setMore(true)}
              >
                {t('certs.issue.more')}
              </button>
            )}
          </div>
          <label className="grid gap-1 text-sm">
            {t('certs.issue.install')}
            <NativeSelect
              value={target}
              onChange={(e) => {
                setTarget(e.target.value)
                touch()
              }}
            >
              <option value="">{t('certs.issue.installPick')}</option>
              {targets.map((i) => (
                <option key={installLabel(i)} value={installLabel(i)}>
                  {installLabel(i)}
                </option>
              ))}
            </NativeSelect>
          </label>
          <p className="text-xs text-muted-foreground">
            {t('certs.issue.keyNote')}
          </p>
          {plan ? (
            <section className="grid gap-1 text-sm" aria-live="polite">
              <p>
                {t('certs.issue.plan', {
                  hosts: plan.plan.issue.hosts.join(', '),
                  days: plan.plan.issue.validity_days,
                  app: plan.plan.install.app,
                  domain: plan.plan.install.domain,
                })}
              </p>
              {plan.plan.install.replaces ? (
                <p className="text-tone-warning">{t('certs.issue.replaces')}</p>
              ) : null}
              {plan.critical ? <p>{t('certs.issue.critical')}</p> : null}
            </section>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={!ready || issue.isPending}
            onClick={preview}
          >
            {t('dnsEd.preview')}
          </Button>
          <Button
            type="button"
            disabled={!plan || issue.isPending}
            onClick={apply}
          >
            {t('certs.issue.apply')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: fe4f9c672a14
