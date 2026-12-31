import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import {
  classifyWritebackError,
  defaultBranchName,
  defaultCommitMessage,
  type WritebackFailure,
} from '@/lib/gitWriteback'
import {
  useWritebackCommit,
  writebackFileQueryOptions,
  type WritebackAuthor,
  type WritebackCommitResult,
  type WritebackSource,
} from '@/queries/gitWriteback'
import {
  HeldCard,
  NeedsAppCard,
  RefusedCard,
  ResultCard,
} from './WritebackStates'

export interface WritebackEditorProps {
  owner: string
  repo: string
  source: WritebackSource
  path: string
  author: WritebackAuthor | undefined
  onDone: () => void
}

// Keyed by repo and path by the parent, so every opened file starts clean.
export function WritebackEditor({
  owner,
  repo,
  source,
  path,
  author,
  onDone,
}: Readonly<WritebackEditorProps>) {
  const { t } = useTranslation('gitWriteback')
  const [base, setBase] = useState('')
  const file = useQuery(
    writebackFileQueryOptions(owner, repo, '', path, source),
  )
  const [edited, setEdited] = useState<string | null>(null)
  const [message, setMessage] = useState(() => defaultCommitMessage(path))
  const [seed] = useState(() => Date.now())
  const [branchEdit, setBranchEdit] = useState<string | null>(null)
  const branch =
    branchEdit ?? (author ? defaultBranchName(author.branch_prefix, seed) : '')
  const commit = useWritebackCommit(owner, repo, source)
  const [result, setResult] = useState<WritebackCommitResult | null>(null)
  const [held, setHeld] = useState(false)
  const [failure, setFailure] = useState<WritebackFailure | null>(null)

  const original = file.data?.content ?? ''
  const text = edited ?? original
  const changed = edited !== null && edited !== original
  const branchInvalid = failure?.kind === 'refused' && failure.branchField
  const canSubmit =
    file.isSuccess && changed && message.trim() !== '' && branch.trim() !== ''

  const submit = (openPR: boolean) => {
    setFailure(null)
    setHeld(false)
    commit.mutate(
      {
        base,
        branch: branch.trim(),
        message: message.trim(),
        changes: [{ path, content: text }],
        open_pr: openPR,
        pr_title: openPR ? (message.trim().split('\n')[0] ?? '') : '',
        pr_body: '',
      },
      {
        onSuccess: (out) => {
          if (out.kind === 'held') setHeld(true)
          else setResult(out.result)
        },
        onError: (err) => setFailure(classifyWritebackError(err)),
      },
    )
  }

  if (file.isLoading) {
    return <Skeleton className="h-64 w-full" aria-label={t('file.loading')} />
  }
  if (file.isError) {
    const failed = classifyWritebackError(file.error)
    return (
      <div data-testid="writeback-file-error">
        <LoadError
          title={
            failed.kind === 'not-found'
              ? t('file.notFound')
              : failed.kind === 'refused'
                ? t('file.loadFailed')
                : undefined
          }
          error={file.error}
          onRetry={() => void file.refetch()}
        />
      </div>
    )
  }
  if (result) return <ResultCard result={result} onAnother={onDone} />

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (canSubmit) submit(true)
      }}
    >
      <div className="flex items-center justify-between gap-2 text-sm">
        <code className="truncate">{path}</code>
        <span className="text-xs text-muted-foreground" aria-live="polite">
          {changed ? t('file.changed') : t('file.unchanged')}
        </span>
      </div>
      <Label htmlFor="writeback-content" className="sr-only">
        {t('file.contentLabel')}
      </Label>
      <Textarea
        id="writeback-content"
        value={text}
        onChange={(e) => setEdited(e.target.value)}
        spellCheck={false}
        className="min-h-64 font-mono text-xs"
      />
      <div className="grid gap-2 sm:grid-cols-[2fr_1.5fr_1fr]">
        <div className="space-y-1">
          <Label htmlFor="writeback-message">{t('form.message')}</Label>
          <Input
            id="writeback-message"
            value={message}
            onChange={(e) => setMessage(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="writeback-branch">{t('form.branch')}</Label>
          <Input
            id="writeback-branch"
            value={branch}
            onChange={(e) => setBranchEdit(e.target.value)}
            aria-invalid={branchInvalid || undefined}
            className="font-mono"
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="writeback-base">{t('form.base')}</Label>
          <Input
            id="writeback-base"
            value={base}
            placeholder={t('form.basePlaceholder')}
            title={t('form.baseHint')}
            onChange={(e) => setBase(e.target.value)}
            className="font-mono"
          />
        </div>
      </div>
      {author ? (
        <p className="text-xs text-muted-foreground">
          {t('form.author', {
            name: author.author.name,
            email: author.author.email,
          })}{' '}
          {t('form.limits', {
            files: author.max_files,
            bytes: author.max_file_bytes,
          })}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="submit"
          size="sm"
          disabled={!canSubmit}
          loading={commit.isPending}
        >
          {commit.isPending ? t('form.committing') : t('form.commitPr')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!canSubmit || commit.isPending}
          onClick={() => submit(false)}
        >
          {t('form.commitOnly')}
        </Button>
      </div>
      {held ? <HeldCard /> : null}
      {failure?.kind === 'needs-app' ? (
        <NeedsAppCard provider={source.provider} message={failure.message} />
      ) : null}
      {failure?.kind === 'refused' ? <RefusedCard failure={failure} /> : null}
      {failure?.kind === 'not-found' || failure?.kind === 'error' ? (
        <Alert variant="danger">
          <p className="font-medium">{t('error.title')}</p>
          <p>{failure.message}</p>
        </Alert>
      ) : null}
    </form>
  )
}
