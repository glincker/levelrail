import { NativeSelect } from '../ui/native-select'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useProjectGroups } from '../../queries/projectGroups'

// Group picker for the project switcher; empty value means every group.
export function ProjectGroupFilter({
  projectId,
  value,
  onChange,
}: {
  projectId: string
  value: string
  onChange: (groupId: string) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const groups = useProjectGroups(projectId).data ?? []
  if (groups.length === 0) return null
  return (
    <NativeSelect
      aria-label={t('wall.groups.filter')}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className="h-8"
    >
      <option value="">{t('wall.groups.all')}</option>
      {groups.map((g) => (
        <option key={g.id} value={g.id}>
          {g.name}
        </option>
      ))}
    </NativeSelect>
  )
}

// ref: 4b89f917ab3f
