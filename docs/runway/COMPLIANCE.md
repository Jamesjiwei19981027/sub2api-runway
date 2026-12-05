# Runway 网站订阅网关 — 合规审查与账号隔离方案

> 刑部（合规与账号隔离）· 2026-12-04
> 依据文件：`~/workspace/sub2api-runway-embed-plan.md`（方案，commit eb413d9 的 fork 只读核查）
> 审查对象：自建 Runway 网站订阅网关并嵌进 sub2api fork，用网站 Max 订阅 credits 出片
> 账号：网站账号（工作区 bfnf，Personal Max，剩余 6,906 credits，2027-01-04 到期）
> 本文件不是法律意见。条款原文以 Runway 官网当前版本为准；条款随时可改，须定期复核。

---

## 一、条款核查：原文与来源

核查时间：2026-12-04。主来源为 Runway 官网 Terms of Use 全文实取（`https://runway.com/terms-of-use`，页头标注 **Last updated October 23, 2026**）。以下引文均逐字抄自该页，未改写、未编造。中文为刑部解读，非条款原文。

| # | 条款位置 | 英文原文（逐字） | 对本项目的含义 |
|---|---|---|---|
| 1 | §1 Use of the Services | "you may use the Services, including the APIs, to build your own applications, products, and services ('Your Applications'), and make that functionality available to end users as part of Your Application, provided that Your Applications made available to end users must prominently display 'Powered by Runway' and link to runway.com" | **合规的编程调用路径是官方 API**。条款把“用 API 搭建应用”作为授权情形，并附“Powered by Runway”署名条件。 |
| 2 | §1.3(a) Certain Restrictions | "you shall not license, sell, rent, lease, transfer, assign, reproduce, distribute, host, or similarly exploit any Services except as permitted through the APIs" | 把网站订阅能力转售/转供给他人使用（例如把订阅网关开放给多人、按量售卖），不在“通过 API 许可”的范围内。**本项目网关只限账号持有人本人自用，是底线**。 |
| 3 | §1.3(d) Certain Restrictions | "you shall not modify, translate, adapt, merge, make derivative works of, disassemble, decompile, reverse compile or reverse engineer any part of the Services except to the extent the foregoing restrictions are expressly prohibited by applicable law" | 抓包逆向网站内部接口属于“reverse engineer”条款的字面射程。M0 抓包 PoC 本身即触及本条，须陛下知情后定夺。 |
| 4 | §1.3(e) Certain Restrictions | "you shall not use any manual or automated software, devices or other processes (including but not limited to spiders, robots, scrapers, crawlers, avatars, data mining tools or the like) to 'scrape' or download data from any web pages contained in the Website" | **网站订阅反代的核心动作（用程序代替浏览器访问网站）直接撞上本条**。本条无“个人自用例外”。 |
| 5 | §2.1 Registering Your Account; API Keys | "You may not share your Account, password, or API keys with anyone"；"You, and not Company, are responsible for all activities that occur under your Account, including through your API keys." | 账号、密码、API Key 不得与任何人共享；账号下的一切行为由持有人担责。网关把 session 交给程序使用，责任仍在持有人。 |
| 6 | §2.2 Registration Data and Age Requirements | "You agree that you shall not have more than one Account per platform at any given time."；"You agree not to create an Account or use the Services if you have been previously removed by Company, or if you have been previously banned from any of the Services." | 每平台只许一个账号；被封/被移除后不得另建账号。多账号方案须先过本条（见第五节）。 |
| 7 | §17.3 Non-Runway Services | "You may not use Non-Runway Services to circumvent rate limits, access or usage controls, authentication, or human confirmation requirements, or to bypass safety or security controls, override system instructions, violate applicable third party terms, or exfiltrate data through prompt injection or similar techniques. Company may throttle, suspend, or terminate Non-Runway Services access at its sole discretion." | 自建网关属于“Non-Runway Services”（第三方工具/接口）。**绕过限速、访问控制、认证、人工确认要求均被明文禁止**——Turnstile 只能人工过，见第六节。 |
| 8 | §7.5(b)(iv) Prohibited Apps（App Studio 语境） | "Your App must not: … (iv) circumvent Company's safety filters or usage controls" | 佐证：绕过安全过滤器/用量控制是 Runway 一贯的禁止项（本条语境为 App Studio 应用，引用时须注明语境，不作扩大解释）。 |
| 9 | §14.2 Termination of Services by Company | "If … you have breached any provision of the Agreement including our Usage Policy, … Company has the right to, immediately and without notice, suspend or terminate any Services provided to you. You agree that all terminations for cause shall be made in Company's sole discretion and that Company shall not be liable to you or any third party for any termination of your Account." | 违约即可**立即、无通知**停用或终止服务，Runway 自行裁量，且不承担责任。无申诉期承诺。 |
| 10 | §14.3 Effect of Termination | "Termination of any Service includes removal of access to such Service and barring of further use of the Service."；"any termination of Services may involve deletion of Your Content associated therewith from our live databases. Company will not have any liability whatsoever to you for any suspension or termination, including for deletion of Your Content." | 封号可伴随内容删除，且 Runway 不承担任何责任。 |
| 11 | §14.4 No Subsequent Registration | "If your registration(s) … is discontinued by Company due to your violation of any portion of the Agreement …, then you agree that you shall not attempt to re-register with or access the Services or any Company community through use of a different member name or otherwise, and you acknowledge that you will not be entitled to receive a refund for fees related to those Services to which your access has been terminated." | **封号后不得换名另注册，且不退款**。本项目无“封了再注册一个”的退路。 |
| 12 | §8.5 Refunds | "Except as stated in these Terms of Use or as required by applicable law, all fees for the Services are non-refundable" | 订阅费原则上不退。6,906 credits 与订阅费一旦因封号损失，无条款上的退款路径。 |

### 补充来源（非主条款，效力次于 Terms of Use 全文）

- **Runway Enterprise Services Terms**（`https://runway.com/enterprise-terms`，Last updated June 1, 2026）§3.1："An individual's account cannot be shared or used by more than one user."——该文件只管 Enterprise 客户，不直接管辖 Personal Max 账号，此处仅作佐证：Runway 对“一人一号”的立场在企业条款中同样明确。
- **Runway Help Center〈Unlimited plan details (Legacy)〉**（`https://help.runwayml.com/hc/en-us/articles/18053095835795-Unlimited-plan-details-Legacy`，Updated November 30, 2026）："Sharing your account credentials with others violates our Terms of Use and may result in your account being terminated."——帮助中心文章，非合同文本，但与 §2.1 一致。
- **Runway Usage Policy**：Terms of Use §1、§14.2 多次援引 Usage Policy 作为协议组成部分，但**本次核查未取到 Usage Policy 独立全文**（搜索未返回官方独立页面）。不得假设其内容。列为未核实事项（见第九节），M0 前须补取；Usage Policy 中关于自动化、用量、内容的具体细则以补取到的版本为准。

### 一句话定性

**自建网站订阅反代（cookie 重放或无头浏览器自动化）在 Runway 现行 Terms of Use 下属于违约使用，不是“打擦边球”**：§1.3(e) 禁自动化访问网站、§1.3(d) 禁逆向工程、§17.3 禁绕过认证与人工确认、§1.3(a) 禁非经 API 的转供服务。四条同时命中。本文件后续所有“降低风险”措施都是**减少被发现/被处罚概率的损害控制，不改变违约定性**，不能把项目包装成合规。

---

## 二、风险登记

总体评级：**高（High）**。降低风险的操作（第四节）只能压低触发概率，不能把评级降为中或低，因为违约定性本身不因操作温和而消失。

| 编号 | 风险 | 触发点 / 信号 | 可能性 | 影响 | 后果 |
|---|---|---|---|---|---|
| R1 | 条款违约导致封号 | 任一自动化调用被 Runway 风控或人工复核认定违反 §1.3(e)/§17.3 | 中高 | 极高 | 账号立即停用/终止（§14.2，无通知）；6,906 credits 与 Max 订阅俱失；费用不退（§8.5）；封后不得另注册（§14.4） |
| R2 | Turnstile / 人机验证拦截 | 登录态异常、请求指纹与真人浏览器不一致、无头浏览器特征、短时高频 | 高 | 高 | 任务失败；反复触发可升级为账号限流或封禁；**Turnstile 只许人工过**（§17.3） |
| R3 | 出口 IP / 设备指纹 / 时区语言不一致 | 换 IP、代理池轮换、机房 IP、时区与 IP 国家不符、UA 突变 | 中高 | 高 | 触发风控验证或限流；多账号共用一 IP 时连带牵连 |
| R4 | 并发与批量生成 | 单账号同时多任务、短时间连续创建、昼夜节律异常（凌晨批量） | 中 | 高 | 触发限流/限速（throttle），严重时按滥用处理；网站无公开并发上限，任何“高并发”都由 Runway 单方认定 |
| R5 | Session 过期 / 失效 | Cookie 过期、密码修改、Runway 主动吊销会话、异地登录 | 高 | 中 | 网关停摆；若程序自动重试登录或反复用失效 cookie 撞接口，会被记为异常行为 |
| R6 | 内部接口改版断裂 | Runway 前端改版、接口改名、鉴权方式变更、上传流程变更 | 高（随时间上升） | 中 | M0 复现链路随时失效；每次改版都要重新抓包（再次触及 §1.3(d)），维护成本持续存在 |
| R7 | 账号共享 / 多人使用 | 把网关开放给他人、一个订阅服务多个下游用户、转售生成能力 | 按使用方式 | 极高 | 同时违反 §2.1（共享账号）与 §1.3(a)（转供服务）；是最容易被定性为“经营性滥用”的一条 |
| R8 | 凭据泄露 | session cookie 进日志/Redis/前端返回/错误信息/截图/聊天记录 | 中 | 极高 | 他人可冒用账号生成、盗刷 credits；泄露后持有人仍担全责（§2.1）；泄露的 cookie 须立即作废 |
| R9 | 余额与订阅损失不可挽回 | 封号发生在 2027-01-04 到期前；credits 未花完即被封 | 与 R1 联动 | 高 | 6,906 credits 归零，无退款；且因 §14.4 不能另注册重开 |
| R10 | 连带与二次处罚 | 同一出口 IP 跑多个 Runway 账号；同一账号既走网关又走多人共享 | 中 | 高 | 一号出事牵连同 IP 其他账号；封后另注册属于再违约（§14.4） |
| R11 | 内容合规连带 | 违规 prompt / 侵权上传首帧 / 违法内容生成 | 低（可控） | 高 | 内容违规可独立触发 §14.2 终止，与自动化风险叠加 |
| R12 | 条款变更 | Runway 单方修改 Terms（§18.9：修改立即生效，继续使用即接受） | 中 | 中 | 今天未明文禁止的行为明天可能被明确禁止；须定期复核，见第八节 |

**关于“可能性”的说明**：以上为刑部基于条款文本与通用风控常识的定性判断，非 Runway 内部风控数据。Runway 未公开任何阈值（并发上限、频率上限、Turnstile 触发条件），任何数字承诺“低于 X 就安全”都是编造，本文件不作此种承诺。

---

## 三、取舍说明

陛下已定夺（2026-12-04）：不走 useapi、不注册 Dev，自建网关嵌进 sub2api。刑部就该定夺作如下取舍记录，**不推翻定夺，只把代价写清**：

| 路线 | 合规性 | 代价 / 限制 | 结论 |
|---|---|---|---|
| **官方 Dev API**（注册 dev.runway.com，另充 Dev credits） | 唯一合规的编程调用路径（§1 授权情形） | 须另注册、另付费；网站 6,906 credits 不可互通，不能花订阅 credits | 合规但不符合“不花钱、花掉订阅 credits”的目标，陛下已排除 |
| **官方 MCP**（`https://mcp.runwayml.com/mcp`，用 Runway 账号登录，扣订阅 credits） | 官方提供，无需 API Key，扣同一批订阅 credits | 走 MCP 协议，塞不进 new-api / sub2api 做渠道；只能作人工/半自动消耗 credits 的合规出口 | 合规消耗 credits 的备用路，不解决网关目标 |
| **useapi.net 第三方反代** | 同属红线外（非官方），另有 $15/月费用与封号风险 | 不能直接当 new-api 的 Runway 渠道填 | 陛下已排除 |
| **自建网站订阅反代（本项目）** | **违约**（§1.3(d)(e)、§1.3(a)、§17.3） | 封号风险自担；接口不稳定需持续维护；Turnstile 与 session 过期须人工处理 | 陛下定夺的路线。刑部条件：只限本人自用 + 第四节操作清单 + 第五节隔离 + 第六节禁令，缺一不可 |

**取舍结论**：

1. 本项目以“花掉 2027-01-04 到期的 6,906 credits”为收益，以“Max 账号被封、credits 与订阅俱失、且不得另注册”为最大代价。收益有上限（6,906 credits），代价无上限（账号本身）。
2. 降低风险的操作清单（第四节）是**损害控制**，不是合规化。任何人不得对外或对内宣称本项目“合规”“已获 Runway 允许”“低风险”。
3. 若 M0 抓包 PoC 发现须绕过 Turnstile 或须高频撞接口才能复现，应立即止损（方案 §三 M0 止损线），不得为“跑通”而升级对抗手段。
4. 建议并行合规消耗：网关搭好之前，先用网站本身 / 官方 MCP 消耗一部分 credits，降低“全押网关”的敞口（方案 §四已有此建议，刑部附议）。

---

## 四、降低风险的操作清单

> 以下数字是本项目自定的操作上限，用于把行为压到“接近单人手动使用”的形态。**Runway 未公布任何网站并发/频率上限**，这些数字不是 Runway 的承诺，低于它们不保证不封号。M0 期间须先以最小量验证，再逐步放量；任何一次触发 Turnstile / 403 / 限流，立即按“熔断”条处理。

### 4.1 并发与节流（单账号）

- [ ] 单账号同时进行中的生成任务 **≤ 1**（保守值）；绝对上限 **2**，超过排队等待，**不得并行超发**。网站限制见方案 §二，单账号 1–2 个任务。
- [ ] 两次创建任务之间至少间隔 **30 秒**，建议 60 秒；不得写循环批量创建。
- [ ] 状态轮询间隔 **≥ 15 秒**；单任务轮询上限 **40 次**（约 10 分钟），超时标记失败、人工处理，不继续轮询。
- [ ] 单账号每日生成任务建议起步 **≤ 20 个/天**，连续 3 天无异常再评估是否上调；上调须经人工复核，不得自动放量。
- [ ] 不在无人值守时段（例如深夜）跑批量；生成尽量分散在账号持有人日常活跃时段，贴近真人使用节律。
- [ ] 上传首帧与创建任务之间保留正常操作间隔，不得“上传—创建”零延迟连发。

### 4.2 固定出口与环境一致性

- [ ] **一个 Runway 账号绑定一个固定出口 IP**，全生命周期不变；IP 变更（换服务器/换代理）后，先由持有人人工登录网站验证通过，再恢复网关。
- [ ] 不使用代理池轮换、动态 IP、公共 VPN 出口；出口 IP 须为与账号日常使用地一致的稳定地址，机房 IP 优先排除（本项目部署机为 Contabo 美国 VPS，出口 IP 须经 M0 实测验证可用后再定，**不得默认机房 IP 可用**）。
- [ ] 浏览器指纹固定：User-Agent、Accept-Language、时区三者与出口 IP 所在国家/地区一致，且与创建 session 的那次人工登录保持一致；**不得轮换 UA、不得随机指纹**。
- [ ] 同一出口 IP 不跑第二个 Runway 账号（防 R10 连带）；多账号须一号一 IP。
- [ ] 网关服务器时钟使用 UTC 或与 IP 地区一致的时区，日志时间戳统一记录，异常时可追溯。

### 4.3 失败、重试与熔断

- [ ] **429 / 5xx**：最多重试 **2 次**，指数退避 30 秒 → 120 秒；两次失败即停该账号调度，进入人工复核。
- [ ] **401 / 403 / Turnstile 挑战**：**0 次自动重试**。立即停用该账号全部调度，标记 `needs_human`，只由持有人人工处理（重登 / 过验证），程序不得自动换 cookie、换 IP、换 UA 绕过。
- [ ] 单账号连续失败 **3 次**（任何原因），停调度至少 24 小时，人工复核后再决定是否恢复。
- [ ] **熔断线**：任一账号触发一次 Turnstile 拦截、临时限流或疑似封禁信号，全网关暂停新任务，已排队任务挂起，人工评估后再决定是否继续；**不得“换个方式再试”**。
- [ ] 余额异常（单次扣费与模型标价不符、余额骤降）立即停调度并人工核对，不得继续生成。

### 4.4 会话与人工接管

- [ ] session cookie 过期 / 失效时，**只由持有人在自有浏览器人工重新登录**后更新凭据；程序不得自动登录、不得自动填密码、不得自动过验证。
- [ ] Turnstile 出现时，程序只返回“需人工验证”状态，不得调用任何打码、绕过、代过服务。
- [ ] 人工接管操作须留记录：何时、何人、何种原因、恢复后是否验证通过（记录中不得含凭据，见第五节）。
- [ ] 每次人工重登后，复核出口 IP 与指纹一致性（4.2），不一致先停网关。

### 4.5 内容与用量

- [ ] 生成内容遵守 Runway Usage Policy 与当地法律；不传侵权首帧、不跑违规 prompt；上传内容由调用者自担责任（§3.1：内容责任在用户）。
- [ ] 余额每日人工复核一次：剩余 credits、今日消耗、失败任务数；临近 2027-01-04 到期时优先用网站 / MCP 人工消耗，不得为“赶在到期前花完”而突击批量。
- [ ] 任务失败不自动重建；是否重建由人工决定，避免失败—重试—再失败的循环触发风控。

### 4.6 监控、告警与复核

- [ ] 告警项：Turnstile 出现、403/429、连续失败、余额骤降、session 过期、接口结构变化（解析失败）。任一告警即通知持有人，**不静默重试**。
- [ ] 每周一次人工复核：本周任务数、失败率、触发验证次数、条款有无更新（复核 `https://runway.com/terms-of-use` 页头 Last updated）。
- [ ] 条款更新时（Last updated 变化），先停新任务、重读变更部分，再决定是否继续。

---

## 五、账号隔离方案

### 5.1 隔离原则

1. **一个 Runway 账号 = 一个隔离单元**。单元之间不共享 session、不共享出口 IP、不共享余额、不共享任务、不共享日志视图。
2. **网关只服务账号持有人本人**。下游 sub2api 的调用者只能是持有人本人的客户端 / API Key；不得把同一 Runway 账号的生成能力分给第二个人（§2.1、§1.3(a)）。
3. **多账号是“一人多号”还是“多人多号”，须先过 §2.2**：条款规定每平台只许一个账号（"you shall not have more than one Account per platform at any given time"）。因此**默认只接一个 Runway 账号**；如需接第二个账号，须先由陛下确认该账号的注册主体与条款依据，刑部不预设多账号合法。以下多账号隔离规则是“万一接多账号时”的技术要求，不是批准多账号。
4. 隔离失败即停用：任一隔离规则被违反（例如 A 账号任务可被 B 账号查询到），立即停网关、修好再恢复。

### 5.2 Session 与凭据隔离

| 项 | 规则 |
|---|---|
| 凭据存放 | 只存两处：① sub2api `Account.Credentials` map（现有机制，见 fork `backend/internal/service/account.go:30`，凭据为 `map[string]any`，无需数据库迁移）；② 本地加密配置文件（部署机磁盘加密 / 权限 0600，仅 Adapter 进程与持有人可读）。**不存第三处**。 |
| 字段 | 每个 Runway 账号一条凭据记录，字段示例见 5.5（占位符）。`access_token`、`workspace_id`、`team_id` 按账号分别存放，**不得共用、不得复用**。 |
| 会话隔离 | 每账号独立 Cookie jar / 独立 HTTP 客户端实例 / 独立出口 IP（4.2）；A 账号的 cookie 绝不发给 B 账号的请求；请求发出前校验 `account_id` 与 cookie 归属一致。 |
| 轮换与作废 | session 失效即作废，不得复用旧值；人工重登后旧 cookie 立即删除；密码修改后全部 session 作废重登。 |
| 访问控制 | 只有 Runway Adapter 进程可在运行时读取凭据；运维人工查看凭据须经持有人批准并留记录；**调试、截图、聊天记录中不得出现凭据**。 |
| 凭据脱敏先例 | fork 已有凭据脱敏机制（`backend/internal/service/account_credentials_redact.go`：`IsSensitiveCredentialKey`、`MergePreservingSensitiveCreds`）。Runway 新增的 `access_token` 等键名**必须**纳入敏感键名表，复用该机制，不得另起一套。 |

### 5.3 任务隔离（仿 Seedance 任务绑定）

以 fork 现有 Seedance 实现为蓝本（`backend/internal/service/seedance.go:27-28`：`SeedanceTaskKey(id)` 返回 `"seedance:" + id`，注释称其“isolates ownership and billing keys from other video providers”；计费在首次查询到 succeeded 后扣费、重复查询去重；Redis 绑定默认 24 小时；不开放任务列表防泄露——见方案 §二）：

- [ ] Redis 键：`runway:<task_id>`，值绑定 **五元组**：`runway_account_id` + `sub2api_user_id` + `sub2api_api_key_id` + `group_id` + 模型/参数快照。TTL **24 小时**，到期自动失效。
- [ ] 查询（`GET /v1/tasks/:id`）与删除（`DELETE /v1/tasks/:id`）必须同时满足：任务存在 **且** 归属同一 sub2api 用户 **且** 同一 API Key **且** 同一分组。任一不符返回 **404**（不返回 403，不泄露任务存在性）。
- [ ] **不开放任务列表接口**。任何“列出全部/某账号任务”的接口都不得实现；运维排障须凭完整 task_id 单查。
- [ ] 跨 Runway 账号查询一律拒绝：A 账号创建的任务，用 B 账号的凭据或上下文查询时按“不存在”处理。
- [ ] 任务删除：删除上游任务与本地绑定、本地缓存视频一并清理；删除后再次查询返回 404；删除操作记审计日志（只记 task_id 与操作者，不记凭据与内容）。
- [ ] 计费隔离：计费以任务绑定为准，首次查询到 succeeded 才扣费（Gen-4.5 12 credits/秒、Gen-4 Turbo 5 credits/秒，见方案 §二），重复查询去重；扣费记到创建任务的那个 Runway 账号名下，**不混池、不透支他号余额**。

### 5.4 余额与日志隔离

- [ ] 余额按 Runway 账号分别记账、分别展示；余额查询接口只返回调用者自有账号的余额，不得返回其他账号余额，不得返回全账号汇总。
- [ ] 日志按账号分流（分文件或分索引，`account_ref` 为内部编号或哈希，**不得用邮箱明文作日志键**）；查看日志的权限与任务隔离一致：只能看自己账号的日志。
- [ ] 日志**可以**记：内部 task_id、上游任务号、账号引用（哈希/编号）、sub2api 用户/分组、模型、时长、状态、credits 消耗、时间戳、失败原因分类（`turnstile` / `auth_expired` / `rate_limited` / `upstream_error`）。
- [ ] 日志**禁止**记：密码、session cookie、API Key、token、Authorization 头、prompt 全文、上传图片内容/原图 URL、下载成片 URL 原串（可记 URL 哈希与过期时间）、用户真实邮箱、支付信息。
- [ ] 错误信息与前端返回同样遵守以上禁令：上游报错原样透传前须脱敏；不得把上游响应头（含 set-cookie）写入日志或返回给下游。
- [ ] 成片下载链接 24–48 小时过期（方案 §二），成功后立即下载到本地/对象存储再转交下游；**不得把 Runway 原始下载链接直接暴露给下游长期持有**。

### 5.5 凭据配置示例（只用占位符，无真实值）

```yaml
# runway 账号配置示例 —— 占位符，真实值只填在部署机本地加密配置中
# 禁止把本文件（含真实值）提交进代码仓库、发进聊天记录或写入日志。
runway_accounts:
  - account_ref: "runway-acct-01"          # 内部编号，非邮箱
    workspace_id: "<RUNWAY_WORKSPACE_ID>"
    team_id: "<RUNWAY_TEAM_ID>"
    access_token: "<RUNWAY_ACCESS_TOKEN>"  # 网站 Bearer JWT，人工登录后取得，失效即作废
    egress_ip: "<FIXED_EGRESS_IP>"             # 该账号绑定的固定出口 IP
    max_concurrent_tasks: 1
    enabled: true
```

### 5.6 凭据与日志检查清单（发布前必跑）

- [ ] 全仓库 grep：`password`、`passwd`、`access_token`、`cookie`、`api_key`、`apikey`、`token`、`secret`、`Authorization`、`set-cookie`——任一命中真实值（非占位符、非键名定义）即拦截发布。
- [ ] `IsSensitiveCredentialKey` 已覆盖 Runway 新增键名（`access_token`、`workspace_id`、`team_id` 及后续新增），并有单测覆盖。
- [ ] 日志采样抽查：随机抽 100 条日志，确认无凭据、无 prompt 全文、无原始下载 URL。
- [ ] Redis 抽查：`runway:*` 键值中无 cookie / token 明文；只有五元组绑定与模型快照。
- [ ] 前端返回抽查：账号管理页、任务查询返回中无凭据字段；错误返回无上游响应头。
- [ ] 配置文件权限：部署机本地加密配置 0600，属主为服务账号；仓库中只有占位符示例。
- [ ] 凭据泄露应急：**一旦发现泄露，立即作废该 session（人工重登轮换）、停该账号调度、排查泄露范围、删除泄露载体**；泄露期间该账号不得继续生成。

---

## 六、本项目坚决不做清单

以下事项无论 M0 是否遇到困难、无论是否“只差一步就能跑通”，**一律不做**。违反任一条即停工回奏：

1. **不绕过 Turnstile**：不使用打码平台、验证绕过服务、无头浏览器反检测插件、验证代过等任何手段；Turnstile 只许持有人人工通过。
2. **不破解、不逆向超出 M0 抓包范围**：不反编译 Runway 客户端、不破解加密/签名、不伪造鉴权、不探查非公开接口以外的内部系统。
3. **不批量刷、不跑量**：不写循环批量创建、不并发超发、不买号、不养号、不搞任务农场。
4. **不共享账号给多人**：不把网关开放给第二个人使用，不转售、不分租、不把订阅能力包装成公开服务（§2.1、§1.3(a)）。
5. **不另注册账号**：封号后不换名另注册、不借他人身份注册（§14.4、§2.2）。
6. **不伪造身份与环境**：不伪造他人身份注册、不随机轮换指纹/UA 冒充多设备、不谎报地区。
7. **不绕过限速与用量控制**：不限速绕过、不拆分请求规避限额、不利用接口漏洞多占并发槽位（§17.3）。
8. **不把凭据写入代码、日志、Redis、聊天记录与截图**：见 5.6 检查清单。
9. **不把生成内容用于违法、侵权、欺诈、 impersonation**：遵守 Usage Policy 与当地法律。
10. **不宣称合规**：不对外、对内宣称本项目“已获 Runway 授权”“合规”“官方支持”；对外口径统一为“自用实验性网关，存在封号风险”。

---

## 七、用户（陛下）必须知情并承担的风险

请陛下在点头 M0 之前确认已知情以下事项（打勾即承担，刑部不代为承担）：

- [ ] **自建网站订阅反代违反 Runway Terms of Use**（§1.3(d)(e)、§1.3(a)、§17.3），不是合规用法；合规的编程调用路径是官方 Dev API。
- [ ] **封号是真实可能的结果**，且可立即、无通知发生（§14.2）；一旦封号，**6,906 credits 与 Max 订阅俱失，费用不退**（§8.5），账号下内容可被删除（§14.3）。
- [ ] **封号后不得另注册**（§14.4），没有“换号重来”的退路。
- [ ] 操作清单（第四节）只能降低触发概率，**不能保证不封号**；Runway 未公布任何安全阈值。
- [ ] M0 抓包本身即触及逆向工程条款（§1.3(d)）；接口随时可改版失效，维护成本持续存在。
- [ ] Turnstile 与 session 过期**必须人工处理**，网关会在这些时刻停摆，须陛下亲自接管。
- [ ] 网关**只限陛下本人自用**，不得开放给他人；一旦开放，风险等级与定性立即升级。
- [ ] 余额到期日 **2027-01-04**：网关搭好前建议先用网站 / 官方 MCP 人工消耗一部分 credits，不要把全部 6,906 credits 的命运押在网关上。

---

## 八、合规验收门槛（M0 前置）

M0 抓包 PoC 启动前，须同时满足：

1. 陛下已阅第七节并确认知情承担；
2. 操作清单（第四节）与隔离方案（第五节）已写入工程任务，M1 验收时逐项核对；
3. Usage Policy 全文已补取并复核（第九节未核实事项第 1 项）；
4. 部署机出口 IP 已确定并经人工登录验证可用（不用默认机房 IP）；
5. 凭据检查清单（5.6）已接入发布流程，首次发布前跑通一次。

运行期间：每月复核一次 Terms of Use（看页头 Last updated 是否变化）；条款一变，先停新任务、重读变更、再定夺是否继续。

---

## 九、未核实事项（不得假设）

1. **Runway Usage Policy 独立全文未取到**。Terms 多次援引其为协议组成部分，但本次未检索到官方独立页面；其关于自动化、用量、内容的具体细则未知，M0 前补取。
2. **网站实际并发/频率上限未公布**。第四节数字均为本项目自定操作上限，非 Runway 承诺；“低于某值即安全”无依据。
3. **Turnstile 触发条件未公布**。无法预先排除，只能事后人工处理。
4. **内部接口细节未验证**。M0 之前，上传、创建、轮询、下载全链路能否用 session cookie 复现，仍是未知；复现不了即止损。
5. **Contabo 美国 VPS 出口 IP 能否稳定访问 Runway 网站未实测**。机房 IP 被风控拦截是常见情形，须 M0 实测，不得默认可用。
6. **多账号的条款依据未确认**。§2.2 每平台一账号，默认只接一个账号；多账号须另行确认。

---

## 附录：来源清单

- Runway Terms of Use，全文实取 2026-12-04：`https://runway.com/terms-of-use`（Last updated October 23, 2026）。本文第一、二节引文均出自该页。
- Runway Enterprise Services Terms：`https://runway.com/enterprise-terms`（Last updated June 1, 2026）。
- Runway Help Center〈Unlimited plan details (Legacy)〉：`https://help.runwayml.com/hc/en-us/articles/18053095835795-Unlimited-plan-details-Legacy`（Updated November 30, 2026）。
- 方案文件：`~/workspace/sub2api-runway-embed-plan.md`（2026-12-04）。
- fork 只读核查（未改代码）：`~/workspace/runway-sub2api/sub2api-fork`（commit eb413d9）——任务绑定蓝本 `backend/internal/service/seedance.go:27-28`（`SeedanceTaskKey`）；凭据脱敏先例 `backend/internal/service/account_credentials_redact.go`（`IsSensitiveCredentialKey`、`MergePreservingSensitiveCreds`）；凭据结构 `backend/internal/service/account.go:30`（`Account.Credentials map[string]any`）。

---

*刑部具奏。以上风险请陛下知情定夺；M0 动手之前，第七节须陛下确认。*
