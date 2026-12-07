// Single source of truth mirroring backend/internal/service/runway_models.go.
// Covers all 41 Runway web video models (37 T2V+I2V + 4 I2V-only).

export type RunwayModelMode = 't2v' | 'i2v'

export interface RunwayModelOption {
  readonly id: string
  readonly label: string
  readonly provider: string
  readonly priceFamily: string
  readonly resolutions: readonly string[]
  readonly defaultResolution: string
  readonly durationHint: string
  readonly modes: readonly RunwayModelMode[]
  readonly creditsPerSecond: Readonly<Record<string, number>>
}

export const RUNWAY_VIDEO_MODELS: readonly RunwayModelOption[] = [
  {
    "id": "seedance-2-5",
    "label": "Seedance 2.5",
    "provider": "ByteDance",
    "priceFamily": "runway-seedance-2-5",
    "resolutions": [
      "480p",
      "720p",
      "1080p",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "4-30s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 20,
      "720p": 30,
      "1080p": 68,
      "4k": 110
    }
  },
  {
    "id": "seedance-2-5-flash",
    "label": "Seedance 2.5 Flash",
    "provider": "ByteDance",
    "priceFamily": "runway-seedance-2-5-flash",
    "resolutions": [
      "480p",
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "4-30s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 13,
      "720p": 20
    }
  },
  {
    "id": "seedance-2",
    "label": "Seedance 2.0",
    "provider": "ByteDance",
    "priceFamily": "runway-seedance-2",
    "resolutions": [
      "480p",
      "720p",
      "1080p",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "4-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 14,
      "720p": 30,
      "1080p": 40,
      "4k": 150
    }
  },
  {
    "id": "seedance-2-fast",
    "label": "Seedance 2.0 Fast",
    "provider": "ByteDance",
    "priceFamily": "runway-seedance-2-fast",
    "resolutions": [
      "480p",
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "4-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 11,
      "720p": 24
    }
  },
  {
    "id": "seedance-2-mini",
    "label": "Seedance 2.0 Mini",
    "provider": "ByteDance",
    "priceFamily": "runway-seedance-2-mini",
    "resolutions": [
      "480p",
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "4-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 7,
      "720p": 15
    }
  },
  {
    "id": "kling_4",
    "label": "Kling 4.0",
    "provider": "Kling",
    "priceFamily": "runway-kling-4",
    "resolutions": [
      "720p",
      "1080p",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-30s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 15.8,
      "1080p": 23.6,
      "4k": 55
    }
  },
  {
    "id": "kling_4_flash",
    "label": "Kling 4.0 Flash",
    "provider": "Kling",
    "priceFamily": "runway-kling-4-flash",
    "resolutions": [
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-20s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 9.4
    }
  },
  {
    "id": "kling_3_0_turbo",
    "label": "Kling 3.0 Turbo",
    "provider": "Kling",
    "priceFamily": "runway-kling-3-0-turbo",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 14,
      "1080p": 16
    }
  },
  {
    "id": "kling_3_0_standard",
    "label": "Kling 3.0 Standard",
    "provider": "Kling",
    "priceFamily": "runway-kling-3-0-standard",
    "resolutions": [
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 13
    }
  },
  {
    "id": "kling_3_0_pro",
    "label": "Kling 3.0 Pro",
    "provider": "Kling",
    "priceFamily": "runway-kling-3-0-pro",
    "resolutions": [
      "1080p"
    ],
    "defaultResolution": "1080p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "1080p": 17
    }
  },
  {
    "id": "kling_3_0_4k",
    "label": "Kling 3.0 4K",
    "provider": "Kling",
    "priceFamily": "runway-kling-3-0-4k",
    "resolutions": [
      "4k"
    ],
    "defaultResolution": "4k",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "4k": 43
    }
  },
  {
    "id": "kling_o3_standard",
    "label": "Kling O3 Standard",
    "provider": "Kling",
    "priceFamily": "runway-kling-o3-standard",
    "resolutions": [
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 13
    }
  },
  {
    "id": "kling_o3_pro",
    "label": "Kling O3 Pro",
    "provider": "Kling",
    "priceFamily": "runway-kling-o3-pro",
    "resolutions": [
      "1080p"
    ],
    "defaultResolution": "1080p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "1080p": 17
    }
  },
  {
    "id": "kling_o3_4k",
    "label": "Kling O3 4K",
    "provider": "Kling",
    "priceFamily": "runway-kling-o3-4k",
    "resolutions": [
      "4k"
    ],
    "defaultResolution": "4k",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "4k": 43
    }
  },
  {
    "id": "kling_2_6_pro",
    "label": "Kling 2.6 Pro",
    "provider": "Kling",
    "priceFamily": "runway-kling-2-6-pro",
    "resolutions": [
      "1080p"
    ],
    "defaultResolution": "1080p",
    "durationHint": "5/10s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "1080p": 25
    }
  },
  {
    "id": "kling_2_5_turbo_pro",
    "label": "Kling 2.5 Turbo Pro",
    "provider": "Kling",
    "priceFamily": "runway-kling-2-5-turbo-pro",
    "resolutions": [
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "5/10s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 12
    }
  },
  {
    "id": "kling_2_5_turbo_standard",
    "label": "Kling 2.5 Turbo (I2V)",
    "provider": "Kling",
    "priceFamily": "runway-kling-2-5-turbo-standard",
    "resolutions": [
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "5/10s",
    "modes": [
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 10
    }
  },
  {
    "id": "gen4.5",
    "label": "Gen-4.5",
    "provider": "Runway",
    "priceFamily": "runway-gen4.5",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "2-10s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 12,
      "1080p": 12
    }
  },
  {
    "id": "gen4",
    "label": "Gen-4 (I2V)",
    "provider": "Runway",
    "priceFamily": "runway-gen4",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "5/10s",
    "modes": [
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 12,
      "1080p": 12
    }
  },
  {
    "id": "gen4_turbo",
    "label": "Gen-4 Turbo (I2V)",
    "provider": "Runway",
    "priceFamily": "runway-gen4-turbo",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "5/10s",
    "modes": [
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 5,
      "1080p": 5
    }
  },
  {
    "id": "veo3_1",
    "label": "Veo 3.1",
    "provider": "Google",
    "priceFamily": "runway-veo3-1",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "4/6/8s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 40,
      "1080p": 40
    }
  },
  {
    "id": "gemini_omni_1_2_flash",
    "label": "Gemini Omni 1.2 Flash",
    "provider": "Google",
    "priceFamily": "runway-gemini-omni-1-2-flash",
    "resolutions": [
      "360p",
      "720p",
      "1080p",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "360p": 2,
      "720p": 7,
      "1080p": 10,
      "4k": 21
    }
  },
  {
    "id": "gemini_omni_1_1_flash",
    "label": "Gemini Omni 1.1 Flash",
    "provider": "Google",
    "priceFamily": "runway-gemini-omni-1-1-flash",
    "resolutions": [
      "360p",
      "720p",
      "1080p",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-10s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "360p": 3.4,
      "720p": 10,
      "1080p": 15,
      "4k": 30
    }
  },
  {
    "id": "gemini_omni_flash",
    "label": "Gemini Omni Flash",
    "provider": "Google",
    "priceFamily": "runway-gemini-omni-flash",
    "resolutions": [
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-10s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 10
    }
  },
  {
    "id": "happywan",
    "label": "HappyWan",
    "provider": "Alibaba",
    "priceFamily": "runway-happywan",
    "resolutions": [
      "480p",
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "2-45s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 5,
      "720p": 10,
      "1080p": 20
    }
  },
  {
    "id": "happywan_prime",
    "label": "HappyWan Prime",
    "provider": "Alibaba",
    "priceFamily": "runway-happywan-prime",
    "resolutions": [
      "480p",
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "2-45s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 6.8,
      "720p": 14,
      "1080p": 28
    }
  },
  {
    "id": "wan_3_0",
    "label": "Wan 3.0",
    "provider": "Alibaba",
    "priceFamily": "runway-wan-3-0",
    "resolutions": [
      "480p",
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "2-30s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 5,
      "720p": 10,
      "1080p": 20
    }
  },
  {
    "id": "wan_3_0_prime",
    "label": "Wan 3.0 Prime",
    "provider": "Alibaba",
    "priceFamily": "runway-wan-3-0-prime",
    "resolutions": [
      "480p",
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "2-30s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 6.8,
      "720p": 14,
      "1080p": 28
    }
  },
  {
    "id": "happyhorse_1_0",
    "label": "HappyHorse 1.0",
    "provider": "Alibaba",
    "priceFamily": "runway-happyhorse-1-0",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "3-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 15,
      "1080p": 30
    }
  },
  {
    "id": "wan_2_6",
    "label": "Wan 2.6",
    "provider": "Alibaba",
    "priceFamily": "runway-wan-2-6",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "5/10/15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 10,
      "1080p": 15
    }
  },
  {
    "id": "wan_2_6_flash",
    "label": "Wan 2.6 Flash (I2V)",
    "provider": "Alibaba",
    "priceFamily": "runway-wan-2-6-flash",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "5/10/15s",
    "modes": [
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 5,
      "1080p": 10
    }
  },
  {
    "id": "xai_video_generation_1_5",
    "label": "Grok Imagine 1.5",
    "provider": "xAI",
    "priceFamily": "runway-xai-video-1-5",
    "resolutions": [
      "480p",
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "2-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 10,
      "720p": 16,
      "1080p": 29
    }
  },
  {
    "id": "xai_video_generation_1_5_lite",
    "label": "Grok Imagine 1.5 Lite",
    "provider": "xAI",
    "priceFamily": "runway-xai-video-1-5-lite",
    "resolutions": [
      "480p",
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "1-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 2,
      "720p": 3,
      "1080p": 14
    }
  },
  {
    "id": "xai_video_generation",
    "label": "Grok Imagine",
    "provider": "xAI",
    "priceFamily": "runway-xai-video",
    "resolutions": [
      "480p",
      "720p"
    ],
    "defaultResolution": "720p",
    "durationHint": "1-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 6,
      "720p": 8
    }
  },
  {
    "id": "minimax_hailuo_3_0",
    "label": "MiniMax H3",
    "provider": "MiniMax",
    "priceFamily": "runway-minimax-hailuo-3-0",
    "resolutions": [
      "768p",
      "2k"
    ],
    "defaultResolution": "768p",
    "durationHint": "5-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "768p": 10,
      "2k": 15
    }
  },
  {
    "id": "minimax_h3_highspeed",
    "label": "MiniMax H3 Highspeed",
    "provider": "MiniMax",
    "priceFamily": "runway-minimax-h3-highspeed",
    "resolutions": [
      "480p",
      "768p"
    ],
    "defaultResolution": "768p",
    "durationHint": "4-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 4,
      "768p": 6
    }
  },
  {
    "id": "minimax_h3_lite",
    "label": "MiniMax H3 Lite",
    "provider": "MiniMax",
    "priceFamily": "runway-minimax-h3-lite",
    "resolutions": [
      "480p",
      "768p"
    ],
    "defaultResolution": "768p",
    "durationHint": "4-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 3,
      "768p": 4
    }
  },
  {
    "id": "minimax_h3_max",
    "label": "MiniMax H3 Max",
    "provider": "MiniMax",
    "priceFamily": "runway-minimax-h3-max",
    "resolutions": [
      "480p",
      "768p"
    ],
    "defaultResolution": "768p",
    "durationHint": "5-15s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "480p": 5,
      "768p": 8
    }
  },
  {
    "id": "ltx_2_5_pro",
    "label": "LTX-2.5 Pro",
    "provider": "Lightricks",
    "priceFamily": "runway-ltx-2-5-pro",
    "resolutions": [
      "720p",
      "1080p"
    ],
    "defaultResolution": "720p",
    "durationHint": "6/8/10s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 12,
      "1080p": 17
    }
  },
  {
    "id": "ltx_2_5_fast",
    "label": "LTX-2.5 Fast",
    "provider": "Lightricks",
    "priceFamily": "runway-ltx-2-5-fast",
    "resolutions": [
      "720p",
      "1080p",
      "1440p",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "6/8/10/12/14/16/18/20s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 9,
      "1080p": 13,
      "1440p": 19,
      "4k": 30
    }
  },
  {
    "id": "flux_3_video",
    "label": "FLUX 3 Video",
    "provider": "Black Forest Labs",
    "priceFamily": "runway-flux-3-video",
    "resolutions": [
      "720p",
      "1080p",
      "2k",
      "4k"
    ],
    "defaultResolution": "720p",
    "durationHint": "5-20s",
    "modes": [
      "t2v",
      "i2v"
    ],
    "creditsPerSecond": {
      "720p": 17,
      "1080p": 29,
      "2k": 28,
      "4k": 41
    }
  }
] as const

export const ALL_RUNWAY_MODEL_IDS: readonly string[] = RUNWAY_VIDEO_MODELS.map((m) => m.id)

export const RUNWAY_T2V_MODEL_IDS: readonly string[] = RUNWAY_VIDEO_MODELS
  .filter((m) => m.modes.includes('t2v'))
  .map((m) => m.id)

export const RUNWAY_MODEL_ID_SET: ReadonlySet<string> = new Set(ALL_RUNWAY_MODEL_IDS)

export const RUNWAY_MODEL_BY_PRICE_FAMILY: ReadonlyMap<string, RunwayModelOption> = new Map(
  RUNWAY_VIDEO_MODELS.map((m) => [m.priceFamily, m])
)

export const RUNWAY_PROVIDERS: readonly string[] = Array.from(
  new Set(RUNWAY_VIDEO_MODELS.map((m) => m.provider))
)
