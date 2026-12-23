import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { useProjectListOptional } from '../../queries/projects'

export function ProjectGrants({
  selected,
  onChange,
}: Readonly<{
  selected: string[]
  onChange: (next: string[]) => void
}>) {
  const { t } = useTranslation('serverLinks')
  const id = useId()
  const projects = useProjectListOptional()

  return (
    <fieldset className="space-y-2">
      <legend className="text-sm font-medium">{t('grants.legend')}</legend>
      <p className="text-xs text-muted-foreground">{t('grants.hint')}</p>
      {projects.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {t('grants.loadError')}
        </p>
      ) : projects.data?.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('grants.none')}</p>
      ) : (
        <ul className="grid gap-1.5 sm:grid-cols-2">
          {projects.data?.map((p) => (
            <li key={p.id} className="flex items-center gap-2">
              <Checkbox
                id={`${id}-${p.id}`}
                checked={selected.includes(p.id)}
                onCheckedChange={(on) =>
                  onChange(
                    on
                      ? [...selected, p.id]
                      : selected.filter((x) => x !== p.id),
                  )
                }
              />
              <label htmlFor={`${id}-${p.id}`} className="min-w-0 text-sm">
                {p.name}
              </label>
            </li>
          ))}
        </ul>
      )}
    </fieldset>
  )
}

// ref: fcfd246a3e02
