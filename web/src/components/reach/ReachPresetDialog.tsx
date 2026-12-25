import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import {
  planSearch,
  useApplyReach,
  useReachPlan,
  type AppReach,
  type ReachPlan,
  type ReachPreset,
  type ReachRequest,
} from '../../queries/appReach'
import { ReachRows } from './ReachRows'

const lines = (raw: string) =>
  raw
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean)

function PlanPreview({ plan }: { plan: ReachPlan }) {
  const { t } = useTranslation('appReach')
  if (plan.blocked) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t(`blocked.${plan.blocked}`, { defaultValue: plan.blocked })}
        </AlertDescription>
      </Alert>
    )
  }
  const count = (kind: string) =>
    plan.steps.filter((s) => s.kind === kind).length
  const signIn = plan.steps.find((s) => s.kind === 'sign_in')?.sign_in
  return (
    <section aria-label={t('dialog.after')} className="space-y-3">
      <h3 className="text-sm font-medium">{t('dialog.after')}</h3>
      <ReachRows domains={plan.after} ports={plan.ports} />
      {plan.unchanged ? (
        <p className="text-sm text-muted-foreground">{t('dialog.unchanged')}</p>
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('dialog.rules', {
            added: count('create_rule'),
            removed: count('delete_rule'),
          })}
          {signIn
            ? ` ${signIn.enabled ? t('dialog.signInOn') : t('dialog.signInOff')}`
            : null}
        </p>
      )}
      {plan.caller_added ? (
        <p className="text-sm">
          {t('dialog.callerAdded', { address: plan.caller_address })}
        </p>
      ) : null}
      {plan.warnings.length > 0 ? (
        <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground">
          {plan.warnings.map((w) => (
            <li key={w}>{t(`warn.${w}`, { defaultValue: w })}</li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

/** Preview and apply for one access preset. Mount it with a key per preset, so its draft starts fresh. */
export function ReachPresetDialog({
  appName,
  preset,
  current,
  onClose,
  onApplied,
}: {
  appName: string
  preset: ReachPreset
  current: AppReach['current']
  onClose: () => void
  onApplied: (undo: ReachRequest) => void
}) {
  const { t } = useTranslation('appReach')
  const restricts = preset === 'local' || preset === 'addresses'
  const [addresses, setAddresses] = useState(
    preset === current.preset || preset === 'addresses'
      ? current.addresses.join('\n')
      : '',
  )
  const [paths, setPaths] = useState(current.open_paths.join('\n'))
  const [keepMe, setKeepMe] = useState(true)
  const draft: ReachRequest = restricts
    ? {
        preset,
        addresses: lines(addresses),
        open_paths: lines(paths),
        allow_caller: keepMe,
      }
    : { preset }
  const [shown, setShown] = useState<ReachRequest | null>(
    preset === 'addresses' && !addresses ? null : draft,
  )
  const plan = useReachPlan(appName, shown)
  const apply = useApplyReach(appName)
  const fresh = shown !== null && planSearch(shown) === planSearch(draft)
  const ready =
    fresh && plan.data && !plan.isFetching && !plan.data.blocked
      ? plan.data
      : null
  const error = apply.error ?? (fresh ? plan.error : null)

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !apply.isPending) onClose()
      }}
      size="md"
      title={t(`preset.${preset}.title`)}
      subtitle={t(`preset.${preset}.help`)}
    >
      <div className="space-y-5">
        {restricts ? (
          <>
            <Field>
              <FieldLabel htmlFor="reach-addresses">
                {preset === 'local'
                  ? t('dialog.moreAddresses')
                  : t('dialog.addresses')}
              </FieldLabel>
              <Textarea
                id="reach-addresses"
                rows={3}
                className="font-mono"
                placeholder={'203.0.113.7\n198.51.100.0/24'}
                aria-describedby="reach-addresses-help"
                value={addresses}
                onChange={(e) => setAddresses(e.target.value)}
              />
              <p
                id="reach-addresses-help"
                className="text-xs text-muted-foreground"
              >
                {t('dialog.addressesHelp')}
              </p>
            </Field>
            <Field>
              <FieldLabel htmlFor="reach-paths">
                {t('dialog.openPaths')}
              </FieldLabel>
              <Textarea
                id="reach-paths"
                rows={2}
                className="font-mono"
                placeholder="/webhooks/*"
                aria-describedby="reach-paths-help"
                value={paths}
                onChange={(e) => setPaths(e.target.value)}
              />
              <p
                id="reach-paths-help"
                className="text-xs text-muted-foreground"
              >
                {t('dialog.openPathsHelp')}
              </p>
            </Field>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={keepMe}
                onCheckedChange={(v) => setKeepMe(v === true)}
              />
              {t('dialog.keepMe')}
            </label>
          </>
        ) : null}
        <div aria-live="polite" className="space-y-3">
          {error ? (
            <Alert variant="destructive">
              <AlertDescription>{error.message}</AlertDescription>
            </Alert>
          ) : null}
          {fresh && plan.data ? <PlanPreview plan={plan.data} /> : null}
          {fresh && plan.isPending && !plan.error ? (
            <p className="text-sm text-muted-foreground">
              {t('dialog.loading')}
            </p>
          ) : null}
        </div>
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={apply.isPending}
          onClick={onClose}
        >
          {t('dialog.cancel')}
        </Button>
        {fresh ? (
          <Button
            type="button"
            disabled={!ready || ready.unchanged || apply.isPending}
            onClick={() => {
              if (ready)
                apply.mutate(ready, { onSuccess: () => onApplied(ready.undo) })
            }}
          >
            {apply.isPending ? t('dialog.applying') : t('dialog.apply')}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={preset === 'addresses' && lines(addresses).length === 0}
            onClick={() => setShown(draft)}
          >
            {t('dialog.preview')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}
