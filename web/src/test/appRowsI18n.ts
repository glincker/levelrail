import i18n from '../i18n'

// appRows is a lazy namespace: load it before render so components do not suspend.
await i18n.loadNamespaces('appRows')
