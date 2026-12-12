import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation } from '@tanstack/react-query'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { exportAppToGit, repoFromUrl } from '../../queries/gitExport'

export function ExportToGitDialog({
  app,
  repoUrl,
  open,
  onOpenChange,
}: {
  app: string
  repoUrl?: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('gitWriteback')
  const [repo, setRepo] = useState(repoFromUrl(repoUrl))
  const [path, setPath] = useState('levelrail.yaml')
  const [driftOnly, setDriftOnly] = useState(true)
  const [openPr, setOpenPr] = useState(true)
  const run = useMutation({
    mutationFn: () =>
      exportAppToGit(app, {
        repo,
        path,
        drift_only: driftOnly,
        open_pr: openPr,
      }),
  })
  const res = run.data
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('export.title', { name: app })}</DialogTitle>
          <DialogDescription>{t('export.description')}</DialogDescription>
        </DialogHeader>
        <Field>
          <FieldLabel>{t('export.repo')}</FieldLabel>
          <Input
            value={repo}
            onChange={(e) => {
              setRepo(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel>{t('export.path')}</FieldLabel>
          <Input
            value={path}
            onChange={(e) => {
              setPath(e.target.value)
            }}
          />
        </Field>
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={driftOnly}
            onCheckedChange={(v) => {
              setDriftOnly(v === true)
            }}
          />
          {t('export.driftOnly')}
        </label>
        {driftOnly ? null : (
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={openPr}
              onCheckedChange={(v) => {
                setOpenPr(v === true)
              }}
            />
            {t('export.openPr')}
          </label>
        )}
        {run.error ? (
          <p role="alert" className="text-sm text-tone-danger">
            {run.error.message}
          </p>
        ) : null}
        {res ? (
          <div role="status" className="space-y-1 text-sm">
            <p>{t(`export.state.${res.drift.state}`)}</p>
            {res.commit ? (
              <p>
                {t('export.committed', {
                  sha: res.commit.commit_sha.slice(0, 7),
                  branch: res.commit.branch,
                })}
                {res.commit.pull_request ? (
                  <>
                    {' '}
                    <a
                      className="underline"
                      href={res.commit.pull_request.url}
                      target="_blank"
                      rel="noreferrer"
                    >
                      #{res.commit.pull_request.number}
                    </a>
                  </>
                ) : null}
              </p>
            ) : null}
            {!res.changed && !driftOnly ? <p>{t('export.nothing')}</p> : null}
          </div>
        ) : null}
        <DialogFooter>
          <Button
            disabled={run.isPending || !/^[^/\s]+\/[^/\s]+$/.test(repo)}
            onClick={() => {
              run.mutate()
            }}
          >
            {driftOnly ? t('export.compare') : t('export.run')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// ref: ad5f28fd7785
