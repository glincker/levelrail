// DEV only: provider catalog rows and a scripted install job for the Add server wizard.
import {
  INSTALL_STEPS,
  type InstallJobStatus,
} from '../../lib/nodeProviders/catalog'

type Row = Record<string, unknown>

const BUILTIN = ['hetzner', 'digitalocean', 'aws', 'gcp', 'azure', 'vultr']

// Built ins carry the same intro fields the server sends; the rest fall back to the registry line.
const BUILTIN_INTRO: Record<string, Row> = {
  hetzner: {
    summary: 'Cloud servers and bare metal in Europe and beyond.',
    links: {
      docs_home: 'https://docs.hetzner.com/cloud/',
      console_home: 'https://console.hetzner.cloud/',
    },
    scopes: ['Read and write'],
  },
  digitalocean: {
    summary: 'Droplets and managed cloud services.',
    links: {
      docs_home: 'https://docs.digitalocean.com/',
      console_home: 'https://cloud.digitalocean.com/',
    },
    scopes: ['droplet:create', 'droplet:read', 'droplet:delete'],
  },
}

function builtin(id: string): Row {
  return {
    id,
    name: id,
    source: 'builtin',
    installed: true,
    logo: id === 'gcp' ? 'google-cloud' : id,
    credential_fields: [],
    contract_ok: true,
    ...BUILTIN_INTRO[id],
  }
}

function installable(over: Row): Row {
  return {
    source: 'installable',
    installed: false,
    trust_tier: 'verified',
    contract_ok: true,
    abilities: ['network'],
    credential_fields: [],
    ...over,
  }
}

export const PROVIDER_CATALOG_FIXTURE: Row[] = [
  ...BUILTIN.map(builtin),
  installable({
    id: 'scaleway',
    name: 'Scaleway',
    logo: 'scaleway',
    publisher: 'Levelrail',
    license: 'Apache-2.0',
    size_bytes: 14_000_000,
    egress_hosts: ['api.scaleway.com'],
    summary: 'European cloud servers and managed services.',
    links: {
      docs_home: 'https://www.scaleway.com/en/docs/',
      console_home: 'https://console.scaleway.com/',
    },
    scopes: [
      'InstancesFullAccess',
      'BlockStorageFullAccess',
      'ProjectReadOnly',
    ],
    credential_fields: [
      { name: 'secret_key', label: 'Secret key', secret: true, required: true },
      {
        name: 'project_id',
        label: 'Project ID',
        secret: false,
        required: true,
      },
      { name: 'access_key', label: 'Access key', secret: false },
    ],
    credential_modes: [
      {
        id: 'default',
        label: 'API keys',
        summary: 'One secret key with a project id.',
        recommended: true,
        fields: [
          {
            name: 'secret_key',
            label: 'Secret key',
            secret: true,
            required: true,
          },
          {
            name: 'project_id',
            label: 'Project ID',
            secret: false,
            required: true,
          },
          { name: 'access_key', label: 'Access key', secret: false },
        ],
      },
    ],
  }),
  {
    id: 'fake-cloud',
    name: 'Fake cloud',
    source: 'plugin',
    installed: true,
    logo: '',
    contract_ok: true,
    trust_tier: 'community',
    summary: 'A fake cloud for trying the provider flow.',
    links: { docs_home: 'https://example.com/docs', console_home: '' },
    scopes: [],
    credential_fields: [
      { name: 'token', label: 'Token', secret: true, required: true },
    ],
  },
  {
    id: 'aliyun',
    name: 'Alibaba Cloud',
    source: 'plugin',
    installed: true,
    logo: 'alibaba-cloud',
    publisher: 'Community',
    trust_tier: 'community',
    license: 'MIT',
    size_bytes: 18_000_000,
    contract_ok: true,
    egress_hosts: ['ecs.aliyuncs.com'],
    summary: 'Elastic compute, VPC and OSS in China and abroad.',
    links: {
      docs_home: 'https://www.alibabacloud.com/help',
      console_home: 'https://home.console.alibabacloud.com/',
    },
    scopes: ['AliyunECSFullAccess'],
    credential_fields: [],
    credential_modes: [
      {
        id: 'ram-user',
        label: 'RAM user key',
        summary:
          'A long lived AccessKey for a dedicated RAM user. Simplest to set up.',
        recommended: true,
        docs_url:
          'https://www.alibabacloud.com/help/en/ram/user-guide/create-an-accesskey-pair',
        fields: [
          {
            name: 'access_key_id',
            label: 'AccessKey ID',
            secret: false,
            required: true,
            hint: 'Starts with LTAI',
          },
          {
            name: 'access_key_secret',
            label: 'AccessKey secret',
            secret: true,
            required: true,
          },
          {
            name: 'region',
            label: 'Region',
            secret: false,
            required: true,
            placeholder: 'cn-hangzhou',
          },
        ],
      },
      {
        id: 'sts-role',
        label: 'STS role',
        summary:
          'Assume a RAM role with short lived tokens. Better for shared teams.',
        recommended: false,
        docs_url:
          'https://www.alibabacloud.com/help/en/ram/user-guide/overview-of-ram-roles',
        fields: [
          {
            name: 'role_arn',
            label: 'Role ARN',
            secret: false,
            required: true,
            placeholder: 'acs:ram::123456:role/levelrail',
          },
          {
            name: 'access_key_id',
            label: 'Caller AccessKey ID',
            secret: false,
            required: true,
          },
          {
            name: 'access_key_secret',
            label: 'Caller AccessKey secret',
            secret: true,
            required: true,
          },
          {
            name: 'region',
            label: 'Region',
            secret: false,
            required: true,
            placeholder: 'cn-hangzhou',
          },
        ],
      },
    ],
  },
  installable({
    id: 'alibaba-cloud',
    name: 'Alibaba Cloud (legacy)',
    logo: 'alibaba-cloud',
    publisher: 'Community',
    trust_tier: 'community',
    license: 'MIT',
    size_bytes: 18_000_000,
    egress_hosts: ['ecs.aliyuncs.com'],
    contract_ok: false,
  }),
  installable({
    id: 'tencent-cloud',
    name: 'Tencent Cloud',
    logo: 'tencent-cloud',
    publisher: 'Community',
    trust_tier: 'community',
    license: 'MIT',
    size_bytes: 16_000_000,
    egress_hosts: ['cvm.tencentcloudapi.com'],
    summary: 'Tencent Cloud virtual machines.',
    links: {
      docs_home: 'https://www.tencentcloud.com/document',
      console_home: 'https://console.tencentcloud.com/',
    },
    scopes: ['QcloudCVMFullAccess'],
  }),
]

interface Job {
  plugin: string
  polls: number
  fail: boolean
}

// Walks one status per read. Tencent Cloud fails its first attempt so Retry can be tried by hand.
export function createInstallJobs() {
  const jobs = new Map<string, Job>()
  const attempts = new Map<string, number>()
  return {
    start(plugin: string): string {
      const n = (attempts.get(plugin) ?? 0) + 1
      attempts.set(plugin, n)
      const id = `job-${plugin}-${n}`
      jobs.set(id, {
        plugin,
        polls: 0,
        fail: plugin === 'tencent-cloud' && n === 1,
      })
      return id
    },
    read(id: string): { status: InstallJobStatus; error?: string } | null {
      const job = jobs.get(id)
      if (!job) return null
      const step = Math.min(job.polls, INSTALL_STEPS.length - 1)
      job.polls += 1
      if (job.fail && step >= 2)
        return {
          status: 'failed',
          error: 'Signature check failed for the download.',
        }
      return { status: INSTALL_STEPS[step] ?? 'ready' }
    },
  }
}
