import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { useAiSessions, useDeleteAiSession } from '../queries/aiAssistant'
import { formatAge } from '../lib/format'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'

// Lists every past session (GET /api/v1/ai/sessions) so one can be
// resumed or removed (DELETE .../sessions/{id}); the composer itself
// never browses history, it only ever has the one active session
// useAiChatSession owns. Suspense-backed (useAiSessions), so this must
// stay inside AiChatPanel's own boundary, never rendered standalone.
//
// Resume and delete are two separate menu items per session, not a
// button nested inside a menu item: every other DropdownMenuItem in
// this app (AppRowActions.tsx) is itself the clickable action, and
// nesting a second interactive control inside one would fight the
// menu's own click-to-select-and-close behavior.
export function AiChatHistoryMenu({
  activeSessionId,
  onResume,
}: Readonly<{
  activeSessionId: string | null
  onResume: (sessionId: string) => void
}>) {
  const { t } = useTranslation('panelCopy')
  const { data: sessions } = useAiSessions()
  const deleteSession = useDeleteAiSession()
  const tf = useActionFeedbackT()
  const [deleting, setDeleting] = useState<string | null>(null)

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          <RestoreGlassIcon size="1.4em" />
          {t('chat.history')}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {sessions.length === 0 ? (
            <div className="px-2 py-1.5 text-sm text-muted-foreground">
              {t('chat.noSessions')}
            </div>
          ) : (
            sessions.map((session, i) => (
              <div key={session.id}>
                {i > 0 ? <DropdownMenuSeparator /> : null}
                <DropdownMenuItem
                  onClick={() => {
                    onResume(session.id)
                  }}
                >
                  <RestoreGlassIcon size="1.4em" />
                  <span className="truncate">
                    {session.id === activeSessionId
                      ? t('chat.current')
                      : t('chat.resume')}{' '}
                    <span className="text-muted-foreground">
                      · {formatAge(session.updated_at)}
                    </span>
                  </span>
                </DropdownMenuItem>
                <DropdownMenuItem
                  className="text-destructive [&_svg]:text-destructive"
                  disabled={deleteSession.isPending}
                  onClick={() => {
                    deleteSession.reset()
                    setDeleting(session.id)
                  }}
                >
                  <TrashGlassIcon size="1.4em" />
                  {t('chat.delete')}
                </DropdownMenuItem>
              </div>
            ))
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {deleting === null ? null : (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setDeleting(null)
          }}
          title={t('chat.deleteTitle')}
          description={t('chat.deleteBody')}
          confirmLabel={t('chat.delete')}
          tone="destructive"
          pending={deleteSession.isPending}
          error={deleteSession.error?.message ?? null}
          onConfirm={() => {
            void deleteSession.mutateAsync(deleting).then(
              () => {
                setDeleting(null)
                toast.add({ title: tf('sessionDeleted'), type: 'success' })
              },
              () => {},
            )
          }}
        />
      )}
    </>
  )
}
