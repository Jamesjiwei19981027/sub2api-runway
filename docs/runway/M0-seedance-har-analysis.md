# M0 Seedance 动态抓包分析（HAR 实测，2026-12-05）

来源：陛下 2026-12-05 12:40 发来的 HAR（`workspace/user/files/app.runwayml.com_0_bqvt.har`，337 条请求）。
本次生成：Seedance 2.5 文生视频，提示词「海浪轻轻拍打沙滩」，720p、16:9、5 秒，150 credits，
生成前 6,756 → 生成后 6,606。任务从创建到 SUCCEEDED 约 165 秒。

**本文件只记结构，不记任何 token / Cookie / JWT / 下载链接值。HAR 原文件含登录凭据，只发给臣、不得转给别人。**

## 1. 主流程（按时间顺序，均为 api.runwayml.com）

1. `GET /v1/teams`、`GET /v1/profile/features?asTeamId=`（余额：见 §4）
2. `POST /v1/sessions`，请求体 `{asTeamId, taskIds: []}` → 返回 `session.id`
3. `POST /v1/sessions/{sessionId}/assetGroup` → 返回本次用的 `assetGroupId`
4. `POST /v1/tasks`（见 §2）→ 返回 task，`status: PENDING`，`progressRatio: "0"`
5. `POST /v1/billing/estimate_feature_cost_credits`（见 §3）→ `cost: 150`
6. `GET /v1/tasks/can_start` → `{canStartNewTask: true, currentLimit: 30, currentInProgressTasks: 1}`
7. `GET /v1/tasks/{taskId}?asTeamId=` 轮询 121 次，约每 1.31 秒一次（中位 1.31s，最长 1.71s），
   状态 `PENDING`（04:28:27）→ `RUNNING`（04:28:29）→ `SUCCEEDED`（04:31:12）
8. 成功后 task.artifacts[0] 给出成品：`filename` 为 `Seedance 2_5 - … (Preview).mp4`，
   `metadata: {width: 1280, height: 720, durationSeconds: 5, hasAudio: true, codec: h264,
   isOutputFormatProxy: true, proxyFormat: mp4}`，另有 `previewUrls`（jpg 封面）。
   成品 URL 带 `_jwt` 短期签名参数，须随任务现取、不可硬编码。

## 2. 创建任务：POST /v1/tasks（已实测）

请求头（只记名字）：`accept, content-type, origin, referer, sec-ch-ua*,
sec-fetch-*, user-agent, x-runway-vs-session-id, x-runway-workspace`。
注意：本次建任务**没有**带 `x-runway-client-id`（建会话时有），也没有
`x-runway-source-application`。

请求体（字段名）：
```json
{
  "taskType": "seedance_2_5",
  "options": {
    "name": "Seedance 2_5 - 海浪轻轻拍打沙滩",
    "textPrompt": "海浪轻轻拍打沙滩",
    "duration": 5,
    "aspectRatio": "16:9",
    "resolution": "720p",
    "generateAudio": true,
    "output_format": "mov",
    "exploreMode": false,
    "creationSource": "tool-mode",
    "assetGroupId": "<POST /v1/sessions/{id}/assetGroup 返回的值>"
  },
  "asTeamId": "<team id>",
  "sessionId": "<POST /v1/sessions 返回的 session.id>"
}
```

响应 task 字段：`id, name, image: null, createdAt, updatedAt, taskType,
options{ textPrompt, referenceImages: [], referenceVideos: [], referenceAudio: [],
resolution, aspectRatio, output_format, duration, generateAudio, name,
creationSource, assetGroupId, recordingEnabled: true },
status, error: null, progressText: null, progressRatio, createdBy,
estimatedTimeToStartSeconds: 0, artifacts: [], sharedAsset: null, sourceAssetId: null`。

图生时 `referenceImages` 应填图（本次文生为空数组），其余字段同构，待图生实测确认。

## 3. 计价：POST /v1/billing/estimate_feature_cost_credits

请求体：`{feature: "seedance_2_5", count: 1, asTeamId, taskOptions: {duration: 5,
resolution: "720p", aspectRatio: "16:9", generateAudio: true}}`
响应：`{cost: 150, unit: "credit", quantityUnit: "credit", canUseExploreMode: false,
promotionCoverage: null, promotionDiscount: null}`。
即 Seedance 2.5、5 秒、720p、有音频 = **150 credits（30 credits/秒）**，与两次实测扣费一致。

## 4. 余额：GET /v1/profile/features

`planCreditsResetAt: 2027-01-04T08:55:16Z`；
`features.permitted.numPlanCredits: 9500`（Max 每月总额，实证），
`features.used.numPlanCredits: 2894`（抓包时点），9500 − 2894 = 6606，与生成后余额一致。

## 5. 其他已确认的头与版本

- `x-runway-workspace` 值 = team id；`x-runway-source-application: web`；
  `x-runway-source-application-version` 本次为一串 64 位十六进制 buildHash（见 HAR，不抄入本文）。
- `POST /v1/short_jwt` 每 4 分钟左右调一次，响应只有 `{token}` 一个键——
  该 token 用于成品下载签名，与 API 鉴权不是同一物，不要混用。
- 网站轮询极密（1.3 秒一次、121 次）：网关照抄会放大风控面，M1/M3 须把轮询放宽到 ≥15 秒
  （刑部合规清单），且单账号并发 ≤1。

## 6. 鉴权已证实（2026-12-05 16:35，陛下手工核对，旧账号）

陛下在已登录页点开 `GET /v1/profile_for_members?asTeamId=` 的请求头，确认：

- 有 `Authorization` 头，scheme 为 **Bearer**，值是一个 JWT（HS256），**无 Cookie 头**——
  鉴权只靠这个 Bearer JWT，与 M0 静态逆向的结论一致。
- JWT 载荷结构（只记字段名与含义，不记值）：`id` = team id（与 `x-runway-workspace`、
  `asTeamId` 同值）、`email`、`exp`、`iat`、`sso: false`、`aud: "app-session"`。
- 有效期 **30 天**：本次这枚签发于 2026-12-04 23:08 CST，**2027-01-03 23:08 CST 过期**，
  比 credits 到期（2027-01-04）早一天；JWT 无刷新，过期只能人工重新从浏览器里导出。
- 其余请求头（只记名字）：`x-runway-client-id`（UUID）、`x-runway-vs-session-id`（UUID）、
  `x-runway-workspace`（team id）、`x-runway-source-application: web`、
  `x-runway-source-application-version`（与 HAR 里的 buildHash 一致）。

**M0 由此闭环：接口结构已通、鉴权已通。**M1 真实 Adapter 与 M3 联调可以开工，
但网关须把 token 当作人工轮换的凭据（30 天一换、过期即停），且 token 值绝不进代码、文档与记忆。
本文件与 MEMORY 均不记录 token 值。

### 剩余待验证（不影响 M0 闭环）

- 用一枚新导出的 Bearer token 只重放 `GET /v1/profile/features?asTeamId=`，验证 curl 复现；
  图生（`referenceImages` 填图）的请求结构待一次图生实测确认。

## 7. 新账号后续（2026-12-05 21:28，陛下发来新 HAR）

新账号 HAR（23 条请求，仅页面加载，无生成）确认：
- team id **74836771**（asTeamId 与 x-runway-workspace 一致，旧账号 74773480 作废）
- 邮箱 m18673454515_1@163.com，用户名 ghhfnfnt，工作区 bcbc
- 套餐 `max-9.5k-monthly`，到期 `2027-01-06T07:50:33Z`（账单页另写 2027-01-05 续订，两处差一天，以账单页为准待核）
- can_start 查询特征为 `feature=seedance_2`（与 taskType `seedance_2_5` 不同名，注意区分）
- 与旧 HAR 一样，Chrome 导出 HAR 时剥离了 Authorization 头，**新账号的 Bearer JWT 仍未拿到**，curl 复现与真实生成联调仍须陛下手工提供请求头（同旧账号上次的法子），token 值绝不进文件与记忆。
- 余额：浏览器 20:49 显示 6,236 credits（17:12 为 9,500，少 3,264，陛下确认是自己生成的）。

## 8. 后续：M1/M3（2026-12-05，新账号）

详见 `M1-M3-progress.md`。真实 Adapter 已在独立网关与 fork 两处实现，
Seedance 费率已按实测修正为 720p 30 credits/秒；联调中发现并修复了一个
关键 bug——真实上游响应全部是嵌套形态（`{"session": {...}}` /
`{"assetGroup": {...}}` / `{"task": {...}}`），初版 mock 用的平铺形态是错的，
按初版上线第一次真实创建即会失败。

旧账号已作废：其 team id 与 token 绝不再用；M1/M3 的端到端真实联调已停下，
待拿到新账号的 team id 与 Bearer JWT、并经用户确认一次 150 credits 的
最小测试生成后才可跑。
