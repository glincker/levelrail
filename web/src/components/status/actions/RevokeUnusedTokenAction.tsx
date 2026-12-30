import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useIsRoot } from '@/hooks/useIsRoot'
import { revokeToken, tokenKeys } from '@/queries/tokens'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RevokeUnusedTokenAction({ feed }: FixActionProps) {
  // The item id ends in the token id, names can repeat.
  const parts = feed.id.split(':')
  const id = parts.length > 1 ? (parts.at(-1) ?? '') : ''
  return useIsRoot() && id !== '' ? (
    <Revoke id={id} name={feed.params?.name ?? feed.subject} />
  ) : null
}

function Revoke({ id, name }: Readonly<{ id: string; name: string }>) {
  const { t } = useTranslation('statusFix')
  const queryClient = useQueryClient()
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  const revoke = useMutation({
    meta: { errorToast: false },
    mutationFn: () => revokeToken(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
      setOpen(false)
      refresh()
    },
  })
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={revoke.isSuccess}
        aria-label={t('unusedToken.label', { name })}
        onClick={() => {
          revoke.reset()
          setOpen(true)
        }}
      >
        {t('unusedToken.button')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('unusedToken.confirmTitle', { name })}
        description={t('unusedToken.confirmBody', { id })}
        confirmLabel={t('unusedToken.button')}
        pending={revoke.isPending}
        error={revoke.error?.message}
        onConfirm={() => {
          revoke.mutate()
        }}
      />
    </>
  )
}

// ref: 1601ce2ffade
