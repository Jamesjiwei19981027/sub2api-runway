import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import { ALL_RUNWAY_MODEL_IDS, RUNWAY_T2V_MODEL_IDS } from '@/constants/runwayModels'
import * as runwayApi from '@/api/admin/runway'
import RunwayAccountFields from '../RunwayAccountFields.vue'

function mountFields(editing = false, models?: string[], proxyId: number | null = null) {
  return mount(RunwayAccountFields, {
    props: { token: '', teamId: '', editing, proxyId, ...(models !== undefined ? { models } : {}) },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: {} })] }
  })
}

describe('Runway credentials', () => {
  it('masks the token and requires it when creating an account', () => {
    const fields = mountFields()
    const token = fields.get('#runway-access-token')
    expect(token.attributes('type')).toBe('password')
    expect(token.attributes()).toHaveProperty('required')
  })

  it('allows preserving an existing token while editing', () => {
    const fields = mountFields(true)
    expect(fields.get('#runway-access-token').attributes()).not.toHaveProperty('required')
  })

  it('emits token and workspace changes to the enclosing form', async () => {
    const fields = mountFields()
    await fields.get('#runway-team-id').setValue('workspace-test')
    await fields.get('#runway-access-token').setValue('fixture-token')
    expect(fields.emitted('update:teamId')?.[0]).toEqual(['workspace-test'])
    expect(fields.emitted('update:token')?.[0]).toEqual(['fixture-token'])
  })

  it('signs in with Runway credentials and fills token, workspace id and login metadata', async () => {
    const loginSpy = vi.spyOn(runwayApi, 'loginRunwayAccount').mockResolvedValue({
      access_token: 'jwt-auto-token',
      expires_at: 1900000000,
      user_id: '99001122',
      email: 'demo@example.test',
      username: 'demo_user',
      teams: [
        {
          id: '99001122',
          team_name: 'Demo Studio',
          current_plan: 'max-9.5k-monthly',
          credits_remaining: 8820,
          credits_permitted: 9500
        }
      ]
    })

    const fields = mountFields(false, undefined, 12)
    await fields.get('#runway-login-identifier').setValue('demo@example.test')
    await fields.get('#runway-login-password').setValue('test-pass-123')
    await fields.get('[data-testid="runway-login-submit"]').trigger('click')
    await flushPromises()

    expect(loginSpy).toHaveBeenCalledWith({
      identifier: 'demo@example.test',
      password: 'test-pass-123',
      proxy_id: 12
    })
    expect(fields.emitted('update:token')?.[0]).toEqual(['jwt-auto-token'])
    expect(fields.emitted('update:teamId')?.[0]).toEqual(['99001122'])
    expect(fields.emitted('login-success')?.[0]?.[0]).toMatchObject({
      suggestedName: 'Runway - Demo Studio',
      expiresAt: 1900000000,
      teamId: '99001122'
    })
    expect((fields.get('#runway-login-password').element as HTMLInputElement).value).toBe('')
    expect(fields.find('[data-testid="runway-login-success"]').text()).toContain('8820/9500 credits')

    loginSpy.mockRestore()
  })

  it('renders all 41 Runway video models and supports bulk and search controls', async () => {
    const fields = mountFields(false, ['seedance-2-5'])
    expect(fields.findAll('input[type="checkbox"]')).toHaveLength(ALL_RUNWAY_MODEL_IDS.length)
    expect(ALL_RUNWAY_MODEL_IDS).toHaveLength(41)

    await fields.get('[data-testid="runway-select-all"]').trigger('click')
    expect(fields.emitted('update:models')?.[0]?.[0]).toEqual([...ALL_RUNWAY_MODEL_IDS])

    await fields.get('[data-testid="runway-select-t2v"]').trigger('click')
    expect(fields.emitted('update:models')?.[1]?.[0]).toEqual([...RUNWAY_T2V_MODEL_IDS])

    await fields.get('[data-testid="runway-model-search"]').setValue('veo3_1')
    expect(fields.findAll('input[type="checkbox"]')).toHaveLength(1)
    expect(fields.find('[data-testid="runway-model-checkbox-veo3_1"]').exists()).toBe(true)
  })

  it('imports Google/Apple SSO session via cURL and prefers unbound paid workspace with most credits', async () => {
    const inspectSpy = vi.spyOn(runwayApi, 'inspectRunwayToken').mockResolvedValue({
      access_token: 'jwt-sso-token',
      expires_at: 1900000000,
      user_id: '1001',
      email: 'sso@example.test',
      teams: [
        {
          id: '1001',
          team_name: 'Personal Free',
          current_plan: 'free',
          credits_remaining: 0,
          credits_permitted: 125
        },
        {
          id: '2002',
          team_name: 'Already Bound',
          current_plan: 'max-9.5k-monthly',
          credits_remaining: 9500,
          credits_permitted: 9500,
          bound_account_id: 7,
          bound_account_name: 'Existing Runway'
        },
        {
          id: '3003',
          team_name: 'Studio Paid',
          current_plan: 'unlimited-monthly',
          credits_remaining: 4200,
          credits_permitted: 9500
        }
      ]
    })

    const fields = mountFields(false, undefined, 5)
    // Workspace panel is always visible even before login/inspect
    expect(fields.find('[data-testid="runway-workspace-panel"]').exists()).toBe(true)
    expect(fields.find('[data-testid="runway-metadata-empty"]').exists()).toBe(true)

    await fields.get('[data-testid="runway-tab-sso"]').trigger('click')
    expect(fields.find('[data-testid="runway-sso-bookmarklet"]').exists()).toBe(true)

    await fields
      .get('[data-testid="runway-sso-input"]')
      .setValue("curl 'https://api.runwayml.com/v1/teams' -H 'authorization: Bearer jwt-sso-token'")
    await fields.get('[data-testid="runway-sso-inspect"]').trigger('click')
    await flushPromises()

    expect(inspectSpy).toHaveBeenCalledWith({
      raw_input: "curl 'https://api.runwayml.com/v1/teams' -H 'authorization: Bearer jwt-sso-token'",
      proxy_id: 5,
      exclude_account_id: null
    })
    // Should auto-select 3003 (unbound + highest credits), skipping 1001 (0 credits) and 2002 (bound)
    expect(fields.emitted('update:token')?.[0]).toEqual(['jwt-sso-token'])
    expect(fields.emitted('update:teamId')?.[0]).toEqual(['3003'])
    expect(fields.get('[data-testid="runway-workspace-option-2002"]').attributes()).toHaveProperty('disabled')
    expect(fields.find('[data-testid="runway-metadata-summary"]').text()).toContain('unlimited-monthly')
    expect(fields.find('[data-testid="runway-metadata-summary"]').text()).toContain('4,200 / 9,500 credits')

    inspectSpy.mockRestore()
  })

  it('preserves existing workspace when editing and refreshes live metadata without exposing token', async () => {
    const refreshSpy = vi.spyOn(runwayApi, 'inspectRunwayAccount').mockResolvedValue({
      expires_at: 1900000000,
      user_id: '1001',
      email: 'owner@example.test',
      current_team_id: '2002',
      unsettled_task_count: 2,
      updated_at: 1765250000,
      teams: [
        { id: '1001', team_name: 'Personal', current_plan: 'free', credits_remaining: 0, credits_permitted: 125 },
        { id: '2002', team_name: 'Active Studio', current_plan: 'pro-monthly', credits_remaining: 2500, credits_permitted: 3000 }
      ]
    })

    const fields = mount(RunwayAccountFields, {
      props: {
        token: '',
        teamId: '2002',
        editing: true,
        accountId: 42,
        proxyId: 3,
        initialMetadata: {
          team_id: '2002',
          team_name: 'Active Studio',
          current_plan: 'pro-monthly',
          credits_remaining: 2800,
          credits_permitted: 3000
        }
      },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: {} })] }
    })

    // Persisted metadata displays immediately upon opening edit modal
    expect(fields.find('[data-testid="runway-metadata-summary"]').text()).toContain('2,800 / 3,000 credits')

    await fields.get('[data-testid="runway-account-refresh"]').trigger('click')
    await flushPromises()

    expect(refreshSpy).toHaveBeenCalledWith(42, 3)
    // Must not emit an empty token or overwrite teamId with teams[0]
    expect(fields.emitted('update:token')).toBeUndefined()
    expect(fields.emitted('update:teamId')).toBeUndefined()
    expect(fields.find('[data-testid="runway-metadata-summary"]').text()).toContain('2,500 / 3,000 credits')
    expect(fields.find('[data-testid="runway-unsettled-warning"]').text()).toContain('2')
    // Switching workspace to another team is disabled while unsettled tasks exist
    expect(fields.get('[data-testid="runway-workspace-option-1001"]').attributes()).toHaveProperty('disabled')

    refreshSpy.mockRestore()
  })
})
