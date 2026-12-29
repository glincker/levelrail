import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  addressText,
  useFixAppAddresses,
  type AddressFinding,
  type AddressFixResult,
} from '../../queries/appAddresses'
import { useFindingText } from './findingText'

/** What an applied fix still leaves to do, by item status. Any other status changed nothing. */
const OUTCOMES: Partial<
  Record<
    AddressFixResult['items'][number]['status'],
    'fixed' | 'rebuildNeeded' | 'rebuildMaybe' | 'checkAgain'
  >
> = {
  fixed: 'fixed',
  rebuild_required: 'rebuildNeeded',
  rebuild_maybe: 'rebuildMaybe',
  check_again: 'checkAgain',
}

/** FixAddressDialog shows the plan with the old address, then applies exactly that plan. */
export default function FixAddressDialog({
  finding,
  onClose,
}: {
  finding: AddressFinding
  onClose: () => void
}) {
  const { t } = useTranslation('appAddresses')
  const plan = useFixAppAddresses()
  const apply = useFixAppAddresses()
  const { problem, noFix } = useFindingText()
  const { app, id } = finding
  const { mutate: loadPlan } = plan

  useEffect(() => {
    loadPlan({ app, ids: [id], dry_run: true })
  }, [app, id, loadPlan])

  const item = plan.data?.items[0]
  const planned = item?.status === 'planned'

  const onApply = () => {
    apply.mutate(
      { app, ids: [id], dry_run: false, plan_hash: plan.data?.plan_hash },
      {
        onSuccess: (res) => {
          const done = res.items.at(0)
          const outcome = OUTCOMES[done?.status ?? 'failed']
          const failure =
            done?.reason === 'rule_not_applied' ? 'ruleNotApplied' : 'notFixed'
          toast.add({
            title: t(outcome ?? failure, { app }),
            type: outcome ? 'success' : 'error',
          })
          onClose()
        },
      },
    )
  }

  const error = plan.error ?? apply.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('dialog.title', { app })}
      subtitle={finding.key}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>
            {t('dialog.cancel')}
          </Button>
          <Button onClick={onApply} disabled={!planned || apply.isPending}>
            {t('dialog.apply')}
          </Button>
        </>
      }
    >
      <div className="space-y-3 text-sm">
        <p className="break-words">{problem(finding)}</p>
        {plan.isPending ? (
          <p className="text-muted-foreground">{t('dialog.planning')}</p>
        ) : null}
        {item?.finding.new ? (
          <dl className="space-y-1 font-mono text-xs break-all">
            <dt className="font-sans text-muted-foreground">
              {t('dialog.old')}
            </dt>
            <dd>{addressText(item.finding.current)}</dd>
            <dt className="font-sans text-muted-foreground">
              {t('dialog.new')}
            </dt>
            <dd>{addressText(item.finding.new)}</dd>
          </dl>
        ) : null}
        {item?.finding.rule ? (
          <p>{t('dialog.rule', item.finding.rule)}</p>
        ) : null}
        {item?.finding.new ? (
          <p>
            {t(
              plan.data?.rebuild_required ? 'dialog.rebuild' : 'dialog.restart',
              { app },
            )}
          </p>
        ) : null}
        {planned &&
        item.finding.rule &&
        !item.finding.new &&
        item.finding.problems.includes('wrong_port') ? (
          <p>{t('dialog.ruleOnly')}</p>
        ) : null}
        {item && !planned ? (
          <p className="text-destructive">
            {item.reason === 'needs_root'
              ? t('dialog.needsRoot')
              : item.reason === 'target_not_writable'
                ? t('dialog.targetNotWritable')
                : noFix(item.finding.no_fix)}
          </p>
        ) : null}
        {item?.command ? (
          <code className="block rounded-md bg-muted p-2 text-xs break-all">
            {item.command}
          </code>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
    </ModalShell>
  )
}

// ref: 9c5ea65d1c72
