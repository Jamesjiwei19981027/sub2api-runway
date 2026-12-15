import { describe, expect, it } from 'vitest'
import {
  buildAgentOnboardingPrompt,
  buildMultimodalSnippet,
  buildTextAndImageSnippets,
  buildVideoProtocolSnippet,
  type MultimodalExampleKey,
  type VideoProtocolKey,
} from '../docsSnippets'

describe('docsSnippets', () => {
  it('generates all 7 video protocol snippets across curl, python, and node with custom base and key', () => {
    const protocols: VideoProtocolKey[] = [
      'dashscope',
      'ark',
      'kling',
      'minimax',
      'veo',
      'ltx',
      'openai_runway',
    ]
    for (const proto of protocols) {
      for (const lang of ['curl', 'python', 'node'] as const) {
        const snippet = buildVideoProtocolSnippet(proto, lang, 'https://dumisy.cn/', 'sk-demo-key')
        expect(snippet).toContain('https://dumisy.cn')
        expect(snippet).toContain('sk-demo-key')
        expect(snippet).not.toContain('https://dumisy.cn//')
      }
    }
  })

  it('generates all 4 multimodal audio/video understanding snippets with gpt-6.3-astra', () => {
    const kinds: MultimodalExampleKey[] = [
      'responses_audio',
      'chat_audio',
      'responses_video',
      'chat_video',
    ]
    for (const kind of kinds) {
      for (const lang of ['curl', 'python'] as const) {
        const snippet = buildMultimodalSnippet(kind, lang, 'https://dumisy.cn', '')
        expect(snippet).toContain('gpt-6.3-astra')
        expect(snippet).toContain('YOUR_API_KEY')
      }
    }
  })

  it('generates agent onboarding prompt pointing to /llms.txt, /v1/models, and safety policy', () => {
    const zh = buildAgentOnboardingPrompt('https://dumisy.cn', 'sk-test', true, {
      enabled: true,
      warningThreshold: 3,
      tier1Multiplier: 2,
      tier2Multiplier: 4,
    })
    expect(zh).toContain('https://dumisy.cn/llms.txt')
    expect(zh).toContain('/v1/models')
    expect(zh).toContain('sk-test')
    expect(zh).toContain('2 倍率')
    expect(zh).toContain('4 倍率')

    const en = buildAgentOnboardingPrompt('https://dumisy.cn', '', false, {
      enabled: true,
      warningThreshold: 3,
      tier1Multiplier: 1.5,
      tier2Multiplier: 3.5,
    })
    expect(en).toContain('https://dumisy.cn/llms.txt')
    expect(en).toContain('YOUR_API_KEY')
    expect(en).toContain('1.5x')
    expect(en).toContain('3.5x')
  })

  it('uses portable base64 and handles lowercase succeeded, cancelled, and Veo errors cleanly', () => {
    const curlAudio = buildMultimodalSnippet('responses_audio', 'curl', 'https://dumisy.cn', '')
    expect(curlAudio).not.toContain('base64 -w 0')
    expect(curlAudio).toContain("tr -d '\\r\\n'")

    const ltxPy = buildVideoProtocolSnippet('ltx', 'python', 'https://dumisy.cn', '')
    expect(ltxPy).toContain('"succeeded"')
    expect(ltxPy).toContain('"cancelled"')

    const arkPy = buildVideoProtocolSnippet('ark', 'python', 'https://dumisy.cn', '')
    expect(arkPy).toContain('"cancelled"')

    const veoPy = buildVideoProtocolSnippet('veo', 'python', 'https://dumisy.cn', '')
    expect(veoPy).toContain('st.get("error")')
  })

  it('generates text and image snippets', () => {
    const snippets = buildTextAndImageSnippets('https://dumisy.cn', 'sk-img')
    expect(snippets.responses).toContain('/v1/responses')
    expect(snippets.chat).toContain('/v1/chat/completions')
    expect(snippets.images).toContain('/v1/images/generations')
    expect(snippets.imageBridge).toContain('2K')
  })
})
