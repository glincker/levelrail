import { describe, expect, it } from 'vitest'
import { INITIAL_DEPLOY_FORM, buildCreateRequest } from './modelDeployForm'
import { buildFitRequest } from './modelFit'

const form = { ...INITIAL_DEPLOY_FORM, name: 'chat', model: 'm' }

describe('specific GPUs', () => {
  it.each([buildCreateRequest, buildFitRequest])(
    'picked devices replace the count (%o)',
    (build) => {
      expect(build(form)).toMatchObject({ gpu_count: -1 })
      expect(build(form)?.gpu_device_ids).toBeUndefined()
      expect(build({ ...form, gpuDevices: ['0', '2'] })).toMatchObject({
        gpu_count: 2,
        gpu_device_ids: ['0', '2'],
      })
    },
  )
})
