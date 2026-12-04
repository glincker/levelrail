import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArrowUpGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  useApplyTemplateUpgrade,
  useTemplateUpgradePlan,
  useTemplateUpgradeRun,
} from '../../queries/templateUpgrade'
import { TemplateUpgradeConfirm } from './TemplateUpgradeConfirm'

/** Shows when the catalog template an app came from has moved on, and applies it. */
export function TemplateUpgradeBadge({
  appName,
}: Readonly<{ appName: string }>) {
  const { t } = useTranslation('deploys')
  const [open, setOpen] = useState(false)
  const { data } = useTemplateUpgradePlan(appName)
  const apply = useApplyTemplateUpgrade(appName)
  const { data: run } = useTemplateUpgradeRun(
    appName,
    apply.isSuccess || apply.isPending,
  )
  const active = run ?? apply.data

  if (active) {
    return (
      <Alert role="status" className="py-1.5">
        <ArrowUpGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <AlertDescription className="flex flex-wrap items-center gap-x-2">
          <span className="font-medium">
            {t(`templateUpgrade.run.${active.state}`)}
          </span>
          {active.message ? (
            <span className="text-muted-foreground">{active.message}</span>
          ) : null}
        </AlertDescription>
      </Alert>
    )
  }
  if (!data?.has_changes) return null

  const blocked = data.blockers.length > 0
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Badge variant="info" className="gap-1">
        <ArrowUpGlassIcon className="size-5" aria-hidden="true" />
        {t('templateUpgrade.badge')}
      </Badge>
      <span className="text-xs text-muted-foreground">
        {t(`templateUpgrade.risk.${data.risk}`)}
        {blocked ? ` · ${t('templateUpgrade.blocked')}` : ''}
      </span>
      <Button
        size="sm"
        variant="outline"
        disabled={blocked}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('templateUpgrade.apply')}
      </Button>
      <TemplateUpgradeConfirm
        plan={data}
        apply={apply}
        open={open}
        onOpenChange={setOpen}
      />
    </div>
  )
}
