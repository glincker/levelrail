import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Banner } from '@/components/ui/banner'
import { Button, buttonVariants } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Summary } from '@/components/ui/summary'
import {
  INTERNAL_CA_FILE,
  INTERNAL_CA_TRUST_STEPS,
  internalCaLinkCommand,
  internalCaTrustCommand,
} from '../../lib/certHub'
import { activeClient } from '../../lib/cliCommand'
import { formatTime } from '../../lib/formatDate'
import { isPlainHttp, phoneBaseUrl } from '../../lib/internalCaDevice'
import { downloadText } from '../../lib/sqlConsole/export'
import {
  INTERNAL_CA_CER_URL,
  INTERNAL_CA_PROFILE_URL,
  internalCaLinkQueryOptions,
  type InternalCa,
} from '../../queries/internalCa'
import { QrCode } from '../security/QrCode'

const DEVICES = ['iphone', 'android', 'windows', 'mac', 'linux'] as const
type Device = (typeof DEVICES)[number]

const STEPS = {
  iphone: ['1', '2', '3', '4', '5'],
  android: ['1', '2', '3'],
  windows: ['1', '2', '3'],
  mac: ['1', '2', '3'],
  linux: ['1'],
} as const

type TrustOs = (typeof INTERNAL_CA_TRUST_STEPS)[number]['os']
const COMMAND_OS: Record<Device, readonly TrustOs[]> = {
  iphone: [],
  android: [],
  windows: ['windows'],
  mac: ['macos'],
  linux: ['debian', 'fedora'],
}

const PROFILE_FILE = 'levelrail-ca.mobileconfig'
const CER_FILE = 'levelrail-ca.cer'

function guessDevice(): Device {
  const ua = navigator.userAgent
  if (/iPhone|iPad/.test(ua)) return 'iphone'
  if (ua.includes('Android')) return 'android'
  if (ua.includes('Windows')) return 'windows'
  if (ua.includes('Mac')) return 'mac'
  return 'linux'
}

function DownloadLink({ href, file }: { href: string; file: string }) {
  const { t } = useTranslation('internalCa')
  return (
    <a
      href={href}
      download={file}
      className={buttonVariants({ variant: 'outline', size: 'sm' })}
    >
      <DownloadGlassIcon className="size-5" aria-hidden="true" />
      {t('internalCa.download', { file })}
    </a>
  )
}

/** QR and address for a phone; the link opens without signing in and expires on its own. */
function PhoneLink({ device }: { device: 'iphone' | 'android' }) {
  const { t } = useTranslation('internalCa')
  const link = useQuery(internalCaLinkQueryOptions())
  if (link.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('internalCa.device.qrLoading')}
      </p>
    )
  }
  if (link.isError) {
    return (
      <Banner
        variant="warning"
        title={t('internalCa.device.linkFailed')}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void link.refetch()}
          >
            {t('internalCa.device.retry')}
          </Button>
        }
      >
        {link.error.message}
      </Banner>
    )
  }
  const base = phoneBaseUrl(window.location.origin, link.data.dashboard_url)
  if (!base) {
    return <Banner variant="warning" title={t('internalCa.device.localOnly')} />
  }
  const url =
    base +
    (device === 'iphone' ? link.data.profile_path : link.data.certificate_path)
  return (
    <div className="flex flex-col items-center gap-3 sm:flex-row sm:items-start">
      <QrCode value={url} label={t('internalCa.device.qrLabel')} />
      <div className="w-full min-w-0 flex-1 space-y-2">
        {isPlainHttp(base) ? (
          <Banner variant="warning" title={t('internalCa.device.plainHttp')} />
        ) : null}
        <p className="text-sm">{t('internalCa.device.scan')}</p>
        <CommandBlock
          code={url}
          label={t('internalCa.device.address')}
          prompt={false}
          wrap
          className="p-1.5 text-xs"
        />
        <div className="flex flex-wrap items-center gap-2">
          <p className="text-xs text-muted-foreground">
            {t('internalCa.device.expires', {
              time: formatTime(link.data.expires_at, { timeStyle: 'short' }),
            })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={link.isFetching}
            onClick={() => void link.refetch()}
          >
            {t('internalCa.device.newLink')}
          </Button>
        </div>
      </div>
    </div>
  )
}

function DeviceSteps({ ca, device }: { ca: InternalCa; device: Device }) {
  const { t } = useTranslation('internalCa')
  const phone = device === 'iphone' || device === 'android'
  const cli = activeClient()
  const commands = INTERNAL_CA_TRUST_STEPS.filter((s) =>
    COMMAND_OS[device].includes(s.os),
  )
  const pem = (
    <Button
      type="button"
      size="sm"
      variant="outline"
      onClick={() => {
        downloadText(INTERNAL_CA_FILE, 'application/x-pem-file', ca.pem)
      }}
    >
      <DownloadGlassIcon className="size-5" aria-hidden="true" />
      {t('internalCa.download', { file: INTERNAL_CA_FILE })}
    </Button>
  )
  return (
    <div className="space-y-4">
      {phone ? <PhoneLink device={device} /> : null}
      <ol className="list-decimal space-y-1 pl-5 text-sm">
        {STEPS[device].map((n) => (
          <li key={n}>{t(`internalCa.device.steps.${device}.${n}`)}</li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-2">
        {device === 'iphone' || device === 'mac' ? (
          <DownloadLink href={INTERNAL_CA_PROFILE_URL} file={PROFILE_FILE} />
        ) : null}
        {device === 'android' || device === 'windows' ? (
          <DownloadLink href={INTERNAL_CA_CER_URL} file={CER_FILE} />
        ) : null}
        {device === 'linux' ? pem : null}
      </div>
      {device === 'linux' ? (
        <p className="text-xs text-muted-foreground">
          {t('internalCa.firefox')}
        </p>
      ) : null}
      <div className="space-y-1">
        <p className="text-xs text-muted-foreground">
          {t(
            phone ? 'internalCa.device.cliLink' : 'internalCa.device.cliTrust',
          )}
        </p>
        <CommandBlock
          code={
            phone ? internalCaLinkCommand(cli) : internalCaTrustCommand(cli)
          }
          wrap
          className="p-1.5 text-xs"
        />
      </div>
      {commands.length > 0 ? (
        <details open={device === 'linux'}>
          <Summary className="text-xs font-medium">
            {t('internalCa.device.manual')}
          </Summary>
          <div className="mt-2 space-y-2">
            {device === 'linux' ? null : pem}
            {commands.map((s) => (
              <div key={s.os} className="space-y-1">
                <p className="text-xs font-medium text-muted-foreground">
                  {t(`internalCa.os.${s.os}`)}
                </p>
                {s.commands.map((c) => (
                  <CommandBlock
                    key={c}
                    code={c}
                    wrap
                    className="p-1.5 text-xs"
                  />
                ))}
              </div>
            ))}
          </div>
        </details>
      ) : null}
    </div>
  )
}

export function InternalCaTrustDialog({
  ca,
  open,
  onOpenChange,
}: {
  ca: InternalCa
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation(['internalCa', 'common'])
  const [device, setDevice] = useState<Device>(guessDevice)
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      focusBody
      title={t('internalCa.device.title')}
      subtitle={t('internalCa.device.subtitle')}
    >
      <div className="space-y-4">
        <div className="overflow-x-auto">
          <SegmentedControl
            aria-label={t('internalCa.device.pick')}
            value={device}
            onValueChange={setDevice}
            options={DEVICES.map((d) => ({
              value: d,
              label: t(`internalCa.device.${d}`),
            }))}
          />
        </div>
        <DeviceSteps key={device} ca={ca} device={device} />
        <div className="space-y-1">
          <p className="text-xs text-muted-foreground">
            {t('internalCa.device.compare')}
          </p>
          <CommandBlock
            code={ca.fingerprint_sha256}
            label={t('internalCa.fingerprint')}
            prompt={false}
            wrap
            className="p-1.5 text-xs"
          />
        </div>
        <Banner variant="warning" title={t('internalCa.device.warning')} />
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onOpenChange(false)
            }}
          >
            {t('common:sheet.close')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 088ec70179b2
