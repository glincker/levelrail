import { Suspense, lazy, useEffect, useId, useRef } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { usePlanTemplateInstall } from '../../queries/composeStack'
import type { TemplateInstallInput } from '../../types/compose'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { NativeSelect } from '@/components/ui/native-select'

const CreateBackupTargetDialog = lazy(() =>
  import('../CreateBackupTargetDialog').then((m) => ({
    default: m.CreateBackupTargetDialog,
  })),
)

interface Props {
  templateId: string
  enabled: boolean
  onEnabledChange: (enabled: boolean) => void
  targetId: string
  onTargetChange: (id: string) => void
  input: () => TemplateInstallInput
}

export function TemplateProtectSection(props: Props) {
  const { t } = useTranslation('compose')
  const id = useId()
  return (
    <section className="space-y-2 rounded-lg border border-border p-3">
      <label htmlFor={id} className="flex items-start gap-2 text-sm">
        <Checkbox
          id={id}
          checked={props.enabled}
          onCheckedChange={(c) => {
            props.onEnabledChange(c === true)
          }}
        />
        <ShieldCheckGlassIcon
          className="size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
        <span>
          <span className="font-medium text-foreground">
            {t('protect.title')}
          </span>
          <span className="block text-muted-foreground">
            {t('protect.description')}
          </span>
        </span>
      </label>
      {props.enabled ? <ProtectOptions {...props} /> : null}
    </section>
  )
}

// Mounted only when turned on, so a plain install fetches no targets.
function ProtectOptions({
  templateId,
  targetId,
  onTargetChange,
  input,
}: Props) {
  const { t } = useTranslation('compose')
  const targets = useBackupTargetsOptional()
  const plan = usePlanTemplateInstall(templateId)
  const list = targets.data ?? []
  const report = plan.data?.protection
  const onlyId = list.length === 1 ? list[0]?.id : undefined
  const selectedId = targetId || report?.target?.id || onlyId
  const selected = list.find((x) => x.id === selectedId)
  // A remote target that appears while the form is open was just added here.
  const knownIds = useRef<Set<string> | null>(null)
  const resetPlan = plan.reset
  useEffect(() => {
    if (!targets.data) return
    const known = knownIds.current
    knownIds.current = new Set(targets.data.map((x) => x.id))
    const added = targets.data.find(
      (x) => known && !known.has(x.id) && x.provider !== 'local',
    )
    if (added) {
      onTargetChange(added.id)
      resetPlan()
    }
  }, [targets.data, onTargetChange, resetPlan])
  const location =
    selected?.provider === 'local'
      ? 'control_plane_host'
      : selected?.endpoint?.startsWith('agent://')
        ? 'node_disk'
        : report?.target?.location

  if (targets.isSuccess && list.length === 0) {
    return (
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <TriangleAlertGlassIcon
          className="size-5 shrink-0 text-tone-warning"
          aria-hidden="true"
        />
        <span>{t('protect.noTarget')}</span>
        <Link to="/backups" className="underline">
          {t('protect.addTarget')}
        </Link>
      </p>
    )
  }
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <NativeSelect
          aria-label={t('protect.target')}
          value={targetId}
          onChange={(e) => {
            onTargetChange(e.target.value)
            plan.reset()
          }}
        >
          <option value="">{t('protect.autoTarget')}</option>
          {list.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
            </option>
          ))}
        </NativeSelect>
        <Button
          type="button"
          variant="outline"
          disabled={plan.isPending}
          onClick={() => {
            plan.mutate(input())
          }}
        >
          {t('protect.preview')}
        </Button>
      </div>
      {location === 'control_plane_host' ? (
        <p className="text-sm text-tone-warning">{t('protect.localOnly')}</p>
      ) : null}
      {location === 'node_disk' ? (
        <p className="text-sm text-tone-warning">{t('protect.nodeOnly')}</p>
      ) : null}
      {location === 'control_plane_host' || location === 'node_disk' ? (
        // The dialog is a portal, but React would still bubble its submit into the install form.
        <div
          onSubmit={(e) => {
            e.stopPropagation()
          }}
        >
          <Suspense fallback={null}>
            <CreateBackupTargetDialog />
          </Suspense>
        </div>
      ) : null}
      {report?.target_gap ? (
        <p className="text-sm text-tone-warning">{report.target_gap}</p>
      ) : null}
      {plan.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {plan.error.message}
        </p>
      ) : null}
      {report ? (
        <ul className="space-y-1 text-sm">
          {(report.items ?? []).map((i) => (
            <li
              key={`${i.kind}/${i.app}/${i.name}`}
              className="flex flex-wrap gap-x-2"
            >
              <span className="font-medium text-foreground">
                {i.app}/{i.name}
              </span>
              <span className="text-muted-foreground">
                {t(`protect.kind.${i.kind}`)}, {t(`protect.status.${i.status}`)}
              </span>
              {i.approval_id ? (
                <span className="w-full text-muted-foreground">
                  {t('protect.approvalId', { id: i.approval_id })}
                </span>
              ) : null}
              {i.reason ? (
                <span className="w-full text-muted-foreground">{i.reason}</span>
              ) : null}
            </li>
          ))}
          {report.items?.length ? null : (
            <li className="text-muted-foreground">{t('protect.nothing')}</li>
          )}
        </ul>
      ) : null}
    </div>
  )
}

// ref: 93836a713b15
