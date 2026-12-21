import { describe, expect, it } from 'vitest'
import { FEATURE_DISABLED_CODES, errorCode, isFeatureDisabled } from '@/utils/api-errors'

function apiError(code?: string, status = 503): Error {
  return Object.assign(new Error('boom'), { status, code })
}

describe('isFeatureDisabled', () => {
  it('recognises registered feature-disabled codes', () => {
    for (const code of FEATURE_DISABLED_CODES) {
      expect(isFeatureDisabled(apiError(code))).toBe(true)
    }
  })

  it('narrows to one code when asked', () => {
    expect(isFeatureDisabled(apiError('backup_disabled'), 'backup_disabled')).toBe(true)
    expect(isFeatureDisabled(apiError('mcp_disabled'), 'backup_disabled')).toBe(false)
  })

  it('does not treat other 5xx/404 errors or non-errors as disabled', () => {
    expect(isFeatureDisabled(apiError('service_unavailable'))).toBe(false)
    expect(isFeatureDisabled(apiError('not_found', 404))).toBe(false)
    expect(isFeatureDisabled(apiError(undefined))).toBe(false)
    expect(isFeatureDisabled(null)).toBe(false)
    expect(isFeatureDisabled('mcp_disabled')).toBe(false)
  })

  it('matches by code, never by the English message', () => {
    const e = Object.assign(new Error('mcp is not enabled'), { status: 503 })
    expect(errorCode(e)).toBeUndefined()
    expect(isFeatureDisabled(e)).toBe(false)
  })
})
