import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { appUrlsKeys } from '../../queries/appUrls'
import { autoHostQueryOptions, useSetAutoHost } from '../../queries/certBudget'

interface TemporaryAddressProps {
  appName: string
  /** The address shown above is the automatic one. */
  temporary: boolean
  /** The app's own domain is shown, so the automatic name does not apply. */
  ownDomain: boolean
}

/** State and actions of the automatic address: replace, remove or turn on. */
export function TemporaryAddress({
  appName,
  temporary,
  ownDomain,
}: TemporaryAddressProps) {
  const { t } = useTranslation('appAccess')
  const queryClient = useQueryClient()
  const { data } = useQuery(autoHostQueryOptions(appName))
  const save = useSetAutoHost()
  const [confirming, setConfirming] = useState(false)
  const off = data?.enabled === false && !ownDomain
  if (!temporary && !off) return null

  const set = (enabled: boolean) =>
    save.mutate(
      { app: appName, enabled },
      {
        onSuccess: () => {
          setConfirming(false)
          void queryClient.invalidateQueries({
            queryKey: appUrlsKeys.detail(appName),
          })
        },
      },
    )

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Badge variant={off ? 'muted' : 'warning'}>
        {off ? t('temporary.off') : t('temporary.badge')}
      </Badge>
      {off ? (
        <Button
          size="sm"
          variant="outline"
          disabled={save.isPending}
          onClick={() => set(true)}
        >
          {t('temporary.turnOn')}
        </Button>
      ) : (
        <>
          <Link
            to="/apps/$name/domains"
            params={{ name: appName }}
            className={buttonVariants({ size: 'sm', variant: 'outline' })}
          >
            {t('temporary.useDomain')}
          </Link>
          <Button size="sm" variant="ghost" onClick={() => setConfirming(true)}>
            {t('temporary.remove')}
          </Button>
        </>
      )}
      {off && save.error ? (
        <span role="alert" className="text-xs text-destructive">
          {save.error.message}
        </span>
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('temporary.confirmTitle')}
        description={t('temporary.confirmText')}
        confirmLabel={t('temporary.remove')}
        pendingLabel={t('temporary.removing')}
        tone="destructive"
        pending={save.isPending}
        error={save.error?.message ?? null}
        onConfirm={() => set(false)}
      />
    </div>
  )
}

// ref: 78d6acc502ca
