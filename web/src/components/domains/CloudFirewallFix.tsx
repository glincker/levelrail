import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  useApplyFirewallFix,
  useFirewallPlan,
} from '../../queries/domainFirewallFix'
import { BrandIcon } from '../BrandIcon'

/** Previews and adds the 80 and 443 rules a cloud firewall lacks. */
export function CloudFirewallFix({
  domain,
  onApplied,
}: {
  domain: string
  onApplied: () => void
}) {
  const { t } = useTranslation('https')
  const plan = useFirewallPlan()
  const apply = useApplyFirewallFix()
  const fix = plan.data
  const brand =
    fix?.provider === 'hetzner' || fix?.provider === 'digitalocean'
      ? fix.provider
      : null
  return (
    <div className="space-y-1">
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        disabled={plan.isPending}
        onClick={() => {
          apply.reset()
          plan.mutate(domain)
        }}
      >
        {brand ? <BrandIcon name={brand} className="size-4" /> : null}
        {t('cloudFirewall.button')}
      </Button>
      {plan.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {plan.error.message}
        </p>
      ) : null}
      {apply.isSuccess ? (
        <p role="status" className="text-xs text-tone-success">
          {t('cloudFirewall.added')}
        </p>
      ) : fix && fix.status !== 'missing' ? (
        <p role="status" className="text-xs text-muted-foreground">
          {fix.status === 'already_open'
            ? t('cloudFirewall.alreadyOpen')
            : fix.status === 'no_firewall'
              ? t('cloudFirewall.noFirewall')
              : t('cloudFirewall.noServer')}
          {fix.unread?.length
            ? ` ${t('cloudFirewall.unread', { providers: fix.unread.join(', ') })}`
            : null}
        </p>
      ) : null}
      {fix?.status === 'missing' ? (
        <ConfirmDialog
          open={!apply.isSuccess}
          onOpenChange={(open) => {
            if (!open) plan.reset()
          }}
          title={t('cloudFirewall.title', { firewall: fix.firewall_name })}
          description={t('cloudFirewall.willAdd', {
            ports: fix.missing_ports.join(', '),
            server: fix.server_name,
          })}
          confirmLabel={t('cloudFirewall.apply')}
          pending={apply.isPending}
          error={apply.error?.message ?? null}
          onConfirm={() => apply.mutate(fix, { onSuccess: onApplied })}
        >
          {(fix.shared_with ?? 0) > 1 ? (
            <p className="text-xs text-tone-warning">
              {t('cloudFirewall.shared', { count: fix.shared_with })}
            </p>
          ) : null}
        </ConfirmDialog>
      ) : null}
    </div>
  )
}

// ref: 5101319f6253
