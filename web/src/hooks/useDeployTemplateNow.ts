import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { toast, toastAction } from '@/components/ui/toast'
import { isHeld } from '../lib/heldAction'
import { isDemoFinalError } from '../lib/apiError'
import { useNodeFullToast } from './useNodeFullToast'
import {
  useDeployServiceTemplateNow,
  type ServiceTemplateListItem,
} from '../queries/serviceTemplates'
import { appKeys, setAppProject } from '../queries/apps'
import { landingService } from '../lib/templateLanding'
import {
  useDeployCompose,
  type ComposeDeployResponse,
} from '../queries/compose'
import { recordRecentTemplate } from '../queries/templateFavorites'

export interface DeployedTemplate {
  templateId: string
  response: ComposeDeployResponse
}

// Neither deploy route takes a project, so each new service is filed after.
export function useFileUnderProject() {
  const { t } = useTranslation('createFrom')
  const queryClient = useQueryClient()
  return async (result: ComposeDeployResponse, projectId: string) => {
    try {
      await Promise.all(
        result.services.map((s) => setAppProject(s.name, projectId)),
      )
    } catch (error) {
      toast.add({
        title: t('picker.failed'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    }
    void queryClient.invalidateQueries({ queryKey: appKeys.list() })
  }
}

// Deploy from a card: TemplateNameDialog asks for the name, then the
// template's Compose body deploys under it, never over an existing stack.
export function useNamedTemplateDeploy(projectId: string | undefined) {
  const queryClient = useQueryClient()
  const fileUnder = useFileUnderProject()
  const deployCompose = useDeployCompose()
  const [template, setTemplate] = useState<ServiceTemplateListItem | null>(null)
  const [deployed, setDeployed] = useState<DeployedTemplate | null>(null)

  return {
    template,
    ask: (next: ServiceTemplateListItem) => {
      deployCompose.reset()
      setTemplate(next)
    },
    close: () => {
      // Closing mid-deploy would lose the result.
      if (!deployCompose.isPending) setTemplate(null)
    },
    submit: (name: string, composeYaml: string) => {
      if (!template || deployCompose.isPending) return
      const templateId = template.id
      deployCompose.mutate(
        { name, composeYaml, templateId, createOnly: true },
        {
          onSuccess: (response) => {
            void recordRecentTemplate(queryClient, templateId)
            if (projectId) void fileUnder(response, projectId)
            setTemplate(null)
            setDeployed({ templateId, response })
          },
        },
      )
    },
    isPending: deployCompose.isPending,
    pendingId: deployCompose.isPending ? template?.id : undefined,
    error: deployCompose.error,
    deployed,
    clearDeployed: () => {
      setDeployed(null)
    },
  }
}

// Shared one-click deploy handler (POST /api/v1/service-templates/{id}/deploy).
// With showResult the caller renders TemplateDeployResult from `deployed`;
// otherwise it toasts and lands on the new app's page.
export function useDeployTemplateNow(
  onDeployed?: () => void,
  options: { showResult?: boolean; projectId?: string } = {},
) {
  const { t } = useTranslation(['templates', 'common'])
  const fileUnder = useFileUnderProject()
  const queryClient = useQueryClient()
  const deployNow = useDeployServiceTemplateNow()
  const navigate = useNavigate()
  const nodeFullToast = useNodeFullToast()
  const [deployed, setDeployed] = useState<DeployedTemplate | null>(null)

  function deploy(templateId: string) {
    // A second click elsewhere would replace the pending deploy and lose its result.
    if (deployNow.isPending) {
      toast.add({ title: t('result.stillDeploying'), type: 'info' })
      return
    }
    deployNow.mutate(templateId, {
      onSuccess: (result) => {
        void recordRecentTemplate(queryClient, templateId)
        if (options.projectId) void fileUnder(result, options.projectId)
        onDeployed?.()
        if (options.showResult) {
          setDeployed({ templateId, response: result })
          return
        }
        const landingName = landingService(result)?.name ?? result.app_id
        toast.add({
          title: t('result.toastDeployed', { name: result.app_id }),
          description: t('result.toastRunning', {
            count: result.services.length,
          }),
          type: 'success',
        })
        void navigate({
          to: '/apps/$name',
          params: { name: landingName },
          search: { installed: result.app_id },
        })
      },
      onError: (error) => {
        // The demo gate shows its own read-only notice, so no second failure toast.
        if (isDemoFinalError(error)) return
        if (isHeld(error)) {
          toast.add({
            title: error.message,
            type: 'info',
            actionProps: toastAction(t('common:held.link'), () => {
              void navigate({ to: '/approvals' })
            }),
          })
          return
        }
        toast.add({
          title: t('result.deployFailed'),
          description: error.message,
          type: 'error',
          ...nodeFullToast(error),
        })
      },
    })
  }

  return {
    deploy,
    deployed,
    clearDeployed: () => {
      setDeployed(null)
    },
    isPending: deployNow.isPending,
    pendingId: deployNow.isPending ? deployNow.variables : undefined,
    isError: deployNow.isError,
    error: deployNow.error,
  }
}
