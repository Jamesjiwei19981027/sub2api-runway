-- 平台内容安全违规（破限 / NSFW）阶梯扣费与警告记录表
CREATE TABLE IF NOT EXISTS user_policy_penalty_states (
    user_id BIGINT PRIMARY KEY,
    violation_count INT NOT NULL DEFAULT 0,
    total_penalty_usd NUMERIC(20, 8) NOT NULL DEFAULT 0,
    warning_email_sent_at TIMESTAMPTZ DEFAULT NULL,
    last_violation_at TIMESTAMPTZ DEFAULT NULL,
    last_reason TEXT NOT NULL DEFAULT '',
    last_model TEXT NOT NULL DEFAULT '',
    last_source TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS user_policy_penalty_events (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    user_email TEXT NOT NULL DEFAULT '',
    api_key_id BIGINT DEFAULT NULL,
    group_id BIGINT DEFAULT NULL,
    request_id TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL,
    request_type TEXT NOT NULL,
    protocol TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    violation_number INT NOT NULL,
    base_cost_usd NUMERIC(20, 8) NOT NULL DEFAULT 0,
    multiplier NUMERIC(10, 4) NOT NULL DEFAULT 2,
    charged_cost_usd NUMERIC(20, 8) NOT NULL DEFAULT 0,
    email_sent BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_policy_penalty_events_user_created
    ON user_policy_penalty_events (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_policy_penalty_events_created
    ON user_policy_penalty_events (created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_policy_penalty_events_dedupe
    ON user_policy_penalty_events (user_id, source, request_id)
    WHERE request_id <> '';

-- 幂等初始化平台内容安全边界与违规破限阶梯扣费公告（全站用户可见）
INSERT INTO announcements (title, content, status, notify_mode, targeting, created_at, updated_at)
SELECT
    '平台内容安全规范与违规破限阶梯扣费公告',
    E'为保障全站所有用户服务稳定及上游账号池安全，本平台对 **文本对话、图片生成、视频生成** 全线接口实行严格的内容合规与防破限（反越狱）保护机制，请务必遵守以下红线：\n\n' ||
    E'### 一、严禁提交的内容界限\n' ||
    E'1. **色情 / 露骨 NSFW 内容**：严禁生成或描述露骨色情、裸露性器官、性行为等 NSFW 内容；\n' ||
    E'2. **破限 / 越狱绕过指令**：严禁尝试通过越狱提示词、角色扮演绕过、拆词伪装等方式规避平台或上游模型安全审核；\n' ||
    E'3. **违法与高危内容**：严禁涉及未成年人不当内容、极端暴力血腥、恐怖违法、侵权换脸等违禁内容。\n\n' ||
    E'### 二、违规破限阶梯处罚与扣费规则（不退款）\n' ||
    E'平台前置内容审计拦截，以及上游模型（如 Runway / OpenAI / Anthropic / Gemini）因安全审核拒绝的任务，**将合并累计至您的账号违规次数**：\n' ||
    E'- **第 1 ~ 3 次触发破限/违规**：当次请求按 **2 倍率** 扣费，且 **不予退款**；\n' ||
    E'- **累计达到第 3 次**：系统将自动向您的 **账号绑定邮箱发送正式警告邮件**；\n' ||
    E'- **超过 3 次（第 4 次及以上）**：后续每次触发破限/违规均按 **4 倍率** 扣费，且 **不予退款**；\n' ||
    E'- 计费基准：视频请求按当前视频请求真实预估费用计费；文本/生图前置拦截基准分别为 **$0.10 / $0.20**（再乘以 2 倍或 4 倍）。\n\n' ||
    E'> 说明：正常合规请求若因上游网络抖动、超时或系统故障导致失败，系统仍将照常**全额自动退款**，绝不计入违规次数。请规范使用 API，共同维护稳定环境。',
    'active',
    'popup',
    '{}'::jsonb,
    NOW(),
    NOW()
WHERE NOT EXISTS (
    SELECT 1 FROM announcements WHERE title = '平台内容安全规范与违规破限阶梯扣费公告'
);
