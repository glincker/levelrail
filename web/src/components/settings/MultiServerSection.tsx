import { useId, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { InfoTip } from '@/components/ui/info-tip'
import { NativeSelect } from '@/components/ui/native-select'
import { SettingRow } from '@/components/ui/setting-row'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useMeshSettings,
  useUpdateMeshSettings,
} from '../../queries/meshSettings'
import type { MeshSettings } from '../../queries/meshSettings'
import {
  useNodeFailure,
  useSetNodeFailurePolicy,
} from '../../queries/nodeFailure'
import { useNodeListOptional } from '../../queries/nodes'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import type { NodeResource } from '../../types/nodeDetail'
import { AgentAddressForm } from '../network/MeshSettingsCard'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { RuntimeSettingRow } from './RuntimeSettingRow'

const MOVE_COPY_KEY = 'node_move.safety_copy_retention_days'
const MODES = ['off', 'notify', 'auto'] as const
const NS = 'general.sections.multiServer'

function PrivateNetworkRow({
  settings,
  canEdit,
}: {
  settings: MeshSettings
  canEdit: boolean
}) {
  const { t } = useTranslation('settingsSections')
  const update = useUpdateMeshSettings()
  const [next, setNext] = useState<boolean | null>(null)
  const pinned = settings.source === 'env'
  const blocked = !settings.configured && !settings.can_enable

  return (
    <SettingRow
      title={t(`${NS}.network.title`)}
      description={t(`${NS}.network.description`)}
      badge={
        pinned ? (
          <Badge variant="accent">
            {t(`${NS}.fromEnv`, { envVar: settings.env_var })}
          </Badge>
        ) : null
      }
    >
      <div className="space-y-1">
        <div className="flex flex-wrap items-center gap-3">
          <Switch
            checked={settings.configured}
            disabled={!canEdit || pinned || blocked || update.isPending}
            aria-label={t(`${NS}.network.title`)}
            onCheckedChange={(on) => {
              update.reset()
              setNext(on)
            }}
          />
          <span className="text-sm text-muted-foreground">
            {t(`${NS}.network.${settings.configured ? 'on' : 'off'}`)}
          </span>
          <Link to="/network" className="text-sm underline underline-offset-4">
            {t(`${NS}.network.checks`)}
          </Link>
        </div>
        {blocked && !pinned ? (
          <p className="text-sm text-muted-foreground">
            {t(`${NS}.network.blocked`)}
          </p>
        ) : null}
        {settings.restart_required ? (
          <p className="text-sm text-muted-foreground">
            {t(`${NS}.network.restart`)}
          </p>
        ) : null}
      </div>
      <ConfirmDialog
        open={next !== null}
        onOpenChange={(open) => {
          if (!open) setNext(null)
        }}
        title={t(`${NS}.network.${next ? 'enableTitle' : 'disableTitle'}`)}
        description={
          next
            ? t(`${NS}.network.enableBody`)
            : t(`${NS}.network.disableBody`, { count: settings.remote_nodes })
        }
        confirmLabel={t(`${NS}.network.${next ? 'enable' : 'disable'}`)}
        tone={next ? 'default' : 'destructive'}
        pending={update.isPending}
        error={update.error?.message}
        onConfirm={() => {
          update.mutate(
            {
              enabled: next === true,
              force: next === false && settings.remote_nodes > 0,
            },
            {
              onSuccess: () => {
                setNext(null)
                toast.add({ type: 'success', title: t(`${NS}.saved`) })
              },
            },
          )
        }}
      />
    </SettingRow>
  )
}

function FailurePolicyControls({
  nodeId,
  canEdit,
}: {
  nodeId: string
  canEdit: boolean
}) {
  const { t } = useTranslation('settingsSections')
  const id = useId()
  const status = useNodeFailure(nodeId)
  const save = useSetNodeFailurePolicy(nodeId)

  if (status.error) {
    return (
      <p className="text-sm text-destructive" role="alert">
        {status.error.message}
      </p>
    )
  }
  if (!status.data) return null
  const { policy, mode } = status.data

  return (
    <div className="space-y-1">
      <label htmlFor={id} className="sr-only">
        {t(`${NS}.failure.mode`)}
      </label>
      <NativeSelect
        id={id}
        value={policy.mode}
        disabled={!canEdit || save.isPending}
        onChange={(e) => {
          save.mutate(
            { mode: e.target.value, grace_seconds: policy.grace_seconds },
            {
              onSuccess: () =>
                toast.add({ type: 'success', title: t(`${NS}.saved`) }),
              onError: (err) =>
                toast.add({ type: 'error', title: err.message }),
            },
          )
        }}
      >
        <option value="">{t(`${NS}.failure.default`)}</option>
        {MODES.map((m) => (
          <option key={m} value={m}>
            {t(`${NS}.failure.modes.${m}`)}
          </option>
        ))}
      </NativeSelect>
      {policy.mode === '' ? (
        <p className="text-sm text-muted-foreground">
          {t(`${NS}.failure.defaultNow`, {
            mode: t(`${NS}.failure.modes.${mode}`),
            envVar: 'APP_NODE_FAILURE_MODE',
          })}
        </p>
      ) : null}
    </div>
  )
}

function FailurePolicyRow({
  nodes,
  canEdit,
}: {
  nodes: NodeResource[]
  canEdit: boolean
}) {
  const { t } = useTranslation('settingsSections')
  const id = useId()
  const [picked, setPicked] = useState('')
  const nodeId = picked || (nodes[0]?.id ?? '')

  return (
    <SettingRow
      title={t(`${NS}.failure.title`)}
      description={t(`${NS}.failure.description`)}
    >
      {nodes.length === 0 ? (
        <Link to="/nodes" className="text-sm underline underline-offset-4">
          {t(`${NS}.failure.noServers`)}
        </Link>
      ) : (
        <div className="flex flex-wrap items-start gap-2">
          <label htmlFor={id} className="sr-only">
            {t(`${NS}.failure.server`)}
          </label>
          <NativeSelect
            id={id}
            value={nodeId}
            onChange={(e) => {
              setPicked(e.target.value)
            }}
          >
            {nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </NativeSelect>
          <FailurePolicyControls
            key={nodeId}
            nodeId={nodeId}
            canEdit={canEdit}
          />
        </div>
      )}
    </SettingRow>
  )
}

export function MultiServerSection() {
  const { t } = useTranslation('settingsSections')
  const canEdit = useIsRoot()
  const mesh = useMeshSettings()
  const nodes = useNodeListOptional()
  const runtime = useRuntimeSettings([MOVE_COPY_KEY])
  const remote = (nodes.data ?? []).filter((n) => !n.is_local)
  const moveCopy = runtime.data?.settings.find((s) => s.key === MOVE_COPY_KEY)

  return (
    <SettingsSection
      id="multi-server"
      icon={<ServerGlassIcon size="1.4em" />}
      title={t(`${NS}.title`)}
      summary={t(`${NS}.summary`, { count: remote.length })}
      keywords={t(`${NS}.keywords`)}
    >
      <div className="divide-y divide-border px-4">
        {mesh.data ? (
          <>
            <SettingRow
              title={t(`${NS}.address.title`)}
              badge={
                <InfoTip label={t(`${NS}.address.title`)}>
                  {t(`${NS}.address.description`, {
                    envVar: 'APP_AGENT_ADVERTISE_HOST',
                  })}
                </InfoTip>
              }
            >
              <AgentAddressForm
                key={mesh.data.agent_addr ?? ''}
                settings={mesh.data}
                embedded
              />
            </SettingRow>
            <PrivateNetworkRow settings={mesh.data} canEdit={canEdit} />
          </>
        ) : mesh.error ? (
          <p className="py-3 text-sm text-destructive" role="alert">
            {mesh.error.message}
          </p>
        ) : null}
        {nodes.data ? (
          <FailurePolicyRow nodes={remote} canEdit={canEdit} />
        ) : null}
        {moveCopy ? (
          <RuntimeSettingRow setting={moveCopy} canEdit={canEdit} plain />
        ) : null}
      </div>
    </SettingsSection>
  )
}

// ref: 95e62954d68b
