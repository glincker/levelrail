import { ApiError } from '@/lib/apiError'
import { LoadError } from '@/components/LoadError'
import {
  lazy,
  Suspense,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import { appKeys } from '../../queries/apps'
import {
  fetchUnsavedData,
  unsavedDataKeys,
  useGiveUpFiles,
  useKeepFiles,
  useUnsavedData,
  type UnsavedData,
} from '../../queries/unsavedData'
import { FolderFacts } from './FolderFacts'
import { KeepRunStatus } from './KeepRunStatus'
import { sizeText, whereText } from './unsavedText'

const KeepFilesDialog = lazy(() => import('./KeepFilesDialog'))

/** Files the next deploy deletes, with the one button that keeps them. */
export default function UnsavedDataCard({ appName }: { appName: string }) {
  const { t } = useTranslation('unsavedData')
  const client = useQueryClient()
  const unsaved = useUnsavedData(appName)
  const data = unsaved.data
  const [open, setOpen] = useState(false)
  const again = useMutation({
    mutationFn: () => fetchUnsavedData(appName, true),
    onSuccess: (fresh) => {
      client.setQueryData(unsavedDataKeys.app(appName), fresh)
    },
  })

  // The volumes around this card are stale once a copy this page watched ends.
  const state = data?.run?.state
  const before = useRef(state)
  useEffect(() => {
    if (before.current === 'running' && state !== 'running') {
      void client.invalidateQueries({ queryKey: appKeys.detail(appName) })
    }
    before.current = state
  }, [state, client, appName])

  if (
    unsaved.isError &&
    !data &&
    !(
      unsaved.error instanceof ApiError &&
      [403, 404, 501].includes(unsaved.error.status)
    )
  ) {
    return (
      <LoadError error={unsaved.error} onRetry={() => void unsaved.refetch()} />
    )
  }
  if (!data?.status) return null
  const found = data.status === 'found'
  if (data.status === 'none' && !data.run && !open) return null

  const checkAgain = (
    <Button
      type="button"
      size="sm"
      variant="ghost"
      disabled={again.isPending}
      onClick={() => again.mutate()}
    >
      {again.isPending ? t('card.checking') : t('card.checkAgain')}
    </Button>
  )
  const dialog = open ? (
    <Suspense fallback={null}>
      <KeepFilesDialog data={data} onClose={() => setOpen(false)} />
    </Suspense>
  ) : null

  if (!found && !data.run) {
    return (
      <>
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          <p className="break-words">
            <QuietResult data={data} />
          </p>
          {checkAgain}
        </div>
        {dialog}
      </>
    )
  }

  const all = [...(data.folders ?? []), ...(data.blocked ?? [])]
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {found ? (
            <TriangleAlertGlassIcon
              aria-hidden="true"
              className="size-5 text-tone-warning"
            />
          ) : null}
          {found ? t('card.title') : t('card.lastCopy')}
        </CardTitle>
        {found ? (
          <CardDescription>
            {t('card.summary', {
              app: data.app,
              size: sizeText(t, data.bytes, data.at_least),
              where: whereText(t, all),
            })}
          </CardDescription>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-4">
        {data.run ? <KeepRunStatus app={data.app} run={data.run} /> : null}
        {data.run?.state === 'stopped' ? <StartAgain data={data} /> : null}
        {found ? (
          <ul className="space-y-3">
            {all.map((f) => (
              <li key={f.path} className="flex">
                <FolderFacts folder={f} />
              </li>
            ))}
          </ul>
        ) : null}
        {found && data.run?.state !== 'running' ? (
          <FoundActions
            data={data}
            onKeep={() => setOpen(true)}
            checkAgain={checkAgain}
          />
        ) : null}
        {again.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {again.error.message}
          </p>
        ) : null}
        {dialog}
      </CardContent>
    </Card>
  )
}

/** A result without a folder to keep. It never reads as an all clear when files were left out. */
function QuietResult({ data }: { data: UnsavedData }) {
  const { t } = useTranslation('unsavedData')
  if (data.status === 'incomplete') return t('card.incomplete')
  if (data.status === 'set_aside') {
    return t('card.setAside', {
      files: data.aside_files ?? 0,
      where: (data.aside_in ?? []).join(', '),
    })
  }
  return t(`notChecked.${data.code ?? 'unreadable'}`, {
    defaultValue: t('notChecked.unreadable'),
  })
}

function FoundActions({
  data,
  onKeep,
  checkAgain,
}: {
  data: UnsavedData
  onKeep: () => void
  checkAgain: ReactNode
}) {
  const { t } = useTranslation('unsavedData')
  return (
    <div className="flex flex-wrap items-center gap-2">
      {data.can_keep ? (
        <RoleGate ability="write:sensitive">
          <Button type="button" size="sm" onClick={onKeep}>
            {t('card.keep')}
          </Button>
        </RoleGate>
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('card.refused', { why: data.refused ?? '' })}
        </p>
      )}
      {checkAgain}
    </div>
  )
}

/** Finishes or undoes a copy that left the app held. Giving the files up is only offered when neither works. */
function StartAgain({ data }: { data: UnsavedData }) {
  const { t } = useTranslation('unsavedData')
  const keep = useKeepFiles(data.app)
  const giveUp = useGiveUpFiles(data.app)
  const [asking, setAsking] = useState(false)
  const hash = data.give_up_hash
  return (
    <div className="space-y-2">
      <RoleGate ability="write:sensitive">
        <Button
          type="button"
          size="sm"
          disabled={keep.isPending}
          onClick={() => keep.mutate(null)}
        >
          {t('card.startAgain')}
        </Button>
      </RoleGate>
      {hash ? (
        <RoleGate ability="write:sensitive">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setAsking(true)}
          >
            {t('giveUp.button')}
          </Button>
        </RoleGate>
      ) : null}
      {keep.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{keep.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {hash ? (
        <ConfirmDialog
          open={asking}
          onOpenChange={setAsking}
          title={t('giveUp.title')}
          description={t('giveUp.text')}
          confirmLabel={t('giveUp.button')}
          tone="destructive"
          focusCancel
          pending={giveUp.isPending}
          error={giveUp.error?.message}
          onConfirm={() =>
            giveUp.mutate(hash, { onSuccess: () => setAsking(false) })
          }
        >
          {data.run?.message ? (
            <p className="break-words text-sm">{data.run.message}</p>
          ) : null}
        </ConfirmDialog>
      ) : null}
    </div>
  )
}

// ref: 50aa82e83969
