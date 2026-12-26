import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useAdoptDiscovery,
  type AdoptChoice,
  type AdoptNote,
} from '../../queries/adoptDiscovery'
import { BringRunApply } from './BringRunApply'
import { bringGroups, choiceFor, type BringGroup } from './bringModel'

function NoteList({ title, notes }: { title: string; notes: AdoptNote[] }) {
  const { t } = useTranslation('migrate')
  if (notes.length === 0) return null
  return (
    <div>
      <h4 className="font-medium">{title}</h4>
      <ul className="list-disc ps-5 text-muted-foreground">
        {notes.map((n, i) => (
          <li key={`${n.code}-${i}`} className="break-all">
            {t(`adopt.notes.${n.code}`, {
              subject: n.subject ?? '',
              defaultValue: n.message,
            })}
          </li>
        ))}
      </ul>
    </div>
  )
}

function Ledger({ group, choice }: { group: BringGroup; choice: AdoptChoice }) {
  const { t } = useTranslation(['liftBring', 'migrate'])
  const { would_create, cannot_carry, risks } = group.candidate
  const creates = would_create
    .map((r) => `${t(`migrate:adopt.resource.${r.type}`)} ${r.name}`)
    .join(', ')
  return (
    <div className="space-y-2 text-sm">
      <p>{t(`changes.${choice}`)}</p>
      {choice === 'manage' ? (
        <>
          <p>
            <span className="font-medium">
              {t('migrate:adopt.wouldCreate')}
            </span>{' '}
            {creates || t('migrate:adopt.nothing')}
          </p>
          <NoteList
            title={t('migrate:adopt.cannotCarry')}
            notes={cannot_carry}
          />
        </>
      ) : null}
      {choice === 'ignore' ? null : (
        <NoteList title={t('migrate:adopt.risks')} notes={risks} />
      )}
    </div>
  )
}

function GroupRow({
  group,
  choice,
  onPick,
}: {
  group: BringGroup
  choice: AdoptChoice
  onPick: (choice: AdoptChoice) => void
}) {
  const { t } = useTranslation(['liftBring', 'migrate'])
  return (
    <li className="space-y-3 rounded-lg border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="font-semibold break-all">{group.name}</h3>
          <Badge
            variant={group.candidate.kind === 'unknown' ? 'warning' : 'info'}
          >
            {t(`migrate:adopt.kind.${group.candidate.kind}`)}
          </Badge>
          <span className="text-sm text-muted-foreground">
            {t('containers', { count: group.candidate.containers.length })}
          </span>
        </div>
        {group.adopted ? (
          <Badge variant="info">{t('migrate:inPlace.recorded')}</Badge>
        ) : (
          <div
            role="group"
            aria-label={t('choiceFor', { name: group.name })}
            className="flex gap-1"
          >
            {group.choices.map((c) => (
              <Button
                key={c}
                size="sm"
                variant={choice === c ? 'default' : 'outline'}
                aria-pressed={choice === c}
                onClick={() => {
                  onPick(c)
                }}
              >
                {t(`migrate:adopt.choice.${c}`)}
              </Button>
            ))}
          </div>
        )}
      </div>
      {group.adopted ? null : <Ledger group={group} choice={choice} />}
    </li>
  )
}

/** BringRunPanel lets the user decide per stack what happens, and shows what that changes. */
export function BringRunPanel() {
  const { t } = useTranslation(['liftBring', 'migrate'])
  const q = useAdoptDiscovery()
  const [picks, setPicks] = useState<Partial<Record<string, AdoptChoice>>>({})
  if (q.isPending) return <Skeleton className="h-40 w-full rounded-lg" />
  if (q.isError) {
    return (
      <Banner variant="critical" title={t('migrate:adopt.loadError')}>
        {q.error.message}
      </Banner>
    )
  }
  const groups = bringGroups(q.data.candidates)
  if (groups.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('migrate:adopt.empty')}
      </p>
    )
  }
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">{t('nothingYet')}</p>
      <ul className="space-y-3">
        {groups.map((g) => (
          <GroupRow
            key={g.id}
            group={g}
            choice={choiceFor(g, picks)}
            onPick={(c) => {
              setPicks((p) => ({ ...p, [g.id]: c }))
            }}
          />
        ))}
      </ul>
      <BringRunApply groups={groups} picks={picks} />
    </div>
  )
}

// ref: a60d786df5be
