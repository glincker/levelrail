import { EmptyState } from '@/components/ui/empty-state'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon, InboxGlassIcon } from '@thesvg/ui-react'
import type { SSOGroupMapping } from '@/queries/sso'
import { useSaveSSOMappings } from '@/queries/sso'
import type { RoleResource } from '@/queries/roles'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { RemovableChip } from '@/components/ui/removable-chip'
import { teamListQueryOptions } from '@/queries/teams'
import { SSOBlock } from './SSOBlock'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'

interface Row extends SSOGroupMapping {
  teamsEdited?: boolean
  key: number
}

/** SSOGroupMappingsCard edits the shared IdP and SCIM group to role mappings. */
export function SSOGroupMappingsCard({
  mappings,
  roles,
  embedded = false,
}: {
  mappings: SSOGroupMapping[]
  roles: RoleResource[]
  embedded?: boolean
}) {
  const { t } = useTranslation('sso')
  const save = useSaveSSOMappings()
  const teams = useQuery({ ...teamListQueryOptions(), retry: false })
  const teamList = teams.data ?? []
  const [rows, setRows] = useState<Row[]>(() =>
    mappings.map((m, i) => ({ ...m, key: i })),
  )
  const [nextKey, setNextKey] = useState(mappings.length)
  const stored = roles.filter((r) => r.id)
  const update = (key: number, patch: Partial<Row>) =>
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...patch } : r)))

  const add = () => {
    setRows((rs) => [
      ...rs,
      {
        key: nextKey,
        group: '',
        role_id: stored[0]?.id ?? '',
        priority: 0,
        team_ids: [],
        teamsEdited: true,
      },
    ])
    setNextKey((k) => k + 1)
  }

  const submit = () => {
    save.mutate(
      rows.map(({ group, role_id, priority, team_ids, teamsEdited }) => ({
        group: group.trim(),
        role_id,
        priority,
        // Omitting team_ids keeps stored teams; only an edited row sends it.
        ...(teamsEdited ? { team_ids: team_ids ?? [] } : {}),
      })),
      {
        onSuccess: () =>
          toast.add({ title: t('mappings.saved'), type: 'success' }),
      },
    )
  }

  return (
    <SSOBlock
      embedded={embedded}
      title={t('mappings.title')}
      description={t('mappings.description')}
      error={save.isError ? save.error.message : undefined}
    >
      {rows.length === 0 ? (
        <EmptyState
          compact
          icon={<InboxGlassIcon className="size-5" />}
          title={t('mappings.empty')}
        />
      ) : (
        <div className="space-y-2">
          <div className="hidden grid-cols-[minmax(0,2fr)_minmax(0,2fr)_minmax(0,3fr)_6rem_2rem] gap-2 text-xs font-medium text-muted-foreground sm:grid">
            <span>{t('mappings.group')}</span>
            <span>{t('mappings.role')}</span>
            <span>{t('mappings.team')}</span>
            <span>{t('mappings.priority')}</span>
            <span aria-hidden />
          </div>
          {rows.map((r) => (
            <div
              key={r.key}
              className="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,2fr)_minmax(0,3fr)_6rem_2rem]"
            >
              <Input
                aria-label={t('mappings.group')}
                value={r.group}
                onChange={(e) =>
                  update(r.key, { group: e.target.value, teamsEdited: true })
                }
              />
              <Select
                value={r.role_id}
                onValueChange={(v) => update(r.key, { role_id: v ?? '' })}
              >
                <SelectTrigger
                  aria-label={t('mappings.role')}
                  className="w-full"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {stored.map((role) => (
                    <SelectItem key={role.id} value={role.id ?? ''}>
                      {role.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <div
                role="group"
                aria-label={t('mappings.team')}
                className="flex min-w-0 flex-wrap items-center gap-1"
              >
                {(r.team_ids ?? []).map((id) => {
                  const name = teamList.find((tm) => tm.id === id)?.name ?? id
                  return (
                    <RemovableChip
                      key={id}
                      label={name}
                      onRemove={() =>
                        update(r.key, {
                          team_ids: (r.team_ids ?? []).filter((x) => x !== id),
                          teamsEdited: true,
                        })
                      }
                    />
                  )
                })}
                {teamList.some((tm) => !(r.team_ids ?? []).includes(tm.id)) ? (
                  <NativeSelect
                    aria-label={t('mappings.teamAdd')}
                    value=""
                    onChange={(e) => {
                      if (e.target.value === '') return
                      update(r.key, {
                        team_ids: [...(r.team_ids ?? []), e.target.value],
                        teamsEdited: true,
                      })
                    }}
                  >
                    <option value="">
                      {(r.team_ids ?? []).length === 0
                        ? t('mappings.teamNone')
                        : t('mappings.teamAdd')}
                    </option>
                    {teamList
                      .filter((tm) => !(r.team_ids ?? []).includes(tm.id))
                      .map((tm) => (
                        <option key={tm.id} value={tm.id}>
                          {tm.name}
                        </option>
                      ))}
                  </NativeSelect>
                ) : null}
              </div>
              <Input
                aria-label={t('mappings.priority')}
                type="number"
                value={r.priority}
                onChange={(e) =>
                  update(r.key, { priority: Number(e.target.value) || 0 })
                }
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                aria-label={t('mappings.remove', { group: r.group })}
                onClick={() =>
                  setRows((rs) => rs.filter((x) => x.key !== r.key))
                }
              >
                <TrashGlassIcon size="1.4em" aria-hidden="true" />
              </Button>
            </div>
          ))}
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={add}>
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('mappings.add')}
        </Button>
        <Button type="button" disabled={save.isPending} onClick={submit}>
          {t('mappings.save')}
        </Button>
      </div>
    </SSOBlock>
  )
}
