import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import {
  languageAppKey,
  openLanguagePullRequest,
  useLanguageVersions,
  type LanguageChoice,
  type LanguagePullRequest,
  type LanguageRuntime,
} from '../../queries/languageVersions'
import { ChangeView } from './ChangeView'

type Outcome = { pr?: LanguagePullRequest; error?: string }
// The options seen when choosing are kept, so a later failed read leaves the selects.
type Choice = LanguageChoice & { options?: LanguageRuntime[] }

// ReviewChangesDialog shows each app's change, then opens one pull request per app, one after another.
export default function ReviewChangesDialog({
  apps,
  onClose,
}: {
  apps: string[]
  onClose: () => void
}) {
  const { t } = useTranslation('languageVersions')
  const client = useQueryClient()
  const [chosen, setChosen] = useState<Record<string, Choice>>({})
  const [outcomes, setOutcomes] = useState<Record<string, Outcome>>({})
  const [busy, setBusy] = useState(false)
  const queries = useLanguageVersions(apps, chosen)
  const ready = apps.flatMap((app, i) => {
    const query = queries[i]
    const change = query?.data?.change
    // A change still on screen for an earlier choice is never written.
    return change?.digest && !query?.isPlaceholderData && !outcomes[app]?.pr
      ? [{ app, change }]
      : []
  })
  const loading = queries.some((q) => q.isFetching)

  const open = async () => {
    setBusy(true)
    for (const { app, change } of ready) {
      let outcome: Outcome
      try {
        outcome = { pr: await openLanguagePullRequest(app, change) }
      } catch (error) {
        outcome = { error: error instanceof Error ? error.message : '' }
        // A refused change is read again, so what is shown stays what is written.
        await client.invalidateQueries({ queryKey: languageAppKey(app) })
      }
      setOutcomes((prev) => ({ ...prev, [app]: outcome }))
    }
    setBusy(false)
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next && !busy) onClose()
      }}
      size="lg"
      title={t('dialog.title')}
      subtitle={t('dialog.subtitle')}
      footer={
        <>
          <Button variant="outline" disabled={busy} onClick={onClose}>
            {t('dialog.close')}
          </Button>
          <Button
            disabled={busy || loading || ready.length === 0}
            onClick={() => void open()}
          >
            {t('dialog.open', { total: ready.length })}
          </Button>
        </>
      }
    >
      <ul className="space-y-6 text-sm">
        {apps.map((app, i) => {
          const query = queries[i]
          const data = query?.data
          const change = data?.change
          const read = (data?.runtimes ?? []).filter(
            (r) => r.targets.length > 0,
          )
          const seen = chosen[app]?.options ?? []
          const outdated = seen.length > read.length ? seen : read
          const product = change?.product ?? chosen[app]?.product
          const targets =
            outdated.find((r) => r.product === product)?.targets ?? []
          const outcome = outcomes[app]
          return (
            <li key={app} className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="font-medium break-all">{app}</h3>
                {outdated.length > 1 ? (
                  <NativeSelect
                    aria-label={t('dialog.product', { app })}
                    value={product ?? ''}
                    disabled={busy}
                    onChange={(event) => {
                      const next = event.target.value
                      setChosen((prev) => ({
                        ...prev,
                        [app]: { product: next, options: outdated },
                      }))
                    }}
                  >
                    {outdated.map((r) => (
                      <option key={r.product} value={r.product}>
                        {r.name} {r.cycle}
                      </option>
                    ))}
                  </NativeSelect>
                ) : null}
                {targets.length > 0 ? (
                  <NativeSelect
                    aria-label={t('dialog.version', { app })}
                    value={chosen[app]?.to ?? change?.to ?? ''}
                    disabled={busy}
                    onChange={(event) => {
                      const to = event.target.value
                      setChosen((prev) => ({
                        ...prev,
                        [app]: { product, to, options: outdated },
                      }))
                    }}
                  >
                    {targets.map((to) => (
                      <option key={to} value={to}>
                        {product} {to}
                      </option>
                    ))}
                  </NativeSelect>
                ) : null}
              </div>
              {query?.isPending ? (
                <p className="text-muted-foreground">{t('dialog.reading')}</p>
              ) : query?.isError ? (
                <LoadError
                  error={query.error}
                  onRetry={() => void query.refetch()}
                />
              ) : change ? (
                <ChangeView change={change} />
              ) : (
                <p className="text-muted-foreground">{t('dialog.nothing')}</p>
              )}
              {outcome?.pr ? (
                <a
                  role="status"
                  className="break-all underline"
                  href={outcome.pr.pull_request.url}
                  target="_blank"
                  rel="noreferrer"
                >
                  {outcome.pr.already_open
                    ? t('dialog.already', { branch: outcome.pr.branch })
                    : t('dialog.opened', {
                        number: outcome.pr.pull_request.number,
                      })}
                </a>
              ) : outcome?.error ? (
                <p role="alert" className="text-destructive">
                  {outcome.error}
                </p>
              ) : null}
            </li>
          )
        })}
      </ul>
    </ModalShell>
  )
}

// ref: 6578da7037ca
