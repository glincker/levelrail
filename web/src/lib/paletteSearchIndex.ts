// Keyword and synonym data for the command palette. Pure data: ranking lives
// in paletteSearch.ts. Keys are the palette item keys from ROUTE_ENTRIES.

/** Extra match words per item key, ranked below the label. */
export const ITEM_KEYWORDS: Readonly<Record<string, string>> = {
  'page-action-view-canvas':
    'canvas view mode graph topology diagram visual switch layout',
  'page-action-view-dashboard':
    'dashboard view mode list cards switch layout default',
  'nav-databases':
    'db database postgres postgresql mysql mariadb redis mongo sql data',
  'action-create-database': 'db database postgres mysql redis new provision',
  'nav-backups': 'backup restore snapshot db database dump recovery',
  'nav-pages': 'pages static site website html host publish drop folder zip',
  'nav-launch': 'launcher launch open apps home phone tiles',
  'nav-sandboxes':
    'sandbox sandboxes preview branch temporary try ref commit ephemeral expire',
  'nav-queues': 'queue queues worker jobs backlog failed bull redis stuck',
  'nav-forms': 'forms form submissions inbox contact entries messages',
  'nav-feature-flags': 'feature flags toggle rollout release switch',
  'nav-autoscaling': 'autoscaling autoscale replicas scale scaling load',
  'nav-homelab':
    'homelab home lab hub nas servers network devices router switch backups iot health',
  'nav-server-links':
    'server links link pair pairing invitation connect another instance phrase access',
  'nav-nas':
    'nas synology disk drive health snmp volume temperature dsm share history',
  'nav-assets': 'assets cdn images bucket r2 s3 upload files media static',
  'settings-backup-targets':
    'backup s3 bucket storage restore destination move',
  'settings-control-plane-backup': 'offsite off site disaster copy',
  'settings-registry': 'built in registry contents repositories tags pull push',
  'action-apps': 'sleep candidates idle',
  'settings-storage': 's3 bucket object storage volume disk',
  'nav-domains': 'domain dns ssl tls cert certificate https hostname url',
  'settings-certificates':
    'certificate cert tls ssl expiry renew issue domain own upload wildcard pem trusted ca root authority private internal offline',
  'nav-dns': 'dns domain nameserver record zone cname',
  'nav-firewall': 'firewall ports security network ingress rules',
  'nav-private-networks': 'network vpc subnet wireguard mesh private',
  'action-private-networks': 'network vpc subnet new private',
  'nav-loadbalancers': 'load balancer lb traffic proxy ingress',
  'nav-mail':
    'mail email smtp imap mx spf dkim dmarc dns postfix mailbox webmail backup queue add mailbox',
  'action-mail-add': 'mail email new add create mailbox address inbox',
  'action-mail-backup': 'mail email backup now snapshot run',
  'action-mail-webmail': 'mail email webmail open inbox read',
  'action-account-recovery':
    'recovery locked out lockout email otp code backup admin reset forgot access',
  'action-mail-queue': 'mail email queue outbox held delivery retry',
  'settings-registry-credentials':
    'container registry docker image images ghcr hub pull credentials runtime',
  'nav-builds':
    'container image images docker build buildpack registry runtime',
  'nav-functions': 'serverless lambda function container runtime',
  'nav-deployments':
    'deploy deploys release rollout progress rollback logs history predeploy snapshot',
  'settings-dr-report': 'recovery disaster dr report restore rto rpo',
  'settings-heartbeat': 'heartbeat dead man ping uptime monitor notify',
  'settings-deploy-policies': 'ci gate deploy policy checks required status',
  'nav-hubs': 'hubs cloud provider connect account integrations',
  'nav-hubs-hetzner':
    'hetzner cloud servers firewalls volumes floating primary ips labels power reboot connect hub',
  'nav-hubs-aws':
    'aws amazon ec2 instances security groups vpcs route 53 hosted zones read only connect hub',
  'nav-hubs-digitalocean':
    'digitalocean droplets domains dns records volumes firewalls load balancers kubernetes snapshot tags power reboot connect hub',
  'nav-hubs-cloudflare':
    'cloudflare api token scopes permissions dns tunnels r2 pages workers access certificates connect hub',
  'settings-deploy-freezes':
    'deploy freeze block window release weekend code freeze lock',
  'settings-tailscale':
    'tailscale tailnet funnel vpn private access magicdns auth key remote',
  'settings-cloudflare-tunnel':
    'tunnel cloudflare cloudflared expose hostname no ports token zero trust connector logs nat cgnat firewall ufw 502',
  'nav-deploy-timeline': 'deploy deploys history releases timeline events',
  'nav-releases': 'releases release train versions shipped',
  'nav-deploy-calendar': 'deploy calendar schedule freeze window dates',
  'nav-cdn-caches': 'cdn cache caches purge edge',
  'nav-cdn-redirects': 'redirect redirects rewrite url cdn',
  'nav-cdn-routing': 'cdn routing routes origin path',
  'nav-firewall-rules': 'firewall rules allow deny block edge',
  'nav-firewall-ports': 'open ports listening exposed firewall',
  'nav-firewall-traffic': 'firewall traffic requests blocked edge',
  'nav-firewall-audit': 'firewall audit history changes',
  'nav-hub': 'hub deploys pipelines runs build nodes cache overview',
  'nav-approvals': 'approve review gate deploy approvals',
  'nav-query':
    'query search logs access requests dns lookups filter find grep errors',
  'nav-usage': 'cost billing spend money usage price',
  'nav-costs': 'cost billing spend money price budget',
  'action-nodes': 'server host machine vps node patch os updates',
  'nav-projects': 'project group workspace environment',
  'nav-pipelines':
    'pipeline ci workflow stages promote templates instance project scope',
  'nav-update-center': 'update upgrade pending patch version undo',
  'nav-build-server':
    'build server ci repository pipelines only runner jenkins import',
  'nav-models': 'ai llm model gpu',
  'nav-assistant': 'ai chat llm help assistant',
  'nav-console': 'terminal shell cli ssh exec',
  'nav-help': 'docs documentation support guide',
  'nav-templates': 'template catalog one click marketplace store apps deploy',
  'nav-variables': 'env shared secrets org project',
  'nav-sources': 'git github gitlab bitbucket provider',
  'nav-git-writeback':
    'git commit pull request pr edit file branch write back repo',
  'nav-tags': 'tag label group filter env organize apps',
  'nav-scanning': 'scan cve gate',
  'nav-bootstrap': 'cloud init',
  'nav-clusters': 'kubernetes k8s k3s cluster kubeconfig namespace node pods',
  'nav-storage':
    'storage disk space images docker container registry layers prune cache volumes lost missing',
  'nav-fleet':
    'fleet audit port conflict memory limit health check floating tag replica start order boot',
  'nav-oncall':
    'on-call oncall rotation schedule pager escalation override shift',
  'nav-resources': 'resource cpu memory disk inventory all',
  'nav-resource-advisor': 'advisor rightsize cpu memory recommendation sizing',
  'nav-network': 'topology map graph nodes links',
  'nav-fleet-map': 'fleet map servers clouds regions every project placement',
  'nav-cdn': 'cdn cache edge redirect routing purge',
  'nav-proxy': 'proxy reverse upstream route ingress certificate',
  'nav-inbox': 'inbox notification attention todo triage',
  'nav-get-started': 'setup checklist onboarding guide first steps',
  'nav-welcome': 'welcome onboarding first run setup profile preferences tour',
  'nav-migrate': 'migrate migration import move platform coolify heroku',
  'settings-stacks': 'stack gitops iac revision rollback drift plan prune',
  'settings-stack-templates': 'stack template bundle starter iac gitops',
  'settings-platform':
    'platform https ingress dashboard address dns providers status overview domain control panel plane console url certificate hostname',
  'settings-platform-https': 'https ssl tls certificate lets encrypt secure',
  'settings-platform-ingress':
    'ingress proxy ports 80 443 reverse connectivity',
  'settings-platform-addresses':
    'dashboard address url apps base domain fallback sslip',
  'settings-platform-dns-providers':
    'dns provider cloudflare route53 aws google cloud token',
  'settings-platform-enable-https':
    'https ssl tls enable turn on lets encrypt acme padlock secure',
  'settings-platform-dashboard-address':
    'dashboard address url public host domain link control panel plane console hostname https ssl tls certificate set up',
  'settings-platform-apps-base-domain': 'apps base domain wildcard subdomain',
  'settings-platform-fallback-domains': 'fallback sslip nip automatic hostname',
  'settings-platform-ingress-settings': 'ingress primary domain acme hsts',
  'settings-platform-reverse-proxy':
    'reverse proxy nginx caddy traefik behind guide',
  'settings-platform-cloudflare-dns': 'cloudflare dns token zone provider',
  'settings-platform-route53': 'route 53 route53 aws amazon dns hosted zone',
  'settings-platform-google-cloud-dns': 'google cloud gcp dns service account',
  'settings-node-providers':
    'cloud provider providers hetzner digitalocean vultr linode aws scaleway oracle alibaba tencent token credentials server vps hosting plugin connect',
  'settings-plugins':
    'plugin plugins extension extensions marketplace install provider cloud scaleway signed trust publisher key',
  'settings-addons': 'addon add-on language pack translation locale',
  'settings-tokens': 'api token key secret pat access',
  'settings-security': 'secret secrets password 2fa mfa auth session',
  'settings-oauth': 'sso login auth oidc github google sign in',
  'settings-users': 'user member team people invite',
  'settings-organizations': 'org organization team tenant',
  'settings-email': 'smtp mail email notification',
  'settings-notification-channels':
    'alert slack discord webhook notify notification',
  'nav-integrations':
    'integration cloud provider oracle kubernetes git dns tunnel connection connect health expiry token oauth scope catalog',
  'nav-integrations-aws-link':
    'aws amazon cloud account link role iam cloudformation terraform external id least privilege',
  'settings-git-connections': 'git github gitlab repo repository source',
  'settings-github-app': 'github git repo repository app',
  'settings-agents':
    'agent ai identity identities mcp token claude codex cursor suspend revoke production connect',
  'settings-status-page':
    'status uptime public page incident subdomain domain dns ssl certificate subscribers badge branding',
  'settings-updates': 'update upgrade version release',
  'settings-announcements':
    'announcement notice news security advisory newsletter feed banner',
  'settings-audit-log': 'audit log history events who did compliance',
  'time-machine': 'time machine history restore snapshot rollback server',
  'settings-general': 'general instance name url preferences',
  'settings-appearance':
    'theme dark light black oled font text size width padding density spacing accent color',
  'settings-account': 'profile password avatar me',
  'action-create-app': 'new app deploy launch service container',
  'action-new-app': 'create app deploy launch service container',
  'action-templates': 'template catalog one click marketplace store apps',
  'action-import': 'migrate migration move platform coolify heroku',
  'action-status': 'health overview uptime',
  'action-alerts':
    'alert notification incident page history silence copy rules',
  'nav-recover':
    'outage recover recovery rerun failed backups jobs functions webhooks pipelines downtime',
  'action-toggle-theme': 'dark light mode appearance color',
}

export interface SynonymGroup {
  /** Typed words (prefix-matched) that trigger the group. */
  terms: readonly string[]
  /** Item keys to suggest, best first. */
  keys: readonly string[]
  /** Template ids or name fragments worth suggesting. */
  templates?: readonly string[]
}

export const SYNONYM_GROUPS: readonly SynonymGroup[] = [
  {
    terms: ['container', 'docker', 'image', 'registry', 'runtime'],
    keys: ['settings-registry-credentials', 'nav-builds', 'nav-functions'],
    templates: ['portainer'],
  },
  {
    terms: ['db', 'database', 'postgres', 'mysql', 'redis', 'sql'],
    keys: ['nav-databases', 'nav-backups', 'action-create-database'],
    templates: ['postgres', 'mysql', 'redis'],
  },
  {
    terms: ['domain', 'dns', 'ssl', 'tls', 'cert', 'certificate'],
    keys: ['nav-domains', 'settings-certificates', 'nav-dns', 'nav-firewall'],
  },
  {
    terms: ['node', 'server', 'host', 'vps', 'cordon', 'drain'],
    keys: ['action-nodes'],
  },
  {
    terms: ['dashboard', 'control', 'panel', 'console'],
    keys: ['settings-platform-dashboard-address', 'nav-domains'],
  },
  {
    terms: ['https', 'ingress', 'platform'],
    keys: [
      'settings-platform-enable-https',
      'settings-platform-ingress',
      'settings-platform',
    ],
  },
  {
    terms: ['secret', 'env', 'token', 'password'],
    keys: ['settings-security', 'settings-tokens'],
  },
  {
    terms: ['deploy', 'release', 'rollback'],
    keys: [
      'nav-deployments',
      'nav-deploy-timeline',
      'nav-hub',
      'nav-approvals',
    ],
  },
  {
    terms: ['backup', 'restore', 'snapshot'],
    keys: ['nav-backups', 'settings-backup-targets', 'nav-databases'],
  },
  {
    terms: ['cost', 'billing', 'spend', 'price'],
    keys: ['nav-usage', 'nav-costs'],
  },
  {
    terms: ['alert', 'notify', 'slack', 'webhook'],
    keys: ['settings-notification-channels', 'action-alerts'],
  },
]

/** Item keys recommended on an empty query, by what the user has so far. */
export const STARTER_KEYS = {
  noApps: ['action-create-app', 'action-import', 'action-templates'],
  hasApps: ['nav-deployments', 'action-apps', 'nav-backups'],
} as const
