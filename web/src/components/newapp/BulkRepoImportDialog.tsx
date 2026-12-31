import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import {
  REPO_BULK_MAX,
  useRepoBulkImport,
  type RepoBulkEntry,
  type RepoBulkResult,
} from '../../queries/repoBulkImport'

// The server's message when the app exists but its repository did not connect;
// sending that entry again would create a second app.
const HALF_CREATED = 'the app was created'

function parseLines(text: string): RepoBulkEntry[] {
  return text
    .split('\n')
    .map((line) => line.trim().split(/\s+/))
    .filter(([url]) => url)
    .map(([repo_url = '', branch = 'main']) => ({ repo_url, branch }))
}

const keyOf = (e: { repo_url: string; branch: string }) =>
  `${e.repo_url} ${e.branch}`

export default function BulkRepoImportDialog({
  onOpenChange,
}: {
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('newApp')
  const run = useRepoBulkImport()
  const [text, setText] = useState('')
  const [deploy, setDeploy] = useState(true)
  const [results, setResults] = useState<RepoBulkResult[]>([])
  const [created, setCreated] = useState(false)
  const [edits, setEdits] = useState<
    Record<string, { name?: string; port?: string }>
  >({})

  const entries = parseLines(text)
  const tooMany = entries.length > REPO_BULK_MAX
  const retryable = results.filter(
    (r) => r.status === 'failed' && !r.message?.startsWith(HALF_CREATED),
  )

  const withEdits = (e: RepoBulkEntry): RepoBulkEntry => {
    const edit = edits[keyOf(e)]
    return {
      ...e,
      name: edit?.name?.trim() || e.name,
      port: Number(edit?.port) || e.port,
    }
  }

  const send = (repos: RepoBulkEntry[], dryRun: boolean) => {
    run.mutate(
      { repos: repos.map(withEdits), dry_run: dryRun, deploy },
      {
        onSuccess: (out) => {
          // A retry replaces only the rows it sent.
          const next = new Map(out.results.map((r) => [keyOf(r), r]))
          setResults((prev) =>
            prev.length === 0
              ? out.results
              : prev.map((r) => next.get(keyOf(r)) ?? r),
          )
          if (!dryRun) setCreated(true)
        },
      },
    )
  }

  const reset = (value: string) => {
    setText(value)
    setResults([])
    setCreated(false)
  }

  return (
    <ModalShell
      open
      onOpenChange={onOpenChange}
      size="lg"
      title={t('bulk.title')}
      subtitle={t('bulk.hint', { max: REPO_BULK_MAX })}
      focusBody
    >
      <div className="grid gap-3 text-sm">
        <label className="block">
          {t('bulk.repos')}
          <Textarea
            className="mt-1 font-mono"
            rows={5}
            value={text}
            disabled={run.isPending}
            placeholder="https://github.com/org/repo main"
            onChange={(e) => reset(e.target.value)}
          />
        </label>
        {tooMany ? (
          <p role="alert" className="text-destructive">
            {t('bulk.tooMany', { max: REPO_BULK_MAX })}
          </p>
        ) : null}
        <label className="inline-flex items-center gap-2">
          <Checkbox
            checked={deploy}
            onCheckedChange={(on) => setDeploy(on === true)}
          />
          {t('bulk.deploy')}
        </label>
        {results.length > 0 ? (
          <ul aria-live="polite" className="space-y-2">
            {results.map((r) => (
              <li
                key={keyOf(r)}
                className="space-y-1 rounded-lg border border-border p-2"
              >
                <p className="font-mono text-xs break-all">
                  {r.repo_url} ({r.branch})
                </p>
                <p
                  className={
                    r.status === 'failed' ? 'text-destructive' : undefined
                  }
                >
                  {t(`bulk.status.${r.status}`)}
                  {r.name ? `: ${r.name}` : ''}
                  {r.port ? ` · ${t('bulk.port')} ${r.port}` : ''}
                  {r.build_type ? ` · ${r.build_type}` : ''}
                </p>
                {r.message ? (
                  <p className="break-words text-muted-foreground">
                    {r.message}
                  </p>
                ) : null}
                {r.name &&
                (r.status === 'created' ||
                  r.message?.startsWith(HALF_CREATED)) ? (
                  <Link
                    to="/apps/$name"
                    params={{ name: r.name }}
                    className="underline underline-offset-4"
                  >
                    {t('bulk.open')}
                  </Link>
                ) : null}
                {retryable.includes(r) ? (
                  <div className="flex flex-wrap gap-2">
                    <Input
                      className="w-48"
                      aria-label={t('bulk.name')}
                      placeholder={t('bulk.name')}
                      value={edits[keyOf(r)]?.name ?? ''}
                      onChange={(e) =>
                        setEdits((cur) => ({
                          ...cur,
                          [keyOf(r)]: {
                            ...cur[keyOf(r)],
                            name: e.target.value,
                          },
                        }))
                      }
                    />
                    <Input
                      className="w-28"
                      type="number"
                      min={1}
                      aria-label={t('bulk.port')}
                      placeholder={t('bulk.port')}
                      value={edits[keyOf(r)]?.port ?? ''}
                      onChange={(e) =>
                        setEdits((cur) => ({
                          ...cur,
                          [keyOf(r)]: {
                            ...cur[keyOf(r)],
                            port: e.target.value,
                          },
                        }))
                      }
                    />
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {run.error ? (
          <p role="alert" className="text-destructive">
            {run.error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          onClick={() => onOpenChange(false)}
        >
          {t('bulk.close')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={entries.length === 0 || tooMany || run.isPending || created}
          onClick={() => {
            setResults([])
            send(entries, true)
          }}
        >
          {t('bulk.check')}
        </Button>
        {created ? (
          <Button
            type="button"
            disabled={retryable.length === 0 || run.isPending}
            onClick={() => send(retryable, false)}
          >
            {t('bulk.retry')}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={entries.length === 0 || tooMany || run.isPending}
            onClick={() => send(entries, false)}
          >
            {t('bulk.create')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: b5044bcc487b
