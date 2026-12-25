import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  RotateCwGlassIcon,
  TriangleAlertGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useAppAddresses,
  useCheckAppAddresses,
  type AddressFinding,
  type AddressScope,
} from '../../queries/appAddresses'
import { useFindingText } from './findingText'

const FixAddressDialog = lazy(() => import('./FixAddressDialog'))

/** ConnectionsCard lists variables that call a wrong app address. It renders nothing when there are none. */
export default function ConnectionsCard(scope: AddressScope) {
  const { t } = useTranslation('appAddresses')
  const list = useAppAddresses(scope)
  const check = useCheckAppAddresses(scope)
  const { problem, noFix } = useFindingText()
  const [fixing, setFixing] = useState<AddressFinding | null>(null)

  const findings = list.data?.findings ?? []
  const notChecked = list.data?.not_checked ?? []
  if (findings.length === 0) return null

  const onCheck = () => {
    check.mutate(undefined, {
      onError: (err) => {
        toast.add({ title: err.message, type: 'error' })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center justify-between gap-2">
          <span className="flex items-center gap-2">
            <WrenchGlassIcon className="size-5" aria-hidden />
            {t('title')}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={onCheck}
            disabled={check.isPending}
          >
            <RotateCwGlassIcon size="1.4em" aria-hidden />
            {t('check')}
          </Button>
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="divide-y">
          {findings.map((f) => (
            <li
              key={f.id}
              className="flex flex-wrap items-center justify-between gap-2 py-2"
            >
              <div className="min-w-0 flex-1 space-y-1">
                <p className="flex items-start gap-2 text-sm">
                  <TriangleAlertGlassIcon
                    className={
                      f.severity === 'error'
                        ? 'size-5 shrink-0 text-destructive'
                        : 'size-5 shrink-0 text-muted-foreground'
                    }
                    aria-hidden
                  />
                  <span className="min-w-0 break-words">{problem(f)}</span>
                </p>
                {f.check ? (
                  <Badge variant="outline">{t(`checks.${f.check}`)}</Badge>
                ) : null}
              </div>
              {f.fixable ? (
                <Button size="sm" onClick={() => setFixing(f)}>
                  {t('fix')}
                </Button>
              ) : (
                <span className="text-xs text-muted-foreground">
                  {noFix(f.no_fix)}
                </span>
              )}
            </li>
          ))}
          {notChecked.map((n) => (
            <li
              key={`${n.app}:${n.key}`}
              className="py-2 text-sm text-muted-foreground"
            >
              {t('notReadable', { app: n.app, key: n.key })}
            </li>
          ))}
        </ul>
        {fixing ? (
          <Suspense fallback={null}>
            <FixAddressDialog
              finding={fixing}
              onClose={() => setFixing(null)}
            />
          </Suspense>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: d2cf536edbb2
