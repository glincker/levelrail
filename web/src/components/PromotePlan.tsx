import { useTranslation } from 'react-i18next'
import { lazy, Suspense } from 'react'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { PromotePreviewResource } from '../types/promote'
import type { PromoteOptions } from '../lib/promoteOptions'
import { PromoteSoakNotice } from './PromoteSoakNotice'
import { PromoteSbomLink } from './PromoteSbomLink'
import { PromoteVulnNotice } from './PromoteVulnNotice'

const SbomDiffCard = lazy(() => import('./deploy/SbomDiffCard'))

export function PromotePlan({
  preview,
  options,
  onChange,
}: {
  preview: PromotePreviewResource
  options: PromoteOptions
  onChange: (next: PromoteOptions) => void
}) {
  const { t } = useTranslation('deploys')
  const d = preview.diff
  const config = [d?.replicas, d?.resources, d?.health].filter(
    (f): f is NonNullable<typeof f> => f !== undefined,
  )
  const envKeys = (d?.env_added.length ?? 0) + (d?.env_removed.length ?? 0)
  return (
    <div className="space-y-3">
      {config.length > 0 ? (
        <ul className="space-y-1 text-xs">
          {config.map((f) => (
            <li key={f.field} className="font-mono">
              <span className="text-muted-foreground">{f.field}: </span>
              {f.from} <span aria-hidden="true">&rarr;</span> {f.to}
            </li>
          ))}
        </ul>
      ) : null}
      {d ? (
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            {t('promotePlan.untouched', { list: d.untouched.join(', ') })}
          </p>
        </div>
      ) : null}
      {envKeys > 0 ? (
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={options.includeEnv}
            onCheckedChange={(checked) => {
              onChange({ ...options, includeEnv: checked })
            }}
          />
          {t('promotePlan.applyEnv', { count: envKeys })}
        </label>
      ) : null}
      {(preview.blockers?.length ?? 0) > 0 ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="size-6 text-tone-warning" />
          <AlertDescription className="space-y-2">
            {preview.blockers?.map((b) => (
              <p key={b}>{b}</p>
            ))}
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={options.force}
                onCheckedChange={(checked) => {
                  onChange({ ...options, force: checked })
                }}
              />
              {t('promotePlan.anyway')}
            </label>
          </AlertDescription>
        </Alert>
      ) : null}
      {preview.vulnerabilities ? (
        <PromoteVulnNotice vuln={preview.vulnerabilities} />
      ) : null}
      <PromoteSbomLink href={preview.sbom_url} />
      {preview.sbom_url ? (
        <Suspense fallback={null}>
          <SbomDiffCard
            appName={preview.source_app}
            against={preview.target_app}
          />
        </Suspense>
      ) : null}
      {preview.soak ? (
        <PromoteSoakNotice
          soak={preview.soak}
          override={options.overrideSoak}
          onOverride={(overrideSoak) => {
            onChange({ ...options, overrideSoak })
          }}
        />
      ) : null}
      {preview.frozen ? (
        <Alert>
          <TriangleAlertGlassIcon className="size-6 text-tone-warning" />
          <AlertDescription className="space-y-2">
            <p className="flex items-center gap-2">
              <StatusPill
                tone="warning"
                label={t('promotePlan.freeze')}
                size="sm"
              />
              {preview.freeze_reason || t('promotePlan.freezeActive')}
            </p>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={options.overrideFreeze}
                onCheckedChange={(checked) => {
                  onChange({ ...options, overrideFreeze: checked })
                }}
              />
              {t('promotePlan.override')}
            </label>
            {options.overrideFreeze ? (
              <Input
                aria-label={t('promotePlan.reasonLabel')}
                placeholder={t('promotePlan.reasonPlaceholder')}
                value={options.overrideReason}
                onChange={(e) => {
                  onChange({ ...options, overrideReason: e.target.value })
                }}
              />
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}
