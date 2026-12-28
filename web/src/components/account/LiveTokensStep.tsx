import { useTranslation } from 'react-i18next'
import { useBulkRevoke } from '../../queries/tokenList'
import type { TokenResource } from '../../types/token'
import { Button } from '../ui/button'
import { toast } from '../ui/toast'

// A password change ends sessions, not tokens: show what still works.
export function LiveTokensStep({
  tokens,
  onDone,
}: {
  tokens: TokenResource[]
  onDone: () => void
}) {
  const { t } = useTranslation('settings')
  const revoke = useBulkRevoke()

  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        {t('accountPage.password.tokensBody')}
      </p>
      <ul className="max-h-48 divide-y divide-border overflow-y-auto rounded-lg border border-border">
        {tokens.map((token) => (
          <li key={token.id} className="px-3 py-2 text-sm break-all">
            {token.name}
          </li>
        ))}
      </ul>
      {revoke.error ? (
        <p role="alert" className="text-sm text-destructive">
          {revoke.error.message}
        </p>
      ) : null}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onDone}>
          {t('accountPage.password.tokensKeep')}
        </Button>
        <Button
          type="button"
          variant="destructive"
          disabled={revoke.isPending}
          onClick={() => {
            revoke.mutate(
              { ids: tokens.map((token) => token.id) },
              {
                onSuccess: () => {
                  toast.add({
                    title: t('accountPage.password.tokensRevoked'),
                    type: 'success',
                  })
                  onDone()
                },
              },
            )
          }}
        >
          {t('accountPage.password.tokensRevoke')}
        </Button>
      </div>
    </div>
  )
}

// ref: 6114950867c1
