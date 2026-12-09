# Sub2API Runway 定制版更新说明（2026-12-09）

> 基线提交：`a882eefbd`（分支：`main`）  
> 本次更新聚焦于 **管理员分账大盘、号池与上游倍率统一运维、Runway 视频高速缓存与直链下载、Runway 自有号成本核算、油猴自动登录同步**，以及两轮前后端深度 Bug 修复与体验优化。

---

## 一、管理控制台：文本 / 生图 / 视频三类业务独立分账仪表盘

由于文本（Token 中转）、生图（按张 / Token）、视频（自有号按秒售卖、按积分算进货成本）三类业务的计量单位与成本口径完全不同，本次为管理后台新增独立分账视图：

- **四态视图一键切换**：支持在 **「全部总览 / 文本模型 / 生图模型 / 视频模型（自有上游）」** 之间切换，切换后下方所有图表（趋势图、模型分布、分组分布、号池分布、用户消费榜、Top 12 用户趋势）以及「使用记录」明细全部同步隔离展示。
- **业务分账概览卡片**（`BillingSplitOverviewCard.vue`）：
  - 文本模型：展示请求数、总 Token、用户实付、上游成本与实际营收；
  - 生图模型：展示请求数、生图张数、用户实付、上游成本与实际营收；
  - 视频模型（自有上游）：展示生成条数、总时长（秒）、消耗积分、用户实付、自有号进货成本与实际营收。
- **后端新增接口与聚合透传**：
  - 新增 `GET /api/v1/admin/dashboard/billing-split`（仅管理员可访问）；
  - 全仪表盘接口（`snapshot-v2`、`trend`、`models`、`groups`、`users-trend`、`user-spending-ranking`、`account-pool`）均支持 `billing_mode` 过滤参数并纳入查询缓存键隔离。

---

## 二、费用口径清晰化 + 新增「实际营收」列（仅管理员可见）

- **列名统一清晰化**：
  - 原「实际」→ **用户实付**（用户在本平台真实扣费）
  - 原「成本」→ **上游成本**（向上游或自有号池支付的实际成本；视频业务标注为「自有号成本」）
  - 原「标准」→ **基准原价**（按官方/分组基准单价未叠倍率前的参考价）
- **新增「实际营收」列**：
  - 公式：`实际营收 = 用户实付 − 上游成本`（正盈利绿字 `+`，亏损红字 `-`，悬浮显示毛利率百分比）；
  - 覆盖范围：管理控制台统计卡片、模型分布表、分组分布表、端点分布表、号池分布表、用户下钻明细表、使用记录汇总卡与明细表。
- **严格权限隔离**：上游成本、实际营收、号池分布、上游倍率、业务分账与 Runway 进货成本配置接口与界面**严格仅对管理员开放**（普通用户请求后台管理接口返回 `403`，普通用户界面完全隐藏相关字段）。

---

## 三、一站式号池分布与上游倍率总览（仅管理员）

- 新增后端接口 `GET /api/v1/admin/dashboard/account-pool`，在管理控制台集中呈现所有已接入账号池的：
  - 所属平台与分组、请求数、Token / 积分消耗、用户实付、上游成本、实际营收；
  - **上游倍率探测状态与实时倍率**（支持平峰 / 高峰倍率展示、单账号一键探测与批量探测，复用 `UpstreamBillingRateCell`）；
  - **Runway 账号专属信息**：套餐类型、剩余 Credits 进度条、到期时间及自有号单积分成本标签；
  - **用户命中下钻**：点击任意号池行即可展开查看具体是哪些用户的请求打到了该账号，并支持一键跳转至该账号的使用记录明细。

---

## 四、Runway 自有号独立进货成本核算 & 41 模型定价推算器

- **自有号按积分算进货成本**（`runway_cost_basis.go`）：
  - 支持在「账号管理」编辑/新建 Runway 账号时单独填写 **买号成本（USD）+ 账号总积分**（支持 0 元号），保存于账号 `extra.runway_cost_basis`；
  - 未单独填写的 Runway 账号自动回退至 **全局默认单积分成本**（默认 `100 USD / 10,000 积分 = 0.01 USD/积分`），支持在管理控制台视频卡片右上角行内实时调整（`GET/PUT /api/v1/admin/runway/cost-config`）；
  - Runway 视频任务结算时，按 `实际消耗积分 × 单积分成本` 写入 `account_stats_cost`，使视频模型的上游成本与实际营收真实可核算。
- **按账号总价一键推算 41 个视频模型价格**（`GroupsView.vue` / `groupsVideoModelPricing.ts`）：
  - 在分组视频定价面板新增「按账号总价 / 总积分 / 运维成本 / 利润倍率」一键批量推算并填充全部 41 个 Runway 模型各分辨率每秒售价的能力。

---

## 五、Runway 视频高速预缓存、签名直链与 AI Agent 自动落盘

为解决直接从 Runway 官方源预览/下载视频缓慢且不改动 Codex / Antigravity / Workbuddy 等外部 Agent 本体的需求：

- **服务端异步预拉取与磁盘缓存**（`runway_media_cache.go`）：
  - 视频任务结算完成后，服务端后台异步将成品 MP4 预拉取至本地缓存目录（带 `singleflight` 并发去重、原子落盘、单文件上限 200 MiB、24 小时 TTL、总容量上限 2 GiB 自动 LRU 淘汰）。
- **免 Header HMAC 签名直链 & 原生断点续传**：
  - 新增 `GET/HEAD /api/v1/runway/media/:task_id`（HMAC-SHA256 签名校验 + 有效期控制，防篡改）与 `GET /v1/tasks/:task_id/content`、`GET /v1/videos/:id/content`；
  - 响应支持原生 HTTP Range（`206 Partial Content`）与 `X-Runway-Media-Cache: HIT/MISS` 标识，浏览器拖动进度条和客户端下载显著加速；
  - 任务查询响应自动将 `video_url` / `output` 改写为本站高速签名直链，同时保留 `upstream_video_url` 作为上游原始地址备份。
- **AI Agent 引导优化**（`UseKeyModal.vue`）：
  - 更新「使用 Key」面板中的 AI Agent 一键提示词与调用示例，指导 Agent 生成完成后自动将本站高速 `video_url` 下载保存为本地 `.mp4` 文件。

---

## 六、Runway 官方页登录升级：油猴脚本一键安装 + 自动抓包同步

彻底告别手动复制粘贴 Token / cURL 的繁琐流程，支持 Google / Apple / 邮箱任意登录方式：

- **动态托管油猴脚本**（`GET /api/v1/runway/helper.user.js`，免鉴权公开路由）：
  - 按当前访问域名自动生成无端口的 Chromium MV3 标准 `@match`（如 `https://dumisy.cn/*` 或 `http://127.0.0.1/*`），同时兼容 **Tampermonkey（篡改猴）、Violentmonkey（暴力猴 2.50+ MV3）、ScriptCat（脚本猫）** 及 Edge / Chrome 浏览器；
  - 脚本在 Runway 官方页通过 **`fetch` 请求头拦截 + `XMLHttpRequest` 拦截 + 登录响应提取 + 存储兜底扫描** 多路捕获会话 JWT，并通过 `GM_addValueChangeListener` 与 `postMessage` 双通道跨标签无感回传（即使 Google/Apple 登录切断 `window.opener` 也能稳定送达）。
- **极简登录 UI**（`RunwayAccountFields.vue`）：
  - 自动检测油猴脚本安装状态，已安装显示绿色就绪徽章；未安装提供「一键安装 (.user.js)」与「复制脚本（适配 Edge / 暴力猴 `+` 粘贴安装）」按钮；
  - 点「去 Runway 官方页登录并自动导入」后实时等待回传，登完 1~2 秒内自动填好 Token、Workspace ID、套餐与剩余积分；旧的书签与手动粘贴入口默认折叠收起至底部备用区。

---

## 七、关键 Bug 修复与体验优化

1. **生图模型饼图空白与趋势图贴 0 轴修复**：
   - 修复按张计费生图模型（`total_tokens = 0`）在 `ModelDistributionChart`、`GroupDistributionChart`、`EndpointDistributionChart` 默认按 Token 绘制时画出空白 `<canvas>` 的问题：当 Token 总和为 0 时自动回退按「用户实付金额」（若仍为 0 则按请求数）绘制；
   - `TokenUsageTrend` 在 Token 全为 0 但存在生图请求/消费时自动切为「用户实付（USD）+ 请求数」双轴趋势折线图；
   - 切换至生图/视频视图时自动同步图表指标按钮为「按实际消费」。
2. **使用记录（`UsageView`）筛选联动与路由同步修复**：
   - 修复 URL 带 `account_id` 时未在界面显式提示导致切换文本/生图误以为无数据的问题：新增顶部单账号锁定胶囊、账号框自动回显账号名，以及单账号查出 0 条时的全宽高亮一键清除提示横幅；
   - 修复同路由跳转（例如从 `/admin/usage?account_id=1` 点左侧菜单回到 `/admin/usage`）未监听 `route.query` 导致旧 `account_id` 残留锁死的问题；
   - 修复切换业务分类时下方模型分布图、分组图与趋势图漏传 `billing_mode` 的问题。
3. **Runway 账号探测与工作区保护加固**：
   - 修复 `InspectAccountRunway` 多工作区场景下显式指定 `teamID` 时误回退 `Teams[0]` 覆盖已绑定工作区元数据的风险；
   - 刷新工作区快照写库失败时记录告警并返回清晰提示，不再静默忽略；
   - 修复 Composite 网关 `videoStatusHandler` 漏读 `request_id` 的问题并打通 `/v1/videos/:id/content` 路由。

---

## 八、测试与验证摘要

- **后端 Go 单测 & 静态检查**：
  - `runway_cost_basis_test.go`、`runway_media_cache_test.go`、`runway_media_test.go`、`runway_helper_script_test.go`、`account_pool_overview_test.go`、`runway_web_test.go`、`routes/...`、`go vet` 全部通过。
- **前端 Vitest 单测 & 类型检查 & 生产构建**：
  - `localeKeyCompleteness`、`BillingSplitOverviewCard`、`AccountPoolOverviewCard`、`ModelDistributionChart`、`GroupDistributionChart`、`TokenUsageTrend`、`DashboardView`、`UsageView`、`RunwayAccountFields`、`RunwayQuotaCell`、`CreateAccountModal`、`EditAccountModal`、`groupsVideoModelPricing`、`vue-tsc -b`、`vite build` 全部通过。
- **本地全链路实测**：
  - 在隔离本地测试环境（`127.0.0.1:18088`）完成管理端/普通用户权限隔离验证、三类业务分账大盘验证、生图饼图/趋势图渲染验证、视频缓存 206 Range 播放验证与 Edge 暴力猴 MV3 脚本输出及语法校验。
