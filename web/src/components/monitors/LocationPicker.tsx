import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { useNodeListOptional } from '../../queries/nodes'

export const CONTROL_PLANE = 'cp'
export const LOCATIONS_ERROR_ID = 'monitor-locations-required'

// Hidden when there are no nodes to pick, or the caller may not list them.
export function LocationPicker({
  value,
  onChange,
}: {
  value: string[]
  onChange: (next: string[]) => void
}) {
  const { t } = useTranslation('monitors')
  const { data } = useNodeListOptional()
  const nodes = Array.isArray(data) ? data : []
  if (nodes.length === 0) return null
  const options = [
    { id: CONTROL_PLANE, name: t('form.controlPlane') },
    ...nodes,
  ]
  return (
    <fieldset className="flex basis-full flex-wrap items-center gap-x-4 gap-y-1">
      <legend className="text-sm font-medium">{t('form.locations')}</legend>
      <p className="basis-full text-xs text-muted-foreground">
        {t('form.locationsHint')}
      </p>
      {options.map((o) => (
        <div key={o.id} className="flex items-center gap-2">
          <Checkbox
            id={`monitor-location-${o.id}`}
            checked={value.includes(o.id)}
            onCheckedChange={(checked) => {
              onChange(
                checked ? [...value, o.id] : value.filter((v) => v !== o.id),
              )
            }}
          />
          <Label htmlFor={`monitor-location-${o.id}`}>{o.name}</Label>
        </div>
      ))}
      {value.length === 0 ? (
        <p
          id={LOCATIONS_ERROR_ID}
          role="alert"
          className="basis-full text-xs text-destructive"
        >
          {t('form.locationsRequired')}
        </p>
      ) : null}
    </fieldset>
  )
}

// ref: dd622690a07b
