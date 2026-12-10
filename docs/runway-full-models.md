# Runway 全量 41 模型反向代理与版本记录（内部维护文档）

> 本文档用于内部清晰记录当前版本、Runway 网站渠道全量视频模型代理架构、定价家族与验证记录。前端侧边栏左上角已移除 `<VersionBadge>` 展示，版本信息仅通过 `backend/cmd/server/VERSION`、`-version` 启动参数、管理端版本接口与本文档进行内部维护。

---

## 1. 内部版本记录

- **基线版本**：`0.2.24`（`backend/cmd/server/VERSION`）
- **本次变更**：
  1. **Runway 全量 41 个视频模型代理补全**（9 大厂商：ByteDance Seedance、Kling、Runway Gen-4/4.5、Google Veo/Gemini Omni、Alibaba HappyWan/Wan/HappyHorse、xAI Video、MiniMax Hailuo/H3、Lightricks LTX-2.5、Black Forest Labs FLUX 3 Video；含 37 个文生/图生两用模型 + 4 个纯图生视频模型）。
  2. **多网关协议入口统一打通**：
     - `POST /v1/text_to_video`、`POST /v1/image_to_video`、`GET /v1/tasks/:task_id`（`DELETE` 保持 501）
     - `POST /v1/videos`、`POST /v1/videos/generations`、`GET /v1/videos/:request_id`、`GET /v1/videos/generations/:request_id`
     - `POST /v1/responses`（非流式 & SSE 流式，支持全部 41 模型及多模态 `input_image` 与可选视频参数透传）
     - `POST /v1/chat/completions`（非流式 & SSE 流式 `chat.completion.chunk`，支持全部 41 模型及多模态 `image_url`）
     - `GET /v1/models`（Runway 分组按标准 OpenAI 模型对象格式返回，`owned_by: "runway"`，携带 `display_name`）
     - Composite 聚合分组支持通过 `DetectModelPlatform` 自动将全部 41 个 Runway 模型路由至 `runway` 平台。
  3. **图生视频（I2V）、首尾帧与多图参考完整链路**：
     - 支持 `data:image/*;base64,...`（单张最大 16 MiB，`/v1/videos` 与 `/v1/image_to_video` 请求体上限 64 MiB）及公网 HTTPS 图片 URL（内置私网/回环/链路本地地址 SSRF 防护与重定向二次校验）。
     - 自动走 Runway 官网上传与资产注册链路：`POST /v1/uploads?asTeamId=...` → S3 `PUT` → `POST /v1/uploads/{id}/complete` → 对需 `assetId` 的模型自动 `POST /v1/datasets` 注册真实资产 UUID（多图最高 3 路并发并严格保序）。
     - 支持多图参考（`reference_images` / `referenceImages` / `references` / `images`，严格保序映射提示词 `@图片1/@图片2/@Image 1/@Image 2`，上游省略 `type` 字段进入多图参考模式）与首尾帧（`first_frame` + `end_frame` / `last_frame`），严格遵循各模型官网互斥与数量上限约束：
       - Seedance 2.5（最多 30 图 + 首尾帧）、Seedance 2.5 Flash（最多 10 图 + 首尾帧）、Seedance 2.0/Fast/Mini（最多 9 图 + 首尾帧）
       - HappyWan / HappyWan Prime（最多 50 图 + 首尾帧）、Wan 3.0 / Wan 3.0 Prime（最多 10 图 + 首尾帧）
       - Kling 4.0（最多 10 图，尾帧 `last_frame`，支持首尾帧与参考图混用）、Kling 4.0 Flash（`startFrame` + 最多 10 图）
       - Gemini Omni 1.2/1.1/Flash（最多 5 图）、Grok Imagine 1.5（最多 7 图，支持 `tag`）、MiniMax H3/Highspeed/Lite（最多 9 图，自动提取宽高元数据 + 首尾帧）
       - Veo 3.1（`startFrame` + `endFrame`）、MiniMax H3 Max & LTX-2.5 Pro/Fast（首尾帧）
     - `/v1/chat/completions`、`/v1/responses`、`/v1/messages` 多模态消息附带 2 张及以上图片时，自动按序桥接为 `reference_images`。
  4. **前后端管理体验升级**：
     - 账号新建/编辑弹窗支持按 9 大厂商分组、搜索、全选/仅文生视频/按厂商勾选全部 41 个模型；新建 Runway 账号默认勾选全部 41 个模型。
     - 管理端分组视频按模型定价按当前分组平台自动过滤，展示每个模型的真实分辨率档位（`360p` / `480p` / `720p` / `768p` / `1080p` / `1440p` / `2k` / `4k`），并内置「按每 100 Runway credits USD 单价一键填充全部模型」工具。
  5. **移除前端左上角版本徽章展示**：
     - 从 `frontend/src/components/layout/AppSidebar.vue` 移除 `<VersionBadge :version="siteVersion" />`，不再在页面左上角暴露长版本串。

---

## 2. 全量 41 个 Runway 视频模型清单

所有模型参数、上游 `taskType` 构造与 `credits/s` 费率均以 `backend/internal/service/runway_models.go` 为单一数据源，并与 `frontend/src/constants/runwayModels.ts` 保持 1:1 镜像。

| 厂商 | 模型 ID | 展示名称 | 模式 | 时长 | 支持分辨率 | 定价家族 (`video_model_prices`) |
| --- | --- | --- | --- | --- | --- | --- |
| ByteDance | `seedance-2-5` | Seedance 2.5 | T2V / I2V | 4–30s | 480p / 720p / 1080p / 4k | `runway-seedance-2-5` |
| ByteDance | `seedance-2-5-flash` | Seedance 2.5 Flash | T2V / I2V | 4–30s | 480p / 720p | `runway-seedance-2-5-flash` |
| ByteDance | `seedance-2` | Seedance 2.0 | T2V / I2V | 4–15s | 480p / 720p / 1080p / 4k | `runway-seedance-2` |
| ByteDance | `seedance-2-fast` | Seedance 2.0 Fast | T2V / I2V | 4–15s | 480p / 720p | `runway-seedance-2-fast` |
| ByteDance | `seedance-2-mini` | Seedance 2.0 Mini | T2V / I2V | 4–15s | 480p / 720p | `runway-seedance-2-mini` |
| Kling | `kling_4` | Kling 4.0 | T2V / I2V | 3–30s | 720p / 1080p / 4k | `runway-kling-4` |
| Kling | `kling_4_flash` | Kling 4.0 Flash | T2V / I2V | 3–30s | 720p / 1080p / 4k | `runway-kling-4-flash` |
| Kling | `kling_3_0_turbo` | Kling 3.0 Turbo | T2V / I2V | 3–15s | 720p / 1080p | `runway-kling-3-0-turbo` |
| Kling | `kling_3_0_standard` | Kling 3.0 Standard | T2V / I2V | 3–15s | 720p | `runway-kling-3-0-standard` |
| Kling | `kling_3_0_pro` | Kling 3.0 Pro | T2V / I2V | 3–15s | 1080p | `runway-kling-3-0-pro` |
| Kling | `kling_3_0_4k` | Kling 3.0 4K | T2V / I2V | 3–15s | 4k | `runway-kling-3-0-4k` |
| Kling | `kling_o3_standard` | Kling O3 Standard | T2V / I2V | 3–15s | 720p | `runway-kling-o3-standard` |
| Kling | `kling_o3_pro` | Kling O3 Pro | T2V / I2V | 3–15s | 1080p | `runway-kling-o3-pro` |
| Kling | `kling_o3_4k` | Kling O3 4K | T2V / I2V | 3–15s | 4k | `runway-kling-o3-4k` |
| Kling | `kling_2_6_pro` | Kling 2.6 Pro | T2V / I2V | 5 / 10s | 1080p | `runway-kling-2-6-pro` |
| Kling | `kling_2_5_turbo_pro` | Kling 2.5 Turbo Pro | T2V / I2V | 5 / 10s | 720p | `runway-kling-2-5-turbo-pro` |
| Kling | `kling_2_5_turbo_standard` | Kling 2.5 Turbo Standard | 仅 I2V | 5 / 10s | 720p | `runway-kling-2-5-turbo-standard` |
| Runway | `gen4.5` | Gen-4.5 | T2V / I2V | 2–10s | 720p | `runway-gen4.5` |
| Runway | `gen4` | Gen-4 | 仅 I2V | 5 / 10s | 720p | `runway-gen4` |
| Runway | `gen4_turbo` | Gen-4 Turbo | 仅 I2V | 5 / 10s | 720p | `runway-gen4-turbo` |
| Google | `veo3_1` | Veo 3.1 | T2V / I2V | 4 / 6 / 8s（1080p 仅 8s） | 720p / 1080p | `runway-veo3-1` |
| Google | `gemini_omni_1_2_flash` | Gemini Omni 1.2 Flash | T2V / I2V | 3–12s | 360p / 720p / 1080p / 4k | `runway-gemini-omni-1-2-flash` |
| Google | `gemini_omni_1_1_flash` | Gemini Omni 1.1 Flash | T2V / I2V | 4–10s | 720p / 1080p | `runway-gemini-omni-1-1-flash` |
| Google | `gemini_omni_flash` | Gemini Omni Flash | T2V / I2V | 4–10s | 720p / 1080p | `runway-gemini-omni-flash` |
| Alibaba | `happywan` | HappyWan | T2V / I2V | 3–15s | 480p / 720p / 1080p | `runway-happywan` |
| Alibaba | `happywan_prime` | HappyWan Prime | T2V / I2V | 3–15s | 480p / 720p / 1080p | `runway-happywan-prime` |
| Alibaba | `wan_3_0` | Wan 3.0 | T2V / I2V | 3–15s | 480p / 720p / 1080p | `runway-wan-3-0` |
| Alibaba | `wan_3_0_prime` | Wan 3.0 Prime | T2V / I2V | 3–15s | 480p / 720p / 1080p | `runway-wan-3-0-prime` |
| Alibaba | `happyhorse_1_0` | HappyHorse 1.0 | T2V / I2V | 5 / 10s | 720p / 1080p | `runway-happyhorse-1-0` |
| Alibaba | `wan_2_6` | Wan 2.6 | T2V / I2V | 5 / 10 / 15s | 720p / 1080p | `runway-wan-2-6` |
| Alibaba | `wan_2_6_flash` | Wan 2.6 Flash | 仅 I2V | 2–15s | 720p / 1080p | `runway-wan-2-6-flash` |
| xAI | `xai_video_generation_1_5` | Grok Imagine Video 1.5 | T2V / I2V | 1–15s | 480p / 720p / 1080p | `runway-xai-video-1-5` |
| xAI | `xai_video_generation_1_5_lite` | Grok Imagine Video 1.5 Lite | T2V / I2V | 1–15s | 480p / 720p | `runway-xai-video-1-5-lite` |
| xAI | `xai_video_generation` | Grok Imagine Video | T2V / I2V | 1–15s | 480p / 720p | `runway-xai-video` |
| MiniMax | `minimax_hailuo_3_0` | MiniMax H3 | T2V / I2V | 5–15s | 768p / 2k | `runway-minimax-hailuo-3-0` |
| MiniMax | `minimax_h3_highspeed` | MiniMax H3 Highspeed | T2V / I2V | 4–15s | 480p / 768p | `runway-minimax-h3-highspeed` |
| MiniMax | `minimax_h3_lite` | MiniMax H3 Lite | T2V / I2V | 4–15s | 480p / 768p | `runway-minimax-h3-lite` |
| MiniMax | `minimax_h3_max` | MiniMax H3 Max | T2V / I2V | 5–15s | 480p / 768p | `runway-minimax-h3-max` |
| Lightricks | `ltx_2_5_pro` | LTX-2.5 Pro | T2V / I2V | 6 / 8 / 10s | 720p / 1080p | `runway-ltx-2-5-pro` |
| Lightricks | `ltx_2_5_fast` | LTX-2.5 Fast | T2V / I2V | 6–20s（偶数） | 720p / 1080p / 1440p / 4k | `runway-ltx-2-5-fast` |
| Black Forest Labs | `flux_3_video` | FLUX 3 Video | T2V / I2V | 5–20s | 720p / 1080p / 2k / 4k | `runway-flux-3-video` |

---

## 3. 上线部署提示（管理员操作清单）

部署新版本后，为了让存量 Runway 账号与分组立即代理出新增模型，请在管理后台执行两步配置：
1. **账号管理 → 编辑现有 Runway 账号**：点击「全选」（或按需勾选目标模型）并保存，更新账号 `model_mapping`。
2. **分组管理 → 编辑现有 Runway 分组**：在视频模型定价区域输入「USD / 100 积分」单价并点击「按积分单价一键填充」（或逐项微调），保存后即可按秒冻结并结算全部已勾选模型。

---

## 4. 验证记录

- **上游零积分接口探测**：全量 39 个独立 feature 通过 `GET /v1/tasks/can_start`，全量 37 个文生视频模型 × 全部分辨率及 4 个纯图生视频模型通过 `POST /v1/billing/estimate_feature_cost_credits` 校验。
- **真实上游出片端到端验证**（使用生产代码 `WebRunwayAdapter`，严格串行、间隔 32s、0 自动重试）：
  - `xai_video_generation_1_5_lite`（T2V，2s 480p）：`SUCCEEDED`，有效 `video/mp4` 成片（约 1.04 MB）
  - `gemini_omni_1_2_flash`（T2V，3s 360p）：`SUCCEEDED`，有效 `video/mp4` 成片（约 1.61 MB）
  - `gen4_turbo`（I2V，完整 `/v1/uploads` → S3 `PUT` → `/complete` 上传链路，5s）：`SUCCEEDED`，有效 `video/mp4` 成片（约 1.18 MB）
  - `kling_4`（T2V，3s 720p）：`SUCCEEDED`，有效 `video/mp4` 成片（约 1.16 MB）
- **自动化测试与构建**：
  - 后端：`go test -tags unit`（`domain`、`routes`、`service` 全部 41 模型用例、`handler`）、`go vet`、`go build -tags embed ./cmd/server` 全部通过。
  - 前端：`check:i18n`、`vue-tsc`、`vitest`（含 8 组关联套件 196 个用例）、`vite build` 全部通过；校验打包后的 `AppLayout` JS chunk 不再包含 `VersionBadge` 引用。
