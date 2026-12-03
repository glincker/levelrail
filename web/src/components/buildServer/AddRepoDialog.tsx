import { Suspense, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { toast } from '@/components/ui/toast'
import { suggestRepoName } from '../../lib/ciRepoName'
import { emptyForm } from '../../lib/gitSourceForm'
import { useAddCIRepo } from '../../queries/ciRepos'
import {
  GitRepoSourcePicker,
  type GitRepoSourceValue,
} from '../GitRepoSourcePicker'
import { GitSourceJustConnected } from '../GitSourceJustConnected'

// Mounted only while open, so the picked token is dropped with the component.
export function AddRepoDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('pipelines')
  const add = useAddCIRepo()
  const [source, setSource] = useState<GitRepoSourceValue | null>(null)
  const [typedName, setTypedName] = useState<string | null>(null)
  const name = typedName ?? suggestRepoName(source?.repoUrl ?? '')
  const ready = Boolean(source?.repoUrl.trim()) && name.trim() !== ''

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!source || !ready) return
    const form = {
      ...emptyForm(),
      repoUrl: source.repoUrl,
      branch: source.branch,
      token: source.token ?? '',
      providerRef: source.providerRef,
    }
    add.mutate(
      { name: name.trim(), form },
      {
        onSuccess: (result) => {
          toast.add({
            title:
              result.found === null
                ? t('buildServer.addedNoSync')
                : t('buildServer.added', { count: result.found }),
            type: 'success',
          })
          // A manual hook secret is shown once, so the dialog stays open.
          if (result.autoRegistered) onClose()
        },
      },
    )
  }

  return (
    <Dialog open onOpenChange={(open) => (open ? undefined : onClose())}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('buildServer.add')}</DialogTitle>
          <DialogDescription>{t('buildServer.addHint')}</DialogDescription>
        </DialogHeader>
        {add.data ? (
          <GitSourceJustConnected
            resource={add.data.resource}
            autoRegistered={add.data.autoRegistered}
            webhookError={add.data.webhookError}
            onDone={onClose}
          />
        ) : (
          <form onSubmit={submit} className="space-y-3">
            <Suspense fallback={<ListSkeleton />}>
              <GitRepoSourcePicker
                disabled={add.isPending}
                onSelect={setSource}
              />
            </Suspense>
            <div className="flex flex-wrap items-end gap-3">
              <div className="min-w-48 flex-1 space-y-1">
                <Label htmlFor="ci-repo-name">{t('buildServer.name')}</Label>
                <Input
                  id="ci-repo-name"
                  value={name}
                  disabled={add.isPending}
                  onChange={(e) => setTypedName(e.target.value)}
                />
              </div>
              <Button type="submit" disabled={!ready || add.isPending}>
                {add.isPending ? t('buildServer.adding') : t('buildServer.add')}
              </Button>
            </div>
            {add.error ? (
              <Alert variant="destructive">
                <AlertDescription>{add.error.message}</AlertDescription>
              </Alert>
            ) : null}
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}

// ref: 1c2b2b9a5492
