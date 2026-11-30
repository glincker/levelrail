import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useAppTargetEnabled,
  type K8sTargetValue,
  type TargetErrorSuffix,
} from '../../lib/k8sTarget'
import { useClusters } from '../../queries/clusters'

// Shown only to root while k8s.app_target_enabled is on; the server enforces both.
export function K8sTargetFields({
  value,
  onChange,
}: Readonly<{
  value: K8sTargetValue
  onChange: (next: K8sTargetValue) => void
}>) {
  const { t } = useTranslation('clusters')
  const id = useId()
  const isRoot = useIsRoot()
  const on = useAppTargetEnabled(isRoot)
  const clusters = useClusters()
  if (!isRoot || !on) return null
  const list = clusters.data ?? []

  return (
    <fieldset className="space-y-2 rounded-lg border border-border p-3">
      <legend className="px-1 text-xs font-semibold text-muted-foreground uppercase">
        {t('appTarget.legend')}
      </legend>
      <div className="flex items-center gap-2">
        <Checkbox
          id={`${id}-on`}
          checked={value.enabled}
          disabled={list.length === 0}
          onCheckedChange={(checked) => {
            onChange({
              ...value,
              enabled: checked,
              cluster: value.cluster || list[0]?.name || '',
            })
          }}
        />
        <Label htmlFor={`${id}-on`}>{t('appTarget.toggle')}</Label>
      </div>
      {list.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('appTarget.noClusters')}
        </p>
      ) : null}
      {value.enabled ? (
        <div className="grid gap-2 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <Label htmlFor={`${id}-cluster`}>{t('appTarget.cluster')}</Label>
            <NativeSelect
              id={`${id}-cluster`}
              value={value.cluster}
              onChange={(e) => {
                onChange({ ...value, cluster: e.target.value })
              }}
            >
              {list.map((c) => (
                <option key={c.name} value={c.name}>
                  {c.name}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor={`${id}-ns`}>{t('appTarget.namespace')}</Label>
            <Input
              id={`${id}-ns`}
              value={value.namespace}
              onChange={(e) => {
                onChange({ ...value, namespace: e.target.value })
              }}
            />
          </div>
        </div>
      ) : null}
    </fieldset>
  )
}

// Plain wording for a refused cluster target, shown under the field.
export function K8sTargetError({
  suffix,
}: Readonly<{ suffix: TargetErrorSuffix | null }>) {
  const { t } = useTranslation('clusters')
  if (!suffix) return null
  return (
    <p role="alert" className="text-sm text-destructive">
      {t(`appTarget.errors.${suffix}`)}
    </p>
  )
}
