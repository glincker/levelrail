import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { ApiError, type ApiPolicyViolation } from '../../lib/apiError'
import { useTriggerBuild } from '../../queries/builds'
import {
  isPendingApproval,
  nodeWaitOf,
  useTriggerDeploy,
} from '../../queries/deploys'
import { useQueryClient } from '@tanstack/react-query'
import type { NodeWait } from '../../types/deployAttempt'
import type { GitSourceResource } from '../../types/gitSource'

interface DeployActionsOptions {
  appName: string
  source?: GitSourceResource
  message?: string
  onDone: () => void
}

// Both actions close the sheet on success and land on live build logs when
// a build was started, the only place a started deploy can be followed.
export function useDeployActions({
  appName,
  source,
  message,
  onDone,
}: DeployActionsOptions) {
  const { t } = useTranslation('smartDeploy')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const triggerBuild = useTriggerBuild(appName)
  const triggerDeploy = useTriggerDeploy(appName)
  // Set only after the server answered with the policy code.
  const [policyBlock, setPolicyBlock] = useState<{
    image: string
    confirm: boolean
    pull: boolean
    message: string
    violations: ApiPolicyViolation[]
  } | null>(null)

  const toastWaiting = (wait: NodeWait) => {
    toast.add({
      title: t('waiting.title', { node: wait.node }),
      description: t('waiting.body'),
      type: 'info',
    })
    onDone()
  }

  const deployCommit = (ref: string) => {
    if (!source) return
    triggerBuild.mutate(
      {
        repoUrl: source.repo_url,
        ref,
        buildType: source.build_type,
        buildPath: source.build_path,
        baseDirectory: source.base_directory,
        message: message?.trim(),
      },
      {
        onSuccess: (result) => {
          void queryClient.invalidateQueries({
            queryKey: ['git-source-commits', appName],
          })
          if (result.warning) {
            toast.add({ title: result.warning, type: 'warning' })
          }
          if (result.waiting_for_node) {
            toastWaiting(result.waiting_for_node)
            return
          }
          toast.add({
            title: t('git.toast.started'),
            description: t('git.toast.startedFor', { sha: ref.slice(0, 7) }),
            type: 'success',
          })
          onDone()
          if (result.id) {
            void navigate({
              to: '/apps/$name/deploys/$deployId/logs',
              params: { name: appName, deployId: result.id },
            })
          }
        },
      },
    )
  }

  const deployImage = (
    image: string,
    opts: {
      confirm?: boolean
      pull?: boolean
      overridePolicyReason?: string
      overridePolicyCodes?: string[]
    } = {},
  ) => {
    triggerDeploy.mutate(
      {
        image,
        confirm: opts.confirm ?? false,
        pull: opts.pull ?? false,
        message: message?.trim(),
        overridePolicyReason: opts.overridePolicyReason,
        overridePolicyCodes: opts.overridePolicyCodes,
        // The server refuses an override on a deploy that would wait for its node.
        queueWhileOffline: !opts.overridePolicyReason,
      },
      {
        onSuccess: (result) => {
          setPolicyBlock(null)
          void queryClient.invalidateQueries({
            queryKey: ['git-source-commits', appName],
          })
          const wait = nodeWaitOf(result)
          if (wait) {
            toastWaiting(wait)
            return
          }
          toast.add({
            title: isPendingApproval(result)
              ? t('image.toast.approval')
              : t('image.toast.started'),
            type: isPendingApproval(result) ? 'info' : 'success',
          })
          onDone()
        },
        onError: (error) => {
          if (error instanceof ApiError && error.code === 'policy_violation') {
            setPolicyBlock({
              image,
              confirm: opts.confirm ?? false,
              pull: opts.pull ?? false,
              message: error.message,
              violations: error.violations ?? [],
            })
          }
        },
      },
    )
  }

  const overridePolicy = (reason: string) => {
    if (!policyBlock) return
    const { image, confirm, pull, violations } = policyBlock
    deployImage(image, {
      confirm,
      pull,
      overridePolicyReason: reason,
      overridePolicyCodes: [...new Set(violations.map((v) => v.code))],
    })
  }

  return {
    appName,
    policyBlock,
    overridePolicy,
    deployCommit,
    deployImage,
    buildPending: triggerBuild.isPending,
    imagePending: triggerDeploy.isPending,
    imageError: triggerDeploy.error,
    pending: triggerBuild.isPending || triggerDeploy.isPending,
  }
}
