import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useDebouncedValue } from '@/hooks/useDebouncedValue'
import { ZoneHint } from '../AppsBaseDomainCard'
import { useDomainAutomation } from '../../queries/goLive'
import {
  useCheckPreviewDomain,
  usePreviewDomainSetup,
  usePreviewDomainStatus,
  type PreviewSetupOutcome,
} from '../../queries/previewDomain'
import { DomainConnectButton } from './DomainConnectButton'
import { ConnectProvider, PreviewCheckList } from './PreviewCheckList'
import { PreviewDomainOn } from './PreviewDomainOn'

export const PREVIEW_DOMAIN_ANCHOR = 'preview-domain'
const POLL_MS = Number(import.meta.env.VITE_PREVIEW_DOMAIN_POLL_MS ?? 10_000)

export function PreviewDomainCard() {
  const { t } = useTranslation('previewDomain')
  const status = usePreviewDomainStatus(POLL_MS)
  const isRoot = useIsRoot()
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GlobeGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {isRoot ? null : (
          <p className="text-sm text-muted-foreground">{t('readOnly')}</p>
        )}
        {status.isPending ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('loading')}
          </p>
        ) : status.isError ? (
          <div className="flex flex-wrap items-center gap-3" role="alert">
            <p className="text-sm text-tone-danger">{t('loadError')}</p>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                void status.refetch()
              }}
            >
              {t('retry')}
            </Button>
          </div>
        ) : status.data.enabled ? (
          <PreviewDomainOn status={status.data} canEdit={isRoot} />
        ) : (
          <PreviewDomainSetup canEdit={isRoot} />
        )}
      </CardContent>
    </Card>
  )
}

function planIsRecordable(out: PreviewSetupOutcome | undefined) {
  return out !== undefined && out.status !== 422 && out.status !== 502
}

function PreviewDomainSetup({ canEdit }: { canEdit: boolean }) {
  const { t } = useTranslation('previewDomain')
  const [domain, setDomain] = useState('')
  const check = useCheckPreviewDomain()
  const setup = usePreviewDomainSetup()
  const clean = domain.trim().toLowerCase()
  const deferred = useDebouncedValue(clean, 600)
  const checked = check.data?.domain === clean ? check.data : undefined
  const ready = checked?.ok === true
  const plan = setup.data
  const conflict = plan?.status === 409

  function onDomain(next: string) {
    setDomain(next)
    check.reset()
    setup.reset()
  }

  function runSetup(confirm: boolean, replace: boolean) {
    setup.mutate({ domain: clean, confirm, replace })
  }

  return (
    <div className="space-y-3">
      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <Label htmlFor="preview-domain-input">{t('domainLabel')}</Label>
          <Input
            id="preview-domain-input"
            className="max-w-xs flex-1 font-mono"
            value={domain}
            placeholder={t('domainPlaceholder')}
            disabled={!canEdit}
            onChange={(e) => {
              onDomain(e.target.value)
            }}
          />
          {ready && !plan ? (
            <Button
              type="button"
              disabled={!canEdit || setup.isPending}
              onClick={() => {
                runSetup(false, false)
              }}
            >
              {t('useZone', { zone: checked.zone ?? clean })}
            </Button>
          ) : (
            <Button
              type="button"
              disabled={!canEdit || clean === '' || check.isPending}
              onClick={() => {
                check.mutate(clean)
              }}
            >
              {check.isPending ? t('checking') : t('check')}
            </Button>
          )}
        </div>
        {clean !== '' ? <ZoneHint domain={clean} /> : null}
      </div>
      {check.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {check.error.message}
        </p>
      ) : null}
      {clean.includes('.') ? (
        <DomainConnectButton domain={deferred} kind="preview" />
      ) : null}
      {checked ? <PreviewCheckList check={checked} /> : <NoCredentialHint />}
      {plan ? (
        <SetupPlan
          plan={plan}
          conflict={conflict}
          pending={setup.isPending}
          canEdit={canEdit}
          onConfirm={() => {
            runSetup(true, false)
          }}
          onReplace={() => {
            runSetup(true, true)
          }}
          onCancel={() => {
            setup.reset()
          }}
        />
      ) : null}
      {setup.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {setup.error.message}
        </p>
      ) : null}
    </div>
  )
}

// Shown before any check when no DNS provider is connected, so the first step is clear.
function NoCredentialHint() {
  const automation = useDomainAutomation()
  if (automation.data?.dns_provider !== 'none') return null
  return <ConnectProvider />
}

function SetupPlan({
  plan,
  conflict,
  pending,
  canEdit,
  onConfirm,
  onReplace,
  onCancel,
}: {
  plan: PreviewSetupOutcome
  conflict: boolean
  pending: boolean
  canEdit: boolean
  onConfirm: () => void
  onReplace: () => void
  onCancel: () => void
}) {
  const { t } = useTranslation('previewDomain')
  const { dns } = plan.body
  const failed = !planIsRecordable(plan)
  return (
    <div className="space-y-2" aria-live="polite">
      <h4 className="text-sm font-medium">
        {conflict ? t('conflict.title') : t('dryRun.title')}
      </h4>
      {dns.record ? (
        <p className="font-mono text-sm">
          {t('dryRun.record', {
            type: dns.record.type,
            name: dns.record.name,
            value: dns.record.value,
          })}
        </p>
      ) : null}
      {conflict
        ? (dns.replaced ?? []).map((r) => (
            <p key={`${r.type}-${r.value}`} className="font-mono text-sm">
              {t('conflict.existing', {
                type: r.type,
                name: r.name,
                value: r.value,
              })}
            </p>
          ))
        : null}
      {conflict ? (
        <p className="text-sm text-muted-foreground">{t('conflict.note')}</p>
      ) : null}
      {dns.planned === 'unchanged' ? (
        <p className="text-sm text-muted-foreground">{t('dryRun.unchanged')}</p>
      ) : null}
      {failed ? (
        <p className="text-sm text-tone-danger" role="alert">
          {dns.message ?? t('dryRun.failed')}
        </p>
      ) : dns.message ? (
        <p className="text-sm text-muted-foreground">{dns.message}</p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        {conflict ? (
          <Button
            type="button"
            variant="destructive"
            disabled={!canEdit || pending}
            onClick={onReplace}
          >
            {t('conflict.replace')}
          </Button>
        ) : !failed ? (
          <Button
            type="button"
            disabled={!canEdit || pending}
            onClick={onConfirm}
          >
            {t('dryRun.confirm')}
          </Button>
        ) : null}
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('cancel')}
        </Button>
      </div>
    </div>
  )
}
