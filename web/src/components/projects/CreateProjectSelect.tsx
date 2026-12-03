import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { defaultCreateProject } from '../../lib/createProject'
import { useProjectListOptional } from '../../queries/projects'

const NONE = '__none__'

/** Inline project picker; value undefined means "not chosen yet", '' means none. */
export function CreateProjectSelect({
  id,
  value,
  onChange,
}: {
  id: string
  value: string | undefined
  onChange: (projectId: string) => void
}) {
  const { t } = useTranslation('createFrom')
  const projects = useProjectListOptional().data ?? []
  const wanted = value ?? defaultCreateProject()
  const current = projects.find((p) => p.id === wanted)
  // Report the prefill up only once the project is known to still exist.
  useEffect(() => {
    if (value === undefined && current) onChange(current.id)
  }, [value, current, onChange])
  if (projects.length === 0) return null
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <Label htmlFor={id}>{t('picker.label')}</Label>
      <Select
        value={current?.id ?? NONE}
        onValueChange={(v) => {
          onChange(v === null || v === NONE ? '' : v)
        }}
      >
        <SelectTrigger id={id} className="w-52 max-w-full">
          <SelectValue>{current?.name ?? t('picker.none')}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={NONE}>{t('picker.none')}</SelectItem>
          {projects.map((p) => (
            <SelectItem key={p.id} value={p.id}>
              {p.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

// ref: 65863d37f4c6
