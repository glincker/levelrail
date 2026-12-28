import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { attentionFeedQueryOptions } from '@/queries/attentionFeed'
import { revokeToken, tokenKeys, tokenListQueryOptions } from '@/queries/tokens'
import type { TokenResource } from '@/types/token'
import { useRefreshFeed } from './useRefreshFeed'

// Names can repeat, so a name used by a recently used token keeps all of them.
function removable(tokens: TokenResource[], inUse: Set<string>, now: number) {
  return tokens.filter(
    (token) =>
      !token.revoked_at &&
      !!token.expires_at &&
      Date.parse(token.expires_at) <= now &&
      // Platform tokens rotate themselves.
      !(token.scope?.team_id === 'system' && !token.agent) &&
      !inUse.has(token.name),
  )
}

export function RemoveExpiredTokensAction() {
  const { t } = useTranslation('statusFix')
  const isRoot = useIsRoot()
  const [open, setOpen] = useState(false)
  if (!isRoot) return null
  return (
    <>
      <Button
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('tokens.button')}
      </Button>
      {open ? (
        <RemoveDialog
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </>
  )
}

function RemoveDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('statusFix')
  const queryClient = useQueryClient()
  const refresh = useRefreshFeed()
  const list = useQuery(tokenListQueryOptions())
  const feed = useQuery(attentionFeedQueryOptions())
  const [now] = useState(() => Date.now())
  const inUse = new Set(
    (feed.data ?? [])
      .filter((i) => i.kind === 'token_expired_in_use')
      .flatMap((i) => (i.params?.names ?? '').split(',')),
  )
  const expired = removable(list.data ?? [], inUse, now)

  const remove = useMutation({
    meta: { errorToast: false },
    mutationFn: async (tokens: TokenResource[]) => {
      const failed: string[] = []
      for (const token of tokens) {
        try {
          await revokeToken(token.id)
        } catch (err) {
          failed.push(
            `${token.name} (${err instanceof Error ? err.message : ''})`,
          )
        }
      }
      void queryClient.invalidateQueries({ queryKey: tokenKeys.list() })
      refresh()
      if (failed.length > 0) {
        throw new Error(
          t('tokens.failed', {
            removed: tokens.length - failed.length,
            names: failed.join(', '),
          }),
        )
      }
      return tokens.length
    },
    onSuccess: (count) => {
      toast.add({ title: t('tokens.removed', { count }), type: 'success' })
      onClose()
    },
  })

  return (
    <ConfirmDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      tone="destructive"
      title={t('tokens.confirmTitle')}
      description={t('tokens.confirmBody')}
      confirmLabel={t('tokens.button')}
      pending={remove.isPending}
      confirmDisabled={expired.length === 0 || !list.data || !feed.data}
      error={
        remove.error?.message ??
        list.error?.message ??
        feed.error?.message ??
        null
      }
      onConfirm={() => {
        remove.mutate(expired)
      }}
    >
      <ul className="max-h-48 space-y-1 overflow-y-auto text-sm">
        {expired.map((token) => (
          <li key={token.id} className="break-all">
            {token.name}
          </li>
        ))}
      </ul>
    </ConfirmDialog>
  )
}

// ref: 64b78de529c5
