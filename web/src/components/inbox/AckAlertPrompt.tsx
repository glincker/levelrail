import { useRouter, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useInbox, useMarkInboxRead } from '../../queries/inbox'
import { TruncatedText } from '@/components/ui/TruncatedText'

/** Confirm step behind the push "Acknowledge" action; nothing is written until the click. */
export function AckAlertPrompt() {
  const ruleId = useRouterState({
    select: (s) => new URLSearchParams(s.location.searchStr).get('ack'),
  })
  return ruleId ? <AckConfirm ruleId={ruleId} /> : null
}

function AckConfirm({ ruleId }: Readonly<{ ruleId: string }>) {
  const { t } = useTranslation('inbox')
  const router = useRouter()
  const inbox = useInbox(true)
  const mark = useMarkInboxRead()
  const found = (inbox.data?.pages.flat() ?? []).filter(
    (i) => i.rule_id === ruleId && !i.read,
  )
  const ids = found.flatMap((i) => [i.id, ...(i.repeat_ids ?? [])])
  const close = () => {
    router.history.replace(router.state.location.pathname)
  }

  let message: string
  if (inbox.isPending) message = t('ack.checking')
  else if (inbox.isError) message = t('ack.loadError')
  else if (ids.length === 0) message = t('ack.none')
  else message = t('ack.body', { count: ids.length })

  return (
    <section
      aria-labelledby="ack-alert-title"
      className="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-4"
    >
      <div className="min-w-0 flex-1 basis-64 space-y-1">
        <h2 id="ack-alert-title" className="text-sm font-medium">
          {t('ack.title')}
        </h2>
        {found[0] ? (
          <TruncatedText
            as="p"
            text={found[0].rule_name}
            className="truncate text-sm"
          />
        ) : null}
        <p aria-live="polite" className="text-sm text-muted-foreground">
          {message}
        </p>
      </div>
      {ids.length > 0 ? (
        <Button
          size="sm"
          disabled={mark.isPending}
          onClick={() => {
            mark.mutate(
              { ids },
              {
                onSuccess: () => {
                  toast.add({ title: t('ack.done'), type: 'success' })
                  close()
                },
                onError: () => {
                  toast.add({ title: t('ack.failed'), type: 'error' })
                },
              },
            )
          }}
        >
          {t('ack.confirm')}
        </Button>
      ) : null}
      <Button size="sm" variant="ghost" onClick={close}>
        {t(ids.length > 0 ? 'ack.later' : 'ack.close')}
      </Button>
    </section>
  )
}

// ref: 6546fce82874
