# 自建 Runway 订阅网关，嵌进 sub2api —— 实施方案

陛下定夺（2026-12-04）：不走 useapi、不注册 Dev，自建一套类 new-api 的网关，最好兼容 sub2api、直接嵌进去，用网站 Max 订阅的 6,906 credits（2027-01-04 到期）出片。

## 一、实核源码后的结论

臣已把 sub2api 源码拉下来实查（commit eb413d9，2026-12-04 当天主干）。

### 1. 插件路走不通，不要走
- sub2api 插件是独立进程 `.s2plugin` 包，宿主经 gRPC 调用，见 `docs/PLUGIN_DEVELOPMENT.md`、`backend/pkg/pluginapi/v1/plugin.proto`。
- 宿主目前只处理 `openai.oauth.outbound_transport.v1`（`backend/internal/service/plugin_manifest.go:18`），文档原话：声明其他能力不会自动产生新路由，后续增加 Provider 支持时，要在协议、能力清单和宿主路由完成适配后才行。
- 结论：单做一个 Runway 插件塞不进去，必须改宿主路由。插件只能作为最后的打包形式，不能作为嵌入方式。

### 2. 正确路：fork sub2api，仿 Seedance 前例改源码
Seedance 就是这么嵌进去的，不是新平台，而是 OpenAI 平台 API Key 账号上的一个端点能力：
- `docs/seedance-api.md`：创建 OpenAI 平台 API Key 账号，Base URL 填 Ark 地址，账号端点能力勾选 Seedance (Ark)，模型映射后走原生异步任务协议。
- `backend/internal/service/seedance.go`：`SeedanceEndpointCreate/Status/Delete`、`OpenAIEndpointCapabilitySeedance`、`SeedanceTaskKey()`，`ForwardSeedance` 原样转发 Ark 协议。
- `backend/internal/server/routes/gateway.go:398-400`：路由 `POST/GET/DELETE /api/v3/contents/generations/tasks[/:task_id]`。
- 计费：创建时不扣，首次查询到 succeeded 后按上游 usage 计费，重复查询去重；Redis 存任务绑定及模型快照，默认 24 小时；不后台轮询；不开放任务列表防泄露。
- Grok 视频同理：`backend/internal/service/grok_media.go`（`GrokMediaEndpointVideosGenerations/Status/Content`）、`backend/internal/service/video_billing.go`（按秒/分辨率计费族）、路由 `backend/internal/server/routes/gateway.go:293-303, 450-461` 的 `/v1/videos[/generations|/edits|/extensions]`。

Runway 仿这个模式嵌进去，改动面是可控的、项目内已有先例的。

## 二、架构：三层

```
下游客户端 (new-api 格式 / OpenAI 视频格式 / Claude Code 等)
        ↓
sub2api fork（平台、账号、调度、计费、任务绑定、路由）
        ↓  Runway Web Adapter（本项目新增的核心）
app.runwayml.com 网站内部接口（session cookie 登录态）
```

### 第 1 层：Runway Web Adapter（最难、最先做）
网站没有公开的订阅版 API，只能逆向内部接口。两种实现，二选一，先做 A：
- **A. Cookie 重放（首选）**：浏览器登录后，用 DevTools 抓包，摸清生成视频时网站调的内部接口：上传首帧、创建任务、查询状态、下载成片。再用 session cookie 重放。快，但接口没文档、前端一改就断，要持续维护。
- **B. 无头浏览器自动化（备选）**：Playwright 驱动真 Chromium，像人一样填提示词、点生成、等出片、下载。改版不易断，但慢、并发低（单账号同时 1–2 个任务）、要过 Turnstile、保会话、保 IP 稳定。

Adapter 必须提供的能力：
- 登录态：session cookie 保存、刷新、过期重登（Turnstile 只能人过，过期要陛下接管一次）。
- 上传：图生视频的首帧要先上传到 Runway 的存储（预签名 URL 流程要抓包确认）。
- 创建任务：文生 / 图生，模型 Gen-4.5 / Gen-4 Turbo / Gen-4，时长 2–10 秒，分辨率、比例（竖屏 9:16 要支持，接抖音）。
- 轮询：异步，1–5 分钟，状态机 queued / running / succeeded / failed / cancelled。
- 下载：成片链接 24–48 小时过期，成功后立即下载到本地 / 对象存储，再给下游返回可下载地址。
- 余额：查询 workspace credits 剩余、并发槽位。

### 第 2 层：网关协议（对外长什么样）
对外先兼容 Runway Dev API 格式（这样 new-api 客户端不用改）：
- `POST /v1/text_to_video`、`POST /v1/image_to_video`，返回 task id；
- `GET /v1/tasks/:id` 查询状态，成功后返回视频 URL；
- 模型名：`gen4.5`、`gen4_turbo`、`gen4`，另加 Seedance / Kling / Veo（网站套餐里有的，按套餐来）。
- 同时映射到 sub2api 已有的 `/v1/videos/generations`（Grok 那套路由），让 sub2api 下游客户端也能调。

### 第 3 层：嵌进 sub2api（fork 改源码，插入点清单）

| 改动 | 文件 | 内容 |
|---|---|---|
| 注册平台 | `backend/internal/domain/platforms.go` `platformList` | 加一条 `{ID: "runway", DisplayName: "Runway", Gateway: PlatformGatewayOpenAI}`；注释写明：新增平台登记一条即可在分组、额度、路由等位置生效 |
| 平台常量 | `backend/internal/domain/constants.go`、`backend/internal/service/domain_constants.go` | 加 `PlatformRunway = "runway"` |
| 账号类型 | `backend/internal/domain/constants.go`（AccountType…） | 加新类型 `session`（订阅会话型），或复用 `apikey` 类型、凭据里放 `session_cookie`；推荐新类型，语义清晰，调度、配额、刷新策略要显式列出 |
| 账号凭据 | `backend/internal/service/account.go` `Account.Credentials map[string]any` | 存 `session_cookie`、`workspace_id`、`team_id`（ncnfj），不需数据库迁移（凭据是 map）；加 `SupportsRunway()` 之类的判定函数，仿 `SupportsOpenAIEndpointCapability`（`account.go:1956` 附近） |
| 端点能力 | `backend/internal/service/` 新增 `runway.go`，仿 `seedance.go` / `grok_media.go` | 定义 `RunwayEndpointCreate/Status/Delete`、`OpenAIEndpointCapabilityRunway = "runway"`、`RunwayTaskKey()`，实现 `ForwardRunway`：翻译请求 → 调 Adapter → 翻译响应 |
| 路由 | `backend/internal/server/routes/gateway.go` | 仿 Seedance（398–400 行）加 Runway 任务路由；复用 Grok 视频路由（293–303、450–461 行）做 `/v1/videos/generations` 映射 |
| 计费 | `backend/internal/service/video_billing.go` | 加 Runway 计费族：Gen-4.5 12 credits/秒、Gen-4 Turbo 5 credits/秒；创建不扣，首次查到 succeeded 才扣，重复查询去重，仿 Seedance |
| 任务绑定 | Redis，仿 `SeedanceTaskKey` | `runway:<task_id>` → 账号、用户、分组、模型快照，24 小时；查询/删除只能访问同一用户、同一 Key、同一分组创建的任务，不开放任务列表 |
| 调度 | 调度缓存、账号选择 | 单账号并发上限 1–2（网站限制），按账号轮询 / 故障转移；会话过期、Turnstile、429 要进账号停调度逻辑，不要无限重试 |
| 前端 | `frontend/` 账号管理、分组媒体权限 | 加 Runway 平台、端点能力勾选、模型映射、视频价格配置；仿 Seedance 的“默认不启用，避免误调度” |

## 三、里程碑

- **M0 抓包 PoC（先做，成败分水岭）**：在陛下 Chrome 里跑一次 Gen-4.5 生成，DevTools 抓包，确认内部接口、鉴权头、上传、轮询、下载全链路能用 session cookie 复现一次。能复现 → 继续；复现不了 → 立刻止损，不要往下搭。
- **M1 独立网关**：把 Adapter + Dev 兼容协议做成独立 Go 服务，先在本地跑通文生、图生各一次，6,906 credits 能花出去。
- **M2 嵌进 sub2api fork**：按上表改源码，平台、账号、路由、计费、任务绑定全接上，编译通过，`go test ./...` 过。
- **M3 联调**：经 sub2api 下游 Key 调一次完整流程：创建 → 轮询 → 下载，核对计费、任务隔离、多账号轮询。
- **M4 部署**：部署到新购的 sub2api 服务器（Contabo 美国 VPS 4 档，见 sub2api 购机目标），PostgreSQL + Redis 照 sub2api 部署要求配，Nginx 反代，加监控告警。

## 四、风险（先说在前头）

- **条款风险最大**：Runway 条款禁机器人、爬虫和自动化访问，开发者 API 才是编程调用的正路。自建网站订阅反代和 useapi 一样在红线外，有封号风险；Max 账号被封，6,906 credits 和订阅俱失。这是陛下要自建就必须接受的前提。
- **接口不稳定**：内部接口无文档，随时可改；Turnstile 随时可拦；session 会过期。M0 之后要留持续维护成本，不是搭完就不用管。
- **时间**：M0 顺利 1–2 天；M1–M2 以周计；M4 部署另计。6,906 credits 2027-01-04 到期，搭完前先用网站 / 官方 MCP 花一部分，别等网关搭好才花。
- **不要重复造轮子**：计费、调度、任务绑定、账号管理全部复用 sub2api 现成的，只新增 Runway Adapter 和一层翻译，不要另起一套用户、计费、支付系统。

## 五、下一步（等陛下点头）

1. 陛下点头做 M0 抓包 PoC；
2. 臣派工：兵部（工程）做抓包 + Adapter，户部（数据）做计费与任务绑定，刑部（合规）先把条款风险和账号隔离写进 README；
3. PoC 结果回奏：能复现 → 进 M1；不能复现 → 止损，改走 useapi 或 Dev。
