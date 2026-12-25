import i18n from '../i18n'

// These namespaces are lazy: load them before render so components do not suspend.
await i18n.loadNamespaces(['appRows', 'tunnelPublish', 'smartDeploy'])
