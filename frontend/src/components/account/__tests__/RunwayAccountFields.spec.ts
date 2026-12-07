import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import { ALL_RUNWAY_MODEL_IDS, RUNWAY_T2V_MODEL_IDS } from '@/constants/runwayModels'
import RunwayAccountFields from '../RunwayAccountFields.vue'

function mountFields(editing = false, models?: string[]) {
  return mount(RunwayAccountFields, {
    props: { token: '', teamId: '', editing, ...(models !== undefined ? { models } : {}) },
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
})
