import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatSize } from '../../lib/format'
import { useKeepImages, useKeepJob, useKeepPlan } from '../../queries/imageKeep'
import { useRegistryCredentialsOptional } from '../../queries/registryCredentials'

/** Shows what would be copied and where, then copies exactly that plan. */
export default function KeepImageDialog({
  apps,
  onClose,
}: {
  apps: string[]
  onClose: () => void
}) {
  const { t } = useTranslation('imageKeep')
  const id = useId()
  const [registry, setRegistry] = useState('')
  const logins = useRegistryCredentialsOptional()
  const plan = useKeepPlan()
  const keep = useKeepImages()
  const job = useKeepJob(keep.isSuccess)
  const request = { apps, registry_id: registry || undefined }
  const { mutate: loadPlan } = plan
  const { reset: resetKeep } = keep

  useEffect(() => {
    resetKeep()
    loadPlan({ apps, registry_id: registry || undefined })
  }, [apps, registry, loadPlan, resetKeep])

  const progress = keep.data ? (job.data ?? keep.data) : undefined
  const done = progress?.state === 'done'
  const copying =
    keep.isPending || (progress !== undefined && !done && !job.error)
  const shown = progress ?? plan.data
  const items = shown?.items ?? []
  const ready = items.filter((i) => i.status === 'ready').length
  const error = keep.error ?? job.error ?? plan.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('dialog.title')}
      subtitle={t('dialog.subtitle')}
    >
      <div className="space-y-3 text-sm">
        <div className="flex flex-col gap-1">
          <Label htmlFor={id}>{t('dialog.destination')}</Label>
          <NativeSelect
            id={id}
            value={registry}
            disabled={copying || keep.isSuccess}
            onChange={(e) => {
              setRegistry(e.target.value)
            }}
          >
            <option value="">{t('dialog.builtin')}</option>
            {(logins.data ?? []).map((c) => (
              <option key={c.id} value={c.id}>
                {`${c.name} (${c.registry_host})`}
              </option>
            ))}
          </NativeSelect>
        </div>
        {plan.isPending ? (
          <p className="text-muted-foreground">{t('dialog.planning')}</p>
        ) : null}
        {items.length > 0 ? (
          <ul className="max-h-72 divide-y overflow-y-auto rounded-md border">
            {items.map((i) => (
              <li key={i.app} className="space-y-0.5 px-3 py-2">
                <div className="flex items-center gap-2">
                  <span className="font-medium">{i.app}</span>
                  <span className="ml-auto text-xs text-muted-foreground">
                    {i.status === 'copying'
                      ? t('dialog.copying')
                      : t(`status.${i.status}`)}
                    {' · '}
                    {i.size_known
                      ? formatSize(i.size_bytes ?? 0)
                      : t('dialog.sizeUnknown')}
                  </span>
                </div>
                {i.image ? (
                  <TruncatedText text={i.image} className="font-mono text-xs" />
                ) : null}
                {i.reason ? (
                  <p className="text-xs text-muted-foreground">{i.reason}</p>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {plan.data ? (
          <p>
            {t('dialog.total', {
              size: formatSize(plan.data.total_bytes),
              registry: plan.data.registry,
            })}
          </p>
        ) : null}
        <p className="text-xs text-muted-foreground">{t('dialog.platform')}</p>
        {done ? (
          <p role="status">
            {t('dialog.done', {
              kept: progress.kept,
              failed: progress.failed,
            })}
          </p>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" size="sm" onClick={onClose}>
          {t('close')}
        </Button>
        {keep.data && !copying ? null : (
          <Button
            type="button"
            size="sm"
            disabled={ready === 0 || copying || plan.isPending}
            onClick={() => {
              keep.mutate({ ...request, plan_hash: plan.data?.plan_hash })
            }}
          >
            {copying ? t('dialog.copying') : t('keep')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 12c98c7bd364
