import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SaveGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import {
  useDeleteLogQuery,
  useSaveLogQuery,
  useSavedLogQueries,
} from '@/queries/logExplorer'
import type { LogQuerySpec } from '@/types/logExplorer'
import {
  SavedRemoveConfirm,
  type SavedItem,
} from '@/components/SavedRemoveConfirm'

/** QuerySaved loads, saves and deletes named log queries (logs/queries API). */
export function QuerySaved({
  spec,
  onLoad,
}: {
  spec: LogQuerySpec
  onLoad: (s: LogQuerySpec) => void
}) {
  const { t } = useTranslation('query')
  const id = useId()
  const list = useSavedLogQueries('')
  const save = useSaveLogQuery('')
  const del = useDeleteLogQuery('')
  const [name, setName] = useState('')
  const [picked, setPicked] = useState('')
  const [doomed, setDoomed] = useState<SavedItem | null>(null)
  const rows = list.data ?? []
  const current = rows.find((r) => r.id === picked)

  return (
    <div
      className="flex flex-wrap items-end gap-3"
      role="group"
      aria-label={t('saved.title')}
    >
      <label
        htmlFor={`${id}-pick`}
        className="flex flex-col gap-1 text-sm text-muted-foreground"
      >
        {t('saved.title')}
        <NativeSelect
          id={`${id}-pick`}
          value={picked}
          onChange={(e) => {
            setPicked(e.target.value)
            const hit = rows.find((r) => r.id === e.target.value)
            if (hit) onLoad(hit.spec)
          }}
        >
          <option value="">{t('saved.none')}</option>
          {rows.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </NativeSelect>
      </label>
      {current?.mine ? (
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('saved.delete')}
          disabled={del.isPending}
          onClick={() => setDoomed(current)}
        >
          <TrashGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      ) : null}
      <label
        htmlFor={`${id}-name`}
        className="flex flex-col gap-1 text-sm text-muted-foreground"
      >
        {t('saved.name')}
        <Input
          id={`${id}-name`}
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="w-48"
        />
      </label>
      <Button
        variant="outline"
        disabled={save.isPending || name.trim() === ''}
        onClick={() =>
          save.mutate(
            { name: name.trim(), spec },
            {
              onSuccess: (r) => {
                setName('')
                setPicked(r.id)
              },
            },
          )
        }
      >
        <SaveGlassIcon size="1.4em" aria-hidden="true" />
        {t('saved.save')}
      </Button>
      {save.isError || del.isError || list.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('saved.error')}
        </p>
      ) : null}
      <SavedRemoveConfirm
        item={doomed}
        pending={del.isPending}
        error={del.error?.message}
        onCancel={() => {
          setDoomed(null)
          del.reset()
        }}
        onConfirm={(savedId) =>
          del.mutate(savedId, {
            onSuccess: () => {
              setDoomed(null)
              setPicked('')
            },
          })
        }
      />
    </div>
  )
}

// ref: 1fc4fd6aaedc
