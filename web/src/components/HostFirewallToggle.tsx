import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { CodeBlock } from '@/components/ui/code-block'
import { toast } from '@/components/ui/toast'
import { useHostFirewall, useSetHostFirewall } from '../queries/hostFirewall'

/** HostFirewallToggle is the one place the firewall is switched: it previews the exact commands and only runs them after Confirm. */
export function HostFirewallToggle() {
  const { t } = useTranslation('settings')
  const { data } = useHostFirewall()
  const setFirewall = useSetHostFirewall()
  const [confirming, setConfirming] = useState(false)

  if (!data?.installed) return null
  const turningOn = !data.active
  const commands = turningOn ? data.commands : ['ufw disable']

  function apply() {
    setFirewall.mutate(
      { enable: turningOn },
      {
        onSuccess: () => {
          setConfirming(false)
          toast.add({
            title: t(
              turningOn
                ? 'hostFirewall.enabledToast'
                : 'hostFirewall.disabledToast',
            ),
            type: 'success',
          })
        },
        onError: (err) => {
          toast.add({
            title: t('hostFirewall.failedToast'),
            description: err.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        variant={turningOn ? 'default' : 'outline'}
        size="sm"
        onClick={() => setConfirming(true)}
      >
        {t(turningOn ? 'hostFirewall.turnOn' : 'hostFirewall.turnOff')}
      </Button>
      <ModalShell
        open={confirming}
        onOpenChange={setConfirming}
        size="sm"
        title={t(
          turningOn
            ? 'hostFirewall.confirmOnTitle'
            : 'hostFirewall.confirmOffTitle',
        )}
        subtitle={t(
          turningOn
            ? 'hostFirewall.confirmOnBody'
            : 'hostFirewall.confirmOffBody',
        )}
        focusBody
      >
        <div className="grid gap-4">
          <CodeBlock code={commands.join('\n')} language="bash" />
          <ModalFooter>
            <Button variant="outline" onClick={() => setConfirming(false)}>
              {t('hostFirewall.cancel')}
            </Button>
            <Button onClick={apply} disabled={setFirewall.isPending}>
              {t('hostFirewall.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
