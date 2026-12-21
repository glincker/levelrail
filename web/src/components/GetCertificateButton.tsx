import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  LoaderCircleGlassIcon,
  LockGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  certPreflightQueryOptions,
  certStatusQueryOptions,
  useGetCertificate,
} from '../queries/domainCert'
import type {
  CertPreflight,
  DomainCertStatus,
  PreflightItem,
} from '../queries/domainCert'
import { formatDate, formatDateTime } from '@/lib/formatDate'

const PORTS_CODE = 'ports'

function ItemIcon({ state }: { state: PreflightItem['state'] }) {
  const cls = 'mt-0.5 size-4 shrink-0'
  if (state === 'pass')
    return (
      <CircleCheckGlassIcon
        size="1.4em"
        className={`${cls} text-tone-success`}
        aria-hidden="true"
      />
    )
  if (state === 'fail')
    return (
      <CircleAlertGlassIcon
        size="1.4em"
        className={`${cls} text-tone-danger`}
        aria-hidden="true"
      />
    )
  if (state === 'warn')
    return (
      <TriangleAlertGlassIcon
        size="1.7em"
        className={`${cls} text-tone-warning`}
        aria-hidden="true"
      />
    )
  return (
    <CircleMinusGlassIcon
      size="1.4em"
      className={`${cls} text-muted-foreground`}
      aria-hidden="true"
    />
  )
}

function PreflightList({ items }: { items: PreflightItem[] }) {
  const { t } = useTranslation('https')
  return (
    <ul className="space-y-2" aria-label={t('domainCert.checking')}>
      {items.map((it) => (
        <li key={it.code} className="flex items-start gap-2 text-sm">
          <ItemIcon state={it.state} />
          <div className="min-w-0">
            <p className="font-medium">
              {t(`domainCert.item.${it.code}`, { defaultValue: it.code })}
              <span className="sr-only">
                {` (${t(`domainCert.state.${it.state}`)})`}
              </span>
            </p>
            <p className="text-xs text-muted-foreground">{it.detail}</p>
            {it.fix && it.state !== 'pass' ? (
              <p className="text-xs">{t('domainCert.next', { fix: it.fix })}</p>
            ) : null}
          </div>
        </li>
      ))}
    </ul>
  )
}

function Progress({
  status,
  onRetry,
  onClose,
}: {
  status: DomainCertStatus
  onRetry: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('https')
  if (status.state === 'issued') {
    return (
      <div className="space-y-3" role="status">
        <p className="flex items-center gap-2 text-sm font-medium">
          <CircleCheckGlassIcon className="size-5 text-tone-success" />
          {t('domainCert.progress.issuedTitle')}
        </p>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
          <dt className="text-muted-foreground">
            {t('domainCert.progress.issuer')}
          </dt>
          <dd>{status.issuer}</dd>
          <dt className="text-muted-foreground">
            {t('domainCert.progress.expires')}
          </dt>
          <dd>
            {formatDate(status.not_after)}
            {status.days_left === undefined
              ? ''
              : ` (${t('domainCert.badge.days', { count: status.days_left })})`}
          </dd>
          {status.renewal_at ? (
            <>
              <dt className="text-muted-foreground">
                {t('domainCert.progress.renews')}
              </dt>
              <dd>{formatDate(status.renewal_at)}</dd>
            </>
          ) : null}
        </dl>
        {status.staging ? (
          <Alert>
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>
              {t('domainCert.progress.stagingIssued')}
            </AlertDescription>
          </Alert>
        ) : null}
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            {t('domainCert.progress.close')}
          </Button>
        </DialogFooter>
      </div>
    )
  }
  if (status.state === 'failed') {
    return (
      <div className="space-y-3">
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertTitle>{t('domainCert.progress.failedTitle')}</AlertTitle>
          <AlertDescription>
            <p>{status.explanation}</p>
            {status.error ? (
              <p className="mt-1 text-xs break-words">
                {t('domainCert.progress.caSaid')}:{' '}
                <span className="font-mono">{status.error}</span>
              </p>
            ) : null}
            {status.next_safe_at ? (
              <p className="mt-1 text-xs">
                {t('domainCert.nextSafe', {
                  date: formatDateTime(new Date(status.next_safe_at)),
                })}
              </p>
            ) : null}
          </AlertDescription>
        </Alert>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('domainCert.progress.close')}
          </Button>
          <Button type="button" onClick={onRetry}>
            {t('domainCert.progress.tryAgain')}
          </Button>
        </DialogFooter>
      </div>
    )
  }
  return (
    <div className="space-y-2" role="status">
      <p className="flex items-center gap-2 text-sm font-medium">
        <LoaderCircleGlassIcon
          className="size-5 animate-spin motion-reduce:animate-none"
          aria-hidden="true"
        />
        {t('domainCert.progress.pendingTitle')}
      </p>
      <p className="text-sm text-muted-foreground">
        {t('domainCert.progress.pendingBody', { domain: status.domain })}
      </p>
    </div>
  )
}

function onlyPortsFailed(p: CertPreflight): boolean {
  return p.items.every((i) => i.state !== 'fail' || i.code === PORTS_CODE)
}

function Review({
  domain,
  onRequested,
}: {
  domain: string
  onRequested: () => void
}) {
  const { t } = useTranslation('https')
  const [typed, setTyped] = useState<string | null>(null)
  const [applied, setApplied] = useState('')
  const [staging, setStaging] = useState(false)
  const [ack, setAck] = useState(false)
  const pre = useQuery(certPreflightQueryOptions(domain, applied, staging))
  const get = useGetCertificate(domain)
  const data = pre.data
  const email = typed ?? data?.email ?? ''
  const portsOnly = data ? !data.ready && onlyPortsFailed(data) : false
  const canSubmit =
    !!data && (data.ready || (portsOnly && ack)) && !get.isPending
  function submit() {
    get.mutate(
      {
        email: typed?.trim() || undefined,
        staging,
        acknowledge: portsOnly && ack ? [PORTS_CODE] : undefined,
      },
      { onSuccess: onRequested },
    )
  }
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        {t('domainCert.intro', { domain })}
      </p>
      {pre.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {t('domainCert.checkFailed')} {pre.error.message}
          </AlertDescription>
        </Alert>
      ) : data ? (
        <PreflightList items={data.items} />
      ) : (
        <p className="flex items-center gap-2 text-sm" role="status">
          <LoaderCircleGlassIcon
            className="size-5 animate-spin motion-reduce:animate-none"
            aria-hidden="true"
          />
          {t('domainCert.checking')}
        </p>
      )}
      {data?.next_safe_at ? (
        <p className="text-xs">
          {t('domainCert.nextSafe', {
            date: formatDateTime(new Date(data.next_safe_at)),
          })}
        </p>
      ) : null}
      <div className="max-w-sm space-y-1.5">
        <Label htmlFor="cert-flow-email">{t('domainCert.emailLabel')}</Label>
        <Input
          id="cert-flow-email"
          type="email"
          autoComplete="email"
          value={email}
          onChange={(e) => setTyped(e.target.value)}
          onBlur={() => setApplied((typed ?? '').trim())}
        />
        <p className="text-xs text-muted-foreground">
          {t('domainCert.emailHelp')}
        </p>
      </div>
      <div className="flex items-start gap-2">
        <Checkbox
          id="cert-flow-staging"
          checked={staging}
          onCheckedChange={(v) => setStaging(v === true)}
        />
        <div className="space-y-0.5">
          <Label htmlFor="cert-flow-staging">
            {t('domainCert.stagingLabel')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t('domainCert.stagingHelp')}
          </p>
        </div>
      </div>
      {staging ? (
        <Alert>
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{t('domainCert.stagingWarning')}</AlertDescription>
        </Alert>
      ) : null}
      {portsOnly ? (
        <div className="flex items-start gap-2">
          <Checkbox
            id="cert-flow-ack"
            checked={ack}
            onCheckedChange={(v) => setAck(v === true)}
          />
          <Label htmlFor="cert-flow-ack">{t('domainCert.ackPorts')}</Label>
        </div>
      ) : null}
      <p className="text-xs text-muted-foreground">
        {t('domainCert.appliesToAll')}
      </p>
      {get.isError ? (
        <p className="text-xs text-destructive" role="alert">
          {t('domainCert.requestFailed')} {get.error.message}
        </p>
      ) : null}
      <DialogFooter>
        <Button
          type="button"
          variant="outline"
          onClick={() => {
            setApplied((typed ?? '').trim())
            void pre.refetch()
          }}
          disabled={pre.isFetching}
        >
          {t('domainCert.recheck')}
        </Button>
        <Button type="button" onClick={submit} disabled={!canSubmit}>
          {get.isPending ? t('domainCert.requesting') : t('domainCert.submit')}
        </Button>
      </DialogFooter>
    </div>
  )
}

function Flow({ domain, onClose }: { domain: string; onClose: () => void }) {
  const [requested, setRequested] = useState(false)
  const status = useQuery(certStatusQueryOptions(domain, requested))
  if (requested && status.data) {
    return (
      <Progress
        status={status.data}
        onRetry={() => setRequested(false)}
        onClose={onClose}
      />
    )
  }
  return <Review domain={domain} onRequested={() => setRequested(true)} />
}

/** GetCertificateButton is the one guided action that ends a browser warning: preflight, request, progress. */
export function GetCertificateButton({
  domain,
  variant = 'outline',
  open: controlledOpen,
  onOpenChange,
  hideTrigger = false,
}: {
  domain: string
  variant?: 'outline' | 'default' | 'ghost'
  // Controlled mode lets a menu item open the same flow without a second button.
  open?: boolean
  onOpenChange?: (open: boolean) => void
  hideTrigger?: boolean
}) {
  const { t } = useTranslation('https')
  const [localOpen, setLocalOpen] = useState(false)
  const open = controlledOpen ?? localOpen
  const setOpen = (next: boolean) => {
    if (controlledOpen === undefined) setLocalOpen(next)
    onOpenChange?.(next)
  }
  return (
    <>
      {hideTrigger ? null : (
        <Button
          type="button"
          size="sm"
          variant={variant}
          onClick={() => {
            setOpen(true)
          }}
        >
          <LockGlassIcon className="size-5" aria-hidden="true" />
          {t('domainCert.action')}
        </Button>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('domainCert.title', { domain })}</DialogTitle>
            <DialogDescription className="sr-only">
              {t('domainCert.intro', { domain })}
            </DialogDescription>
          </DialogHeader>
          {open ? (
            <Flow domain={domain} onClose={() => setOpen(false)} />
          ) : null}
        </DialogContent>
      </Dialog>
    </>
  )
}
