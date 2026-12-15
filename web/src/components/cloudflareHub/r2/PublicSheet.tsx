import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import {
  useSetPublic,
  type PublicInput,
  type R2Bucket,
  type R2Plan,
} from '../../../queries/cloudflareR2'
import { R2PlanView } from './R2PlanView'
import { r2ErrorMessage } from './r2Model'

export function PublicSheet({
  bucket,
  onClose,
}: Readonly<{ bucket: R2Bucket; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const save = useSetPublic()
  const zones = useCloudflareZones(true)
  const canDns = useCloudflareCan('cloudflare.dns.write')
  const [r2dev, setR2dev] = useState(bucket.public.r2_dev)
  const [zoneId, setZoneId] = useState('')
  const [sub, setSub] = useState('')
  const [plan, setPlan] = useState<R2Plan | null>(null)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(r2ErrorMessage(e, t)),
  )
  const zone = zones.data?.zones.find((z) => z.id === zoneId)
  const domain = zone ? `${sub.trim() ? `${sub.trim()}.` : ''}${zone.name}` : ''
  const input = (dry_run: boolean): PublicInput => ({
    r2_dev: r2dev,
    domain: zone ? { domain, zone_id: zone.id, enabled: true } : undefined,
    dry_run,
  })
  const goingPublic = r2dev || zone !== undefined
  const touch = () => {
    setPlan(null)
    setError('')
  }
  const preview = () => {
    setError('')
    save.mutate(
      { name: bucket.name, ...input(true) },
      {
        onSuccess: (r) => setPlan(r as R2Plan),
        onError: (e) => setError(r2ErrorMessage(e, t)),
      },
    )
  }
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await save.mutateAsync({ name: bucket.name, ...input(false) })
      toast.add({ type: 'success', title: t('r2.accessSaved') })
      onClose()
    }, plan?.step_up?.reason)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('r2.accessTitle')}</SheetTitle>
          <SheetDescription>{bucket.name}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <label className="flex items-center justify-between gap-3 text-sm">
            <span className="grid">
              {t('r2.r2devLabel')}
              <span className="text-xs text-muted-foreground">
                {t('r2.r2devHint')}
              </span>
            </span>
            <Switch
              checked={r2dev}
              aria-label={t('r2.r2devLabel')}
              onCheckedChange={(v) => {
                setR2dev(v)
                touch()
              }}
            />
          </label>
          <fieldset className="grid gap-2" disabled={!canDns}>
            <legend className="text-sm">{t('r2.domainLabel')}</legend>
            <div className="flex flex-wrap gap-2">
              <NativeSelect
                aria-label={t('r2.zoneLabel')}
                value={zoneId}
                className="min-w-32 flex-1"
                onChange={(e) => {
                  setZoneId(e.target.value)
                  touch()
                }}
              >
                <option value="">{t('r2.zoneNone')}</option>
                {(zones.data?.zones ?? []).map((z) => (
                  <option key={z.id} value={z.id}>
                    {z.name}
                  </option>
                ))}
              </NativeSelect>
              <Input
                aria-label={t('r2.subLabel')}
                placeholder={t('r2.subPlaceholder')}
                value={sub}
                disabled={!zone}
                className="min-w-32 flex-1 font-mono"
                autoComplete="off"
                spellCheck={false}
                onChange={(e) => {
                  setSub(e.target.value)
                  touch()
                }}
              />
            </div>
            {canDns ? null : (
              <p className="text-xs text-muted-foreground">
                {t('r2.needsDns')}
              </p>
            )}
          </fieldset>
          {goingPublic ? (
            <p
              role="alert"
              className="flex items-start gap-2 rounded-md bg-tone-warning-soft p-2 text-sm text-tone-warning"
            >
              <TriangleAlertGlassIcon className="mt-0.5 size-4 shrink-0" />
              {t('r2.publicWarning')}
            </p>
          ) : null}
          {plan ? (
            <div role="status" className="grid gap-2">
              <R2PlanView result={plan} />
              <p className="text-sm">
                {plan.critical ? t('r2.accessCritical') : t('r2.accessPlan')}
              </p>
            </div>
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
          {plan ? (
            <Button
              type="button"
              variant={goingPublic ? 'destructive' : 'default'}
              disabled={save.isPending}
              onClick={apply}
            >
              {t('r2.accessApply')}
            </Button>
          ) : (
            <Button type="button" disabled={save.isPending} onClick={preview}>
              {t('r2.preview')}
            </Button>
          )}
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: 3fdbe747ea58
