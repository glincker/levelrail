import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRightGlassIcon, DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useAbilities } from '@/hooks/useAbilities'
import type { Domain } from '../../queries/domains'
import {
  useApplyDomainMove,
  useCheckDomainMove,
  useExportDomains,
} from './useDomainMove'

interface Props {
  domains: Domain[]
  apps: { name: string }[]
}

// Export and move actions for the domains toolbar.
export function DomainTools({ domains, apps }: Props) {
  const { t } = useTranslation('domainMove')
  const ids = useId()
  const { can } = useAbilities()
  const allowed = can('write:sensitive')
  const exp = useExportDomains()
  const check = useCheckDomainMove()
  const apply = useApplyDomainMove()
  const [open, setOpen] = useState(false)
  const [domain, setDomain] = useState('')
  const [to, setTo] = useState('')

  // Only app-served domains can move; generated and standalone ones have no owner app.
  const movable = domains.filter(
    (d) => d.kind !== 'standalone' && !d.automatic && d.service_name !== '',
  )
  const from = movable.find((d) => d.domain === domain)?.service_name ?? ''
  const targets = apps.filter((a) => a.name !== from)
  const req = { domain, from, to }
  const ready = domain !== '' && to !== ''

  const reset = () => {
    check.reset()
    apply.reset()
  }
  const change = (next: boolean) => {
    setOpen(next)
    if (!next) {
      setDomain('')
      setTo('')
    }
    reset()
  }

  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={exp.isPending ? t('exporting') : t('export')}
        title={exp.isPending ? t('exporting') : t('export')}
        disabled={exp.isPending}
        onClick={() => {
          exp.mutate()
        }}
      >
        <DownloadGlassIcon size="1.4em" aria-hidden="true" />
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t('move')}
        title={t('move')}
        disabled={movable.length === 0}
        onClick={() => {
          change(true)
        }}
      >
        <ArrowLeftRightGlassIcon size="1.4em" aria-hidden="true" />
      </Button>
      {exp.isError ? (
        <span role="alert" className="text-xs text-destructive">
          {exp.error.message}
        </span>
      ) : null}
      <Dialog open={open} onOpenChange={change}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('title')}</DialogTitle>
            <DialogDescription>{t('description')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-wrap items-end gap-2">
            <div className="flex w-full min-w-40 flex-1 flex-col gap-1">
              <Label htmlFor={`${ids}-domain`}>{t('domain')}</Label>
              <NativeSelect
                id={`${ids}-domain`}
                value={domain}
                onChange={(e) => {
                  setDomain(e.target.value)
                  setTo('')
                  reset()
                }}
              >
                <option value="">{t('pickDomain')}</option>
                {movable.map((d) => (
                  <option key={d.domain} value={d.domain}>
                    {d.domain}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <div className="flex w-full min-w-40 flex-1 flex-col gap-1">
              <Label htmlFor={`${ids}-to`}>{t('target')}</Label>
              <NativeSelect
                id={`${ids}-to`}
                value={to}
                disabled={domain === ''}
                onChange={(e) => {
                  setTo(e.target.value)
                  reset()
                }}
              >
                <option value="">{t('pickTarget')}</option>
                {targets.map((a) => (
                  <option key={a.name} value={a.name}>
                    {a.name}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <Button
              type="button"
              variant="outline"
              className="w-full sm:w-auto"
              disabled={!allowed || !ready || check.isPending}
              onClick={() => {
                apply.reset()
                check.mutate(req)
              }}
            >
              {check.isPending ? t('checking') : t('check')}
            </Button>
          </div>
          {!allowed ? (
            <p className="text-xs text-muted-foreground">{t('needAbility')}</p>
          ) : null}
          {check.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {check.error.message}
            </p>
          ) : null}
          {check.data ? (
            <p role="status" className="text-sm">
              {check.data.message ?? t('planFallback', req)}
            </p>
          ) : null}
          {apply.data?.applied ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('done', { domain: apply.data.domain })}
            </p>
          ) : null}
          <DialogFooter>
            {check.data && !apply.data?.applied ? (
              <ConfirmAction
                title={t('confirmTitle', { domain, to })}
                consequences={[t('confirmConsequence', { from })]}
                confirmLabel={t('confirmApply')}
                pending={apply.isPending}
                error={apply.isError ? apply.error.message : null}
                onOpenChange={() => {
                  apply.reset()
                }}
                onConfirm={(close) => {
                  apply.mutate(req, { onSuccess: close })
                }}
                trigger={(openConfirm) => (
                  <Button type="button" onClick={openConfirm}>
                    {t('apply')}
                  </Button>
                )}
              />
            ) : null}
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                change(false)
              }}
            >
              {t('close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

// ref: c796f20dde26
