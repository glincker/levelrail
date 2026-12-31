import { LoadError } from '@/components/LoadError'
import { NativeSelect } from '@/components/ui/native-select'
import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { SkeletonLine } from '@/components/kit'
import {
  stackHistoryQueryOptions,
  stacksQueryOptions,
} from '../../queries/stacks'
import { Button } from '@/components/ui/button'
import { DriftBadge, DriftSummary } from '../stacks/StackDrift'
import { StackDiffView } from '../stacks/StackDiffView'
import type { StackDiffAgainst } from '../../types/stacks'
import { IacRevisionTimeline } from './IacRevisionTimeline'

// Stack history next to the editor: the first stack is preselected, its revisions read as a timeline.
export function IacStackPanel() {
  const { t } = useTranslation('settingsIac')
  const selectId = useId()
  const stacks = useQuery(stacksQueryOptions())
  const [picked, setPicked] = useState<string | null>(null)
  const [revision, setRevision] = useState<number | null>(null)
  const [against, setAgainst] = useState<StackDiffAgainst>('live')
  const list = stacks.data ?? []
  const name =
    picked && list.some((s) => s.name === picked) ? picked : list[0]?.name
  const history = useQuery({
    ...stackHistoryQueryOptions(name ?? ''),
    enabled: Boolean(name),
  })
  const stack = list.find((s) => s.name === name)

  if (stacks.isPending) return <SkeletonLine />
  if (stacks.isError && !stacks.data) {
    return (
      <LoadError
        title={t('iacStudio.stack.loadFailed')}
        error={stacks.error}
        onRetry={() => void stacks.refetch()}
      />
    )
  }
  if (list.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('iacStudio.stack.none')}
      </p>
    )
  }
  const revisions = history.data?.revisions ?? []
  const current = revision ?? revisions[0]?.number ?? null

  return (
    <section
      aria-label={t('iacStudio.stack.title')}
      className="space-y-2 rounded-md border p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-medium">{t('iacStudio.stack.title')}</h3>
        <label htmlFor={selectId} className="sr-only">
          {t('iacStudio.stack.pick')}
        </label>
        <NativeSelect
          id={selectId}
          value={name}
          onChange={(e) => {
            setPicked(e.target.value)
            setRevision(null)
          }}
        >
          {list.map((s) => (
            <option key={s.name} value={s.name}>
              {s.name}
            </option>
          ))}
        </NativeSelect>
        <DriftBadge drift={stack?.drift} />
        {stack?.drift?.status === 'drifted' && stack.latest_revision > 0 ? (
          <Button
            type="button"
            size="xs"
            variant="outline"
            onClick={() => {
              setRevision(stack.latest_revision)
              setAgainst('live')
            }}
          >
            {t('iacStudio.stack.diffLive')}
          </Button>
        ) : null}
      </div>
      {stack?.drift?.status === 'drifted' ? (
        <DriftSummary drift={stack.drift} />
      ) : stack?.drift ? (
        <p className="text-xs text-muted-foreground">
          {t('iacStudio.stack.driftNone')}
        </p>
      ) : null}
      {history.isPending ? (
        <SkeletonLine />
      ) : history.isError ? (
        <LoadError
          title={t('iacStudio.stack.loadFailed')}
          error={history.error}
          onRetry={() => void history.refetch()}
        />
      ) : (
        <IacRevisionTimeline
          revisions={revisions}
          pinned={stack?.pinned_revision}
          selected={current}
          onSelect={(n) => {
            setRevision(n)
            setAgainst('live')
          }}
        />
      )}
      {name && current !== null ? (
        <StackDiffView
          key={`${name}/${String(current)}`}
          name={name}
          revision={current}
          against={against}
          otherRevisions={revisions
            .map((r) => r.number)
            .filter((n) => n !== current)}
          onAgainst={setAgainst}
        />
      ) : null}
    </section>
  )
}
