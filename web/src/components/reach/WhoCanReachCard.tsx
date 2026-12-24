import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  GlobeGlassIcon,
  HouseGlassIcon,
  ListChecksGlassIcon,
  LockGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  useAppReach,
  useUndoReach,
  type AppReach,
  type ReachPreset,
  type ReachRequest,
} from '../../queries/appReach'
import { ReachPresetDialog } from './ReachPresetDialog'
import { ReachRows } from './ReachRows'

const PRESETS: { id: ReachPreset; icon: typeof GlobeGlassIcon }[] = [
  { id: 'public', icon: GlobeGlassIcon },
  { id: 'local', icon: HouseGlassIcon },
  { id: 'addresses', icon: ListChecksGlassIcon },
  { id: 'login', icon: LockGlassIcon },
]

function summaryKey(d: AppReach): string {
  if (d.domains.length === 0 && d.ports.length === 0) return 'summary.none'
  if (d.local_instance && d.reach === 'machine') return 'summary.localInstance'
  if (d.reach === 'internet' && d.behind_nat) return 'summary.behindNat'
  return `summary.${d.reach}`
}

/** Who can open this app, address by address, with one click presets. */
export function WhoCanReachCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appReach')
  const { data, isError, refetch } = useAppReach(appName)
  const undo = useUndoReach(appName)
  const [preset, setPreset] = useState<ReachPreset | null>(null)
  const [undoTo, setUndoTo] = useState<ReachRequest | null>(null)

  const runUndo = (req: ReachRequest) =>
    undo.mutate(req, {
      onSuccess: () => {
        setUndoTo(null)
        toast.add({ title: t('undone'), type: 'success' })
      },
      onError: (e) =>
        toast.add({
          title: t(`blocked.${e.message}`, { defaultValue: e.message }),
          type: 'error',
        }),
    })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ShieldCheckGlassIcon className="size-5" aria-hidden />
          {t('title')}
        </CardTitle>
        <CardDescription aria-live="polite">
          {data ? t(summaryKey(data)) : t('description')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {isError ? (
          <Alert variant="destructive">
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {t('loadError')}
              <Button
                size="sm"
                variant="outline"
                onClick={() => void refetch()}
              >
                {t('retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : !data ? (
          <Skeleton className="h-24 w-full" aria-hidden="true" />
        ) : (
          <>
            <div
              role="group"
              aria-label={t('presets')}
              className="grid grid-cols-2 gap-2 lg:grid-cols-4"
            >
              {PRESETS.map(({ id, icon: Icon }) => (
                <button
                  key={id}
                  type="button"
                  aria-pressed={data.current.preset === id}
                  data-selected={data.current.preset === id}
                  onClick={() => setPreset(id)}
                  className="glinr-lift flex items-center gap-2 p-3 text-left text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-(--glinr-accent-ring)"
                >
                  <Icon className="size-4 shrink-0" aria-hidden />
                  {t(`preset.${id}.title`)}
                </button>
              ))}
            </div>
            <ReachRows domains={data.domains} ports={data.ports} />
            {undoTo ? (
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="text-muted-foreground">{t('applied')}</span>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={undo.isPending}
                  onClick={() => runUndo(undoTo)}
                >
                  {t('undo')}
                </Button>
              </div>
            ) : null}
          </>
        )}
      </CardContent>
      {preset && data ? (
        <ReachPresetDialog
          key={preset}
          appName={appName}
          preset={preset}
          current={data.current}
          onClose={() => setPreset(null)}
          onApplied={(req) => {
            setPreset(null)
            setUndoTo(req)
            toast.add({ title: t('applied'), type: 'success' })
          }}
        />
      ) : null}
    </Card>
  )
}
