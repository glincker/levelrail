import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useSetPreviewPolicy } from '../queries/previewPolicy'
import type { PreviewPolicy } from '../types/previewEnvironment'

function parseServices(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s !== '')
}

const TRIGGER_FIELDS = [
  { key: 'target_branches', id: 'target', i18n: 'target' },
  { key: 'head_include', id: 'include', i18n: 'include' },
  { key: 'head_exclude', id: 'exclude', i18n: 'exclude' },
  { key: 'require_labels', id: 'labels', i18n: 'labels' },
] as const

// Which pull requests get a preview (label gate) and which services of a multi-service app it leaves out.
export function PreviewScopeFields({
  appName,
  policy,
}: {
  appName: string
  policy: PreviewPolicy
}) {
  const t = useUntypedNamespaceT('previews')
  const setPolicy = useSetPreviewPolicy(appName)
  const [label, setLabel] = useState(policy.require_label)
  const [services, setServices] = useState(policy.exclude_services.join(', '))
  const [triggers, setTriggers] = useState<Record<string, string>>(() => ({
    target_branches: policy.target_branches.join(', '),
    head_include: policy.head_include.join(', '),
    head_exclude: policy.head_exclude.join(', '),
    require_labels: policy.require_labels.join(', '),
  }))
  const triggersDirty = TRIGGER_FIELDS.some(
    ({ key }) =>
      parseServices(triggers[key] ?? '').join(',') !== policy[key].join(','),
  )
  const servicesDirty =
    parseServices(services).join(',') !== policy.exclude_services.join(',')

  function save(update: Parameters<typeof setPolicy.mutate>[0]) {
    setPolicy.mutate(update, {
      onSuccess: () => toast.add({ title: t('scope.saved'), type: 'success' }),
      onError: (error) =>
        toast.add({
          title: t('scope.error'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <label htmlFor="preview-require-label" className="text-sm font-medium">
          {t('scope.label')}
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id="preview-require-label"
            className="min-w-0 flex-1"
            value={label}
            maxLength={100}
            placeholder={t('scope.labelPlaceholder')}
            onChange={(e) => {
              setLabel(e.target.value)
            }}
          />
          <Button
            size="sm"
            disabled={
              label.trim() === policy.require_label || setPolicy.isPending
            }
            onClick={() => {
              save({ require_label: label.trim() })
            }}
          >
            {t('scope.save')}
          </Button>
        </div>
        <p className="text-xs text-muted-foreground">{t('scope.labelHint')}</p>
      </div>

      <div className="space-y-1">
        <label
          htmlFor="preview-exclude-services"
          className="text-sm font-medium"
        >
          {t('scope.services')}
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <Input
            id="preview-exclude-services"
            className="min-w-0 flex-1 font-mono"
            value={services}
            placeholder={t('scope.servicesPlaceholder')}
            onChange={(e) => {
              setServices(e.target.value)
            }}
          />
          <Button
            size="sm"
            disabled={!servicesDirty || setPolicy.isPending}
            onClick={() => {
              save({ exclude_services: parseServices(services) })
            }}
          >
            {t('scope.save')}
          </Button>
        </div>
        <p className="text-xs text-muted-foreground">
          {t('scope.servicesHint')}
        </p>
      </div>

      <div className="space-y-2">
        <div className="grid gap-3 sm:grid-cols-2">
          {TRIGGER_FIELDS.map(({ key, id, i18n }) => (
            <div key={key} className="space-y-1">
              <label htmlFor={`preview-${id}`} className="text-sm font-medium">
                {t(`scope.${i18n}Label`)}
              </label>
              <Input
                id={`preview-${id}`}
                className="min-w-0 font-mono"
                value={triggers[key] ?? ''}
                placeholder={t(`scope.${i18n}Placeholder`)}
                onChange={(e) => {
                  setTriggers({ ...triggers, [key]: e.target.value })
                }}
              />
              <p className="text-xs text-muted-foreground">
                {t(`scope.${i18n}Hint`)}
              </p>
            </div>
          ))}
        </div>
        <Button
          size="sm"
          disabled={!triggersDirty || setPolicy.isPending}
          onClick={() => {
            save({
              target_branches: parseServices(triggers.target_branches ?? ''),
              head_include: parseServices(triggers.head_include ?? ''),
              head_exclude: parseServices(triggers.head_exclude ?? ''),
              require_labels: parseServices(triggers.require_labels ?? ''),
            })
          }}
        >
          {t('scope.save')}
        </Button>
      </div>
    </div>
  )
}
