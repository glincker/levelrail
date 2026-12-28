import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalShell } from '@/components/ui/modal-shell'
import { apiRequest } from '../../lib/apiRequest'

interface ScanResult {
  ranges: string[]
  hosts: {
    address: string
    ports: number[]
    name?: string
    added: boolean
  }[]
  partial: boolean
}

const options = { fallbackMessage: 'network scan' }

export function ScanDevicesDialog() {
  const { t } = useTranslation('networkScan')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [picked, setPicked] = useState<string[]>([])
  const scan = useMutation({
    mutationFn: () =>
      apiRequest<ScanResult>('/api/v1/network-devices/scan', {
        ...options,
        method: 'POST',
        body: {},
      }),
  })
  const add = useMutation({
    mutationFn: async (hosts: ScanResult['hosts']) => {
      for (const h of hosts) {
        await apiRequest('/api/v1/network-devices', {
          ...options,
          method: 'POST',
          body: {
            name: (h.name ?? h.address).slice(0, 80),
            address: h.address,
            kind: 'other',
          },
        })
      }
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ['network-devices'] }),
  })
  const hosts = scan.data?.hosts ?? []
  const error = scan.error ?? add.error

  function start() {
    setPicked([])
    setOpen(true)
    add.reset()
    scan.mutate()
  }

  return (
    <>
      <Button type="button" variant="outline" size="sm" onClick={start}>
        {t('open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('title')}
        subtitle={t('body')}
        footer={
          <Button
            type="button"
            disabled={picked.length === 0 || add.isPending}
            onClick={() => {
              add.mutate(
                hosts.filter((h) => picked.includes(h.address)),
                {
                  onSuccess: () => {
                    setOpen(false)
                  },
                },
              )
            }}
          >
            {t('add', { count: picked.length })}
          </Button>
        }
      >
        {error ? <ApiErrorAlert error={error} /> : null}
        {scan.isPending ? <p role="status">{t('scanning')}</p> : null}
        {scan.isSuccess && hosts.length === 0 ? <p>{t('none')}</p> : null}
        {scan.data?.partial ? <p className="text-sm">{t('partial')}</p> : null}
        <ul className="divide-y">
          {hosts.map((h) => (
            <li key={h.address} className="py-2">
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  disabled={h.added}
                  checked={picked.includes(h.address)}
                  onCheckedChange={(checked: boolean) => {
                    setPicked((list) =>
                      checked
                        ? [...list, h.address]
                        : list.filter((a) => a !== h.address),
                    )
                  }}
                />
                <span className="font-medium">{h.name ?? h.address}</span>
                <span className="text-muted-foreground">
                  {h.address} : {h.ports.join(', ')}
                </span>
                {h.added ? <span className="ml-auto">{t('added')}</span> : null}
              </label>
            </li>
          ))}
        </ul>
      </ModalShell>
    </>
  )
}

// ref: 14a0cb222374
