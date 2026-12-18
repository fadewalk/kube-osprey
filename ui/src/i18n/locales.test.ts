import { describe, expect, it } from 'vitest'

import en from './locales/en.json'
import zh from './locales/zh.json'

type Json = { [key: string]: Json | string }

function flatten(value: Json, prefix = ''): string[] {
  return Object.entries(value).flatMap(([key, child]) => {
    const path = prefix ? `${prefix}.${key}` : key
    return typeof child === 'string' ? [path] : flatten(child, path)
  })
}

describe('locale files', () => {
  const zhKeys = new Set(flatten(zh as Json))
  const enKeys = new Set(flatten(en as Json))

  it('has every Chinese key in English', () => {
    const missing = [...zhKeys].filter((key) => !enKeys.has(key))
    expect(missing).toEqual([])
  })

  it('has every English key in Chinese', () => {
    const missing = [...enKeys].filter((key) => !zhKeys.has(key))
    expect(missing).toEqual([])
  })

  it('keeps the settings tabs the console renders', () => {
    const tabs = ['general', 'clusters', 'authToken', 'nodePools', 'license']
    for (const tab of tabs) {
      expect(zhKeys.has(`settings.tabs.${tab}`)).toBe(true)
      expect(enKeys.has(`settings.tabs.${tab}`)).toBe(true)
    }
  })
})
