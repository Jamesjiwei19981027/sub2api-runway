import { apiClient } from './client'

export interface DocsVideoModelItem {
  id: string
  display_name: string
  provider: string
  aliases?: string[]
  resolutions: string[]
  default_resolution: string
  ratios: string[]
  default_ratio: string
  min_duration: number
  max_duration: number
  allowed_durations?: number[]
  default_duration: number
  supports_text_to_video: boolean
  supports_image_to_video: boolean
  supports_end_frame: boolean
  end_frame_requires_first_frame: boolean
  max_image_references: number
  allows_frames_with_references: boolean
  supports_audio: boolean
  default_audio: boolean
  supports_fps: boolean
  allowed_fps?: number[]
  default_fps?: number
  supports_output_format: boolean
  output_formats?: string[]
  default_output_format?: string
  supports_seed: boolean
  supports_hdr: boolean
  pricing_usd_per_second?: Record<string, number>
  pricing_formula?: string
}

export interface DocsVideoProtocolItem {
  id: string
  name: string
  vendor: string
  create_paths: string[]
  status_paths: string[]
  download_paths?: string[]
  example_models: string[]
  summary_zh: string
  summary_en: string
}

export interface DocsPolicySummary {
  enabled: boolean
  warning_threshold: number
  tier1_multiplier: number
  tier2_multiplier: number
  text_base_penalty_usd: number
  image_base_penalty_usd: number
  video_base_penalty_usd: number
  non_refundable: boolean
}

export interface DocsCatalogResponse {
  base_url: string
  llms_txt_url: string
  agent_md_url: string
  video_estimate_url?: string
  video_pricing_url?: string
  video_model_count: number
  video_models: DocsVideoModelItem[]
  video_protocols: DocsVideoProtocolItem[]
  content_policy?: DocsPolicySummary
}

export async function getDocsCatalog(options?: { signal?: AbortSignal }): Promise<DocsCatalogResponse> {
  const { data } = await apiClient.get<DocsCatalogResponse>('/docs/catalog', {
    signal: options?.signal
  })
  return data
}

export async function getAgentDocsMarkdown(options?: { signal?: AbortSignal }): Promise<string> {
  const resp = await fetch('/api/v1/docs/agent.md', {
    method: 'GET',
    signal: options?.signal
  })
  if (!resp.ok) {
    throw new Error(`HTTP ${resp.status}`)
  }
  return await resp.text()
}

export const docsAPI = {
  getDocsCatalog,
  getAgentDocsMarkdown
}

export default docsAPI
