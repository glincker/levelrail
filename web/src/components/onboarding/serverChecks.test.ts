import { describe, expect, it } from 'vitest'
import type { DoctorCheck } from '../../queries/systemDoctor'
import { checkId, splitChecks } from './serverChecks'

const check = (
  check_id: string,
  status: DoctorCheck['status'],
): DoctorCheck => ({
  check_id,
  code: check_id,
  name: check_id,
  status,
  message: '',
})

describe('splitChecks', () => {
  it('puts failures before warnings and keeps them out of the rest', () => {
    const { problems, rest } = splitChecks([
      check('ram', 'warn'),
      check('cpu', 'ok'),
      check('port_http', 'fail'),
    ])
    expect(problems.map(checkId)).toEqual(['port_http', 'ram'])
    expect(rest.map(checkId)).toEqual(['cpu'])
  })

  it('leads with what an app needs and ends with what was not checked', () => {
    const { rest } = splitChecks([
      check('docker', 'unknown'),
      check('mesh', 'ok'),
      check('disk_space', 'ok'),
    ])
    expect(rest.map(checkId)).toEqual(['disk_space', 'mesh', 'docker'])
  })
})
