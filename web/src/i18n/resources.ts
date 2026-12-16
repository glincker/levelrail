// Keys are not typed at compile time: a 300-namespace resource map pushed tsc past its
// instantiation depth limit. usedKeys.test.ts and localeParity.test.ts gate keys instead.
declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'common'
  }
}

export {}
