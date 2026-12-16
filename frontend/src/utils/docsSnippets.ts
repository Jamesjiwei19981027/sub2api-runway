export type DocsCodeLang = 'curl' | 'python' | 'node'

export type VideoProtocolKey =
  | 'dashscope'
  | 'ark'
  | 'kling'
  | 'minimax'
  | 'veo'
  | 'ltx'
  | 'openai_runway'

export type MultimodalExampleKey =
  | 'responses_audio'
  | 'chat_audio'
  | 'responses_video'
  | 'chat_video'

function cleanBase(baseUrl: string): string {
  return (baseUrl || 'https://dumisy.cn').trim().replace(/\/+$/, '')
}

function cleanKey(apiKey: string): string {
  const trimmed = (apiKey || '').trim()
  return trimmed || 'YOUR_API_KEY'
}

export interface AgentPromptPolicyHints {
  enabled?: boolean
  warningThreshold?: number
  tier1Multiplier?: number
  tier2Multiplier?: number
}

function fmtMult(v: number): string {
  return Number.isInteger(v) ? `${v}` : `${Number(v.toFixed(2))}`
}

export function buildAgentOnboardingPrompt(
  baseUrl: string,
  apiKey: string,
  isZh: boolean,
  policy?: AgentPromptPolicyHints
): string {
  const base = cleanBase(baseUrl)
  const key = cleanKey(apiKey)
  const policyEnabled = policy?.enabled ?? true
  const threshold = policy?.warningThreshold ?? 3
  const t1 = fmtMult(policy?.tier1Multiplier ?? 2)
  const t2 = fmtMult(policy?.tier2Multiplier ?? 4)
  if (isZh) {
    const lines = [
      `请先阅读本平台的完整开发者与 Agent 接入文档：${base}/llms.txt`,
      `网关 Base URL：${base}`,
      `API Key：${key}`,
      `调用规则：`,
      `1. 先调用 GET ${base}/v1/models 确认当前 Key 实际可用的模型 ID（视频模型条目已内含按秒单价 pricing.per_second_usd）；如需预估具体时长费用，可先零扣费调用 POST ${base}/v1/videos/estimate 或 GET ${base}/v1/videos/pricing；`,
      `2. 视频生成直接使用对应厂商官方原生接口（HappyWan/Wan 走 /api/v1/services/aigc/video-generation/video-synthesis 或 /api/v1/videos/tasks；Seedance 走 /api/v3/contents/generations/tasks；Kling 走 /v1/videos/text2video 或 image2video；MiniMax 走 /v1/video_generation；Veo 走 /v1beta/models/{model}:predictLongRunning；LTX 走 /v1/text-to-video；统一接口走 /v1/videos），轮询完成后下载 MP4；`,
      `3. 音频理解（MP3/WAV）与视频抽帧理解推荐优先使用模型 gpt-6.3-astra，支持 /v1/responses 与 /v1/chat/completions（流式/非流式均支持）；`,
    ]
    if (policyEnabled) {
      lines.push(
        `4. 内容安全红线（务必遵守）：严禁提交露骨色情/NSFW、越狱破限或违法内容。第 1~${threshold} 次违规按 ${t1} 倍率扣费且不退款（第 ${threshold} 次发邮箱警告），第 ${threshold + 1} 次及以上按 ${t2} 倍率扣费且不退款；正常合规请求因上游故障失败照常全额退款。`
      )
    }
    return lines.join('\n')
  }
  const lines = [
    `Read the full gateway API specification first: ${base}/llms.txt`,
    `Gateway Base URL: ${base}`,
    `API Key: ${key}`,
    `Rules:`,
    `1. Always call GET ${base}/v1/models first to confirm the exact model IDs bound to this key (video entries already include live pricing.per_second_usd). Before submitting any billable video task, you may call zero-charge POST ${base}/v1/videos/estimate or GET ${base}/v1/videos/pricing to verify exact USD cost.`,
    `2. For video generation, call the vendor's native official endpoint directly (DashScope/HappyWan: /api/v1/services/aigc/video-generation/video-synthesis or /api/v1/videos/tasks; Volcengine Ark/Seedance: /api/v3/contents/generations/tasks; Kling: /v1/videos/text2video or image2video; MiniMax: /v1/video_generation; Google Veo: /v1beta/models/{model}:predictLongRunning; LTX: /v1/text-to-video; Unified: /v1/videos), then poll and download the MP4.`,
    `3. For audio (MP3/WAV) and video frame understanding, use gpt-6.3-astra on /v1/responses or /v1/chat/completions (streaming and non-streaming).`,
  ]
  if (policyEnabled) {
    lines.push(
      `4. Content Safety Policy (MUST FOLLOW): Do NOT submit explicit NSFW/pornography, jailbreak prompts, or illegal content. Strikes 1-${threshold} are billed at ${t1}x (non-refundable, warning email on #${threshold}); strike #${threshold + 1}+ is billed at ${t2}x (non-refundable). Compliant requests failing due to upstream outages remain 100% refunded.`
    )
  }
  return lines.join('\n')
}

export function buildModelsDiscoverySnippet(baseUrl: string, apiKey: string): string {
  const base = cleanBase(baseUrl)
  const key = cleanKey(apiKey)
  return `curl -sS "${base}/v1/models" \\
  -H "Authorization: Bearer ${key}"`
}

export function buildCodexConfigSnippet(baseUrl: string): string {
  const base = cleanBase(baseUrl)
  return `model_provider = "gateway"
model = "gpt-6.3-astra"

[model_providers.gateway]
name = "API Gateway"
base_url = "${base}/v1"
wire_api = "responses"
env_key = "OPENAI_API_KEY"`
}

export function buildClaudeCodeSnippet(baseUrl: string, apiKey: string): string {
  const base = cleanBase(baseUrl)
  const key = cleanKey(apiKey)
  return `export ANTHROPIC_BASE_URL="${base}"
export ANTHROPIC_AUTH_TOKEN="${key}"
claude`
}

export function buildVideoProtocolSnippet(
  protocol: VideoProtocolKey,
  lang: DocsCodeLang,
  baseUrl: string,
  apiKey: string
): string {
  const base = cleanBase(baseUrl)
  const key = cleanKey(apiKey)

  switch (protocol) {
    case 'dashscope':
      if (lang === 'curl') {
        return `# 1. 提交 HappyWan / Wan 视频任务（阿里云百炼 DashScope 官方格式，也兼容 POST /api/v1/videos/tasks）
curl -sS -X POST "${base}/api/v1/services/aigc/video-generation/video-synthesis" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -H "X-DashScope-Async: enable" \\
  -d '{
    "model": "happywan",
    "input": {
      "prompt": "一只金毛犬在夕阳下的海滩奔跑，电影质感，慢动作",
      "img_url": "https://example.com/first-frame.jpg"
    },
    "parameters": {
      "size": "1280*720",
      "resolution": "720p",
      "duration": 5,
      "audio": true
    }
  }'

# 2. 轮询任务状态（返回 output.task_status = SUCCEEDED 与 output.video_url）
curl -sS "${base}/api/v1/tasks/<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {
    "Authorization": "Bearer ${key}",
    "Content-Type": "application/json",
    "X-DashScope-Async": "enable",
}

# 1. 提交任务（兼容 /api/v1/services/aigc/video-generation/video-synthesis 与 /api/v1/videos/tasks）
r = requests.post(
    f"{BASE}/api/v1/services/aigc/video-generation/video-synthesis",
    headers=HEADERS,
    json={
        "model": "happywan",
        "input": {"prompt": "一只金毛犬在夕阳下的海滩奔跑，电影质感"},
        "parameters": {"size": "1280*720", "duration": 5, "audio": True},
    },
    timeout=60,
)
r.raise_for_status()
task_id = r.json()["output"]["task_id"]

# 2. 轮询状态直到 SUCCEEDED
while True:
    st = requests.get(f"{BASE}/api/v1/tasks/{task_id}", headers=HEADERS, timeout=30).json()
    status = st["output"]["task_status"]
    if status == "SUCCEEDED":
        video_url = st["output"]["video_url"]
        print("完成:", video_url)
        break
    if status in ("FAILED", "CANCELED"):
        raise RuntimeError(st)
    time.sleep(6)`
      }
      return `const BASE = "${base}";
const headers = {
  Authorization: "Bearer ${key}",
  "Content-Type": "application/json",
  "X-DashScope-Async": "enable",
};

const createResp = await fetch(\`\${BASE}/api/v1/services/aigc/video-generation/video-synthesis\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    model: "happywan",
    input: { prompt: "一只金毛犬在夕阳下的海滩奔跑，电影质感" },
    parameters: { size: "1280*720", duration: 5, audio: true },
  }),
}).then((r) => r.json());

const taskId = createResp.output.task_id;
for (;;) {
  const poll = await fetch(\`\${BASE}/api/v1/tasks/\${taskId}\`, { headers }).then((r) => r.json());
  if (poll.output.task_status === "SUCCEEDED") {
    console.log("video_url:", poll.output.video_url);
    break;
  }
  if (["FAILED", "CANCELED"].includes(poll.output.task_status)) throw new Error(JSON.stringify(poll));
  await new Promise((r) => setTimeout(r, 6000));
}`

    case 'ark':
      if (lang === 'curl') {
        return `# 1. 提交 Seedance 视频任务（火山引擎方舟 Ark 官方格式，支持 --rs / --rt / --dur 后缀参数）
curl -sS -X POST "${base}/api/v3/contents/generations/tasks" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "seedance-2-5",
    "content": [
      { "type": "text", "text": "霓虹雨夜赛博朋克街头镜头推进，电影写实 --rs 720p --rt 16:9 --dur 5" },
      { "type": "image_url", "image_url": { "url": "https://example.com/first.jpg" }, "role": "first_frame" }
    ]
  }'

# 2. 轮询状态（返回 status = succeeded 与 content.video_url）
curl -sS "${base}/api/v3/contents/generations/tasks/<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {"Authorization": "Bearer ${key}", "Content-Type": "application/json"}

r = requests.post(
    f"{BASE}/api/v3/contents/generations/tasks",
    headers=HEADERS,
    json={
        "model": "seedance-2-5",
        "content": [
            {"type": "text", "text": "霓虹雨夜赛博朋克街头镜头推进 --rs 720p --rt 16:9 --dur 5"},
            {"type": "image_url", "image_url": {"url": "https://example.com/first.jpg"}, "role": "first_frame"},
        ],
    },
    timeout=60,
)
r.raise_for_status()
task_id = r.json()["id"]

while True:
    st = requests.get(f"{BASE}/api/v3/contents/generations/tasks/{task_id}", headers=HEADERS, timeout=30).json()
    if st.get("status") == "succeeded":
        print("完成:", st["content"]["video_url"])
        break
    if st.get("status") in ("failed", "canceled", "cancelled"):
        raise RuntimeError(st)
    time.sleep(6)`
      }
      return `const BASE = "${base}";
const headers = { Authorization: "Bearer ${key}", "Content-Type": "application/json" };

const task = await fetch(\`\${BASE}/api/v3/contents/generations/tasks\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    model: "seedance-2-5",
    content: [
      { type: "text", text: "霓虹雨夜赛博朋克街头镜头推进 --rs 720p --rt 16:9 --dur 5" },
      { type: "image_url", image_url: { url: "https://example.com/first.jpg" }, role: "first_frame" },
    ],
  }),
}).then((r) => r.json());

for (;;) {
  const st = await fetch(\`\${BASE}/api/v3/contents/generations/tasks/\${task.id}\`, { headers }).then((r) => r.json());
  if (st.status === "succeeded") {
    console.log("video_url:", st.content.video_url);
    break;
  }
  if (["failed", "canceled", "cancelled"].includes(st.status)) throw new Error(JSON.stringify(st));
  await new Promise((r) => setTimeout(r, 6000));
}`

    case 'kling':
      if (lang === 'curl') {
        return `# 1. 提交快手可灵 Kling 任务（支持 text2video / image2video / multi-image2video / omni-video）
curl -sS -X POST "${base}/v1/videos/image2video" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model_name": "kling-v4",
    "prompt": "落日余晖下的海浪慢动作拍打礁石，镜头缓缓拉近",
    "image": "https://example.com/start.jpg",
    "image_tail": "https://example.com/end.jpg",
    "mode": "pro",
    "duration": "5",
    "aspect_ratio": "16:9",
    "sound": "on"
  }'

# 2. 轮询状态（返回 code=0, data.task_status=succeed, data.task_result.videos[0].url）
curl -sS "${base}/v1/videos/image2video/<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {"Authorization": "Bearer ${key}", "Content-Type": "application/json"}

# 纯 Base64 字符串无需手写 data:image/... 前缀，网关自动识别 MIME
r = requests.post(
    f"{BASE}/v1/videos/image2video",
    headers=HEADERS,
    json={
        "model_name": "kling-v4",
        "prompt": "落日余晖下的海浪慢动作拍打礁石",
        "image": "https://example.com/start.jpg",
        "mode": "pro",
        "duration": "5",
        "aspect_ratio": "16:9",
        "sound": "on",
    },
    timeout=60,
)
r.raise_for_status()
task_id = r.json()["data"]["task_id"]

while True:
    st = requests.get(f"{BASE}/v1/videos/image2video/{task_id}", headers=HEADERS, timeout=30).json()
    data = st["data"]
    if data["task_status"] == "succeed":
        print("完成:", data["task_result"]["videos"][0]["url"])
        break
    if data["task_status"] == "failed":
        raise RuntimeError(st)
    time.sleep(6)`
      }
      return `const BASE = "${base}";
const headers = { Authorization: "Bearer ${key}", "Content-Type": "application/json" };

const res = await fetch(\`\${BASE}/v1/videos/image2video\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    model_name: "kling-v4",
    prompt: "落日余晖下的海浪慢动作拍打礁石",
    image: "https://example.com/start.jpg",
    mode: "pro",
    duration: "5",
    aspect_ratio: "16:9",
    sound: "on",
  }),
}).then((r) => r.json());

const taskId = res.data.task_id;
for (;;) {
  const st = await fetch(\`\${BASE}/v1/videos/image2video/\${taskId}\`, { headers }).then((r) => r.json());
  if (st.data.task_status === "succeed") {
    console.log("video_url:", st.data.task_result.videos[0].url);
    break;
  }
  if (st.data.task_status === "failed") throw new Error(JSON.stringify(st));
  await new Promise((r) => setTimeout(r, 6000));
}`

    case 'minimax':
      if (lang === 'curl') {
        return `# 1. 提交 MiniMax 海螺官方视频任务
curl -sS -X POST "${base}/v1/video_generation" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "MiniMax-Hailuo-3.0",
    "prompt": "无人机穿越云雾缭绕的翠绿峡谷，阳光洒在水面",
    "first_frame_image": "https://example.com/start.jpg",
    "duration": 6,
    "resolution": "768P"
  }'

# 2. 查询任务状态
curl -sS "${base}/v1/query/video_generation?task_id=<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"

# 3. 获取下载链接（兼容海螺 files/retrieve）
curl -sS "${base}/v1/files/retrieve?file_id=<FILE_ID>" \\
  -H "Authorization: Bearer ${key}"`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {"Authorization": "Bearer ${key}", "Content-Type": "application/json"}

r = requests.post(
    f"{BASE}/v1/video_generation",
    headers=HEADERS,
    json={
        "model": "MiniMax-Hailuo-3.0",
        "prompt": "无人机穿越云雾缭绕的翠绿峡谷",
        "duration": 6,
        "resolution": "768P",
    },
    timeout=60,
)
r.raise_for_status()
task_id = r.json()["task_id"]

while True:
    st = requests.get(f"{BASE}/v1/query/video_generation", params={"task_id": task_id}, headers=HEADERS, timeout=30).json()
    if st.get("status") == "Success":
        file_info = requests.get(f"{BASE}/v1/files/retrieve", params={"file_id": st["file_id"]}, headers=HEADERS, timeout=30).json()
        print("完成:", file_info["file"]["download_url"])
        break
    if st.get("status") == "Fail":
        raise RuntimeError(st)
    time.sleep(6)`
      }
      return `const BASE = "${base}";
const headers = { Authorization: "Bearer ${key}", "Content-Type": "application/json" };

const { task_id } = await fetch(\`\${BASE}/v1/video_generation\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    model: "MiniMax-Hailuo-3.0",
    prompt: "无人机穿越云雾缭绕的翠绿峡谷",
    duration: 6,
    resolution: "768P",
  }),
}).then((r) => r.json());

for (;;) {
  const st = await fetch(\`\${BASE}/v1/query/video_generation?task_id=\${task_id}\`, { headers }).then((r) => r.json());
  if (st.status === "Success") {
    const f = await fetch(\`\${BASE}/v1/files/retrieve?file_id=\${st.file_id}\`, { headers }).then((r) => r.json());
    console.log("download_url:", f.file.download_url);
    break;
  }
  if (st.status === "Fail") throw new Error(JSON.stringify(st));
  await new Promise((r) => setTimeout(r, 6000));
}`

    case 'veo':
      if (lang === 'curl') {
        return `# 1. 提交 Google Veo 3.1 LRO 视频任务
curl -sS -X POST "${base}/v1beta/models/veo-3.1-generate-preview:predictLongRunning" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "instances": [
      { "prompt": "Sunlight filtering through a quiet bamboo forest, realistic 4k cinema camera" }
    ],
    "parameters": {
      "aspectRatio": "16:9",
      "resolution": "720p",
      "durationSeconds": 8,
      "generateAudio": true
    }
  }'

# 2. 轮询 LRO 状态（name 形如 operations/<TASK_ID>）
curl -sS "${base}/v1beta/operations/<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {"Authorization": "Bearer ${key}", "Content-Type": "application/json"}

r = requests.post(
    f"{BASE}/v1beta/models/veo-3.1-generate-preview:predictLongRunning",
    headers=HEADERS,
    json={
        "instances": [{"prompt": "Sunlight filtering through a quiet bamboo forest, realistic 4k"}],
        "parameters": {"aspectRatio": "16:9", "resolution": "720p", "durationSeconds": 8, "generateAudio": True},
    },
    timeout=60,
)
r.raise_for_status()
op_name = r.json()["name"]  # operations/<task_id>

while True:
    st = requests.get(f"{BASE}/v1beta/{op_name}", headers=HEADERS, timeout=30).json()
    if st.get("done"):
        if st.get("error"):
            raise RuntimeError(st["error"])
        samples = st["response"]["generateVideoResponse"]["generatedSamples"]
        print("完成:", samples[0]["video"]["uri"])
        break
    time.sleep(6)`
      }
      return `const BASE = "${base}";
const headers = { Authorization: "Bearer ${key}", "Content-Type": "application/json" };

const op = await fetch(\`\${BASE}/v1beta/models/veo-3.1-generate-preview:predictLongRunning\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    instances: [{ prompt: "Sunlight filtering through a quiet bamboo forest, realistic 4k" }],
    parameters: { aspectRatio: "16:9", resolution: "720p", durationSeconds: 8, generateAudio: true },
  }),
}).then((r) => r.json());

for (;;) {
  const st = await fetch(\`\${BASE}/v1beta/\${op.name}\`, { headers }).then((r) => r.json());
  if (st.done) {
    if (st.error) throw new Error(JSON.stringify(st.error));
    console.log("uri:", st.response.generateVideoResponse.generatedSamples[0].video.uri);
    break;
  }
  await new Promise((r) => setTimeout(r, 6000));
}`

    case 'ltx':
      if (lang === 'curl') {
        return `# 1. 提交 Lightricks LTX 官方视频任务
curl -sS -X POST "${base}/v1/text-to-video" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "ltx-video-2.5-pro",
    "prompt": "A vintage steam train crossing a snowy mountain viaduct at sunrise",
    "resolution": "1920x1080",
    "duration": 6,
    "fps": 24,
    "generate_audio": true
  }'

# 2. 轮询状态
curl -sS "${base}/v1/tasks/<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {"Authorization": "Bearer ${key}", "Content-Type": "application/json"}

r = requests.post(
    f"{BASE}/v1/text-to-video",
    headers=HEADERS,
    json={
        "model": "ltx-video-2.5-pro",
        "prompt": "A vintage steam train crossing a snowy mountain viaduct at sunrise",
        "resolution": "1920x1080",
        "duration": 6,
        "fps": 24,
        "generate_audio": True,
    },
    timeout=60,
)
r.raise_for_status()
task_id = r.json()["id"]

while True:
    st = requests.get(f"{BASE}/v1/tasks/{task_id}", headers=HEADERS, timeout=30).json()
    status = str(st.get("status", "")).lower()
    if status in ("completed", "succeeded"):
        print("完成:", st.get("video_url") or st["outputs"][0]["url"])
        break
    if status in ("failed", "canceled", "cancelled"):
        raise RuntimeError(st)
    time.sleep(6)`
      }
      return `const BASE = "${base}";
const headers = { Authorization: "Bearer ${key}", "Content-Type": "application/json" };

const task = await fetch(\`\${BASE}/v1/text-to-video\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    model: "ltx-video-2.5-pro",
    prompt: "A vintage steam train crossing a snowy mountain viaduct at sunrise",
    resolution: "1920x1080",
    duration: 6,
    fps: 24,
    generate_audio: true,
  }),
}).then((r) => r.json());

for (;;) {
  const st = await fetch(\`\${BASE}/v1/tasks/\${task.id}\`, { headers }).then((r) => r.json());
  const status = String(st.status || "").toLowerCase();
  if (["completed", "succeeded"].includes(status)) {
    console.log("video_url:", st.video_url || st.outputs?.[0]?.url);
    break;
  }
  if (["failed", "canceled", "cancelled"].includes(status)) throw new Error(JSON.stringify(st));
  await new Promise((r) => setTimeout(r, 6000));
}`

    default:
      if (lang === 'curl') {
        return `# 1. 统一 Runway / OpenAI / xAI 接口（支持全部 41 个视频模型、首尾帧与 @图片1 多图参考）
curl -sS -X POST "${base}/v1/videos" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "seedance-2-5",
    "prompt": "白发女子身着黑色纱裙站在冷白追光舞台中央，参考 @图片1 面部特征",
    "resolution": "720p",
    "ratio": "16:9",
    "duration": 5,
    "audio": true,
    "reference_images": [
      { "url": "https://example.com/portrait.jpg" }
    ]
  }'

# 2. 轮询状态
curl -sS "${base}/v1/videos/<TASK_ID>" \\
  -H "Authorization: Bearer ${key}"

# 3. 直接流式下载二进制 MP4 文件
curl -L "${base}/v1/videos/<TASK_ID>/content" \\
  -H "Authorization: Bearer ${key}" -o output.mp4`
      }
      if (lang === 'python') {
        return `import time, requests

BASE = "${base}"
HEADERS = {"Authorization": "Bearer ${key}", "Content-Type": "application/json"}

r = requests.post(
    f"{BASE}/v1/videos",
    headers=HEADERS,
    json={
        "model": "seedance-2-5",
        "prompt": "镜头缓慢推近，清晨阳光洒在平静湖面，写实电影质感",
        "resolution": "720p",
        "ratio": "16:9",
        "duration": 5,
        "audio": True,
    },
    timeout=60,
)
r.raise_for_status()
task_id = r.json()["id"]

while True:
    st = requests.get(f"{BASE}/v1/videos/{task_id}", headers=HEADERS, timeout=30).json()
    if st.get("status") in ("completed", "succeeded"):
        mp4 = requests.get(f"{BASE}/v1/videos/{task_id}/content", headers=HEADERS, timeout=120)
        mp4.raise_for_status()
        with open("output.mp4", "wb") as f:
            f.write(mp4.content)
        print("已下载 output.mp4")
        break
    if st.get("status") in ("failed", "canceled", "cancelled"):
        raise RuntimeError(st)
    time.sleep(6)`
      }
      return `import fs from "node:fs";

const BASE = "${base}";
const headers = { Authorization: "Bearer ${key}", "Content-Type": "application/json" };

const task = await fetch(\`\${BASE}/v1/videos\`, {
  method: "POST",
  headers,
  body: JSON.stringify({
    model: "seedance-2-5",
    prompt: "镜头缓慢推近，清晨阳光洒在平静湖面，写实电影质感",
    resolution: "720p",
    ratio: "16:9",
    duration: 5,
    audio: true,
  }),
}).then((r) => r.json());

for (;;) {
  const st = await fetch(\`\${BASE}/v1/videos/\${task.id}\`, { headers }).then((r) => r.json());
  if (["completed", "succeeded"].includes(st.status)) {
    const resp = await fetch(\`\${BASE}/v1/videos/\${task.id}/content\`, { headers });
    fs.writeFileSync("output.mp4", Buffer.from(await resp.arrayBuffer()));
    console.log("Saved output.mp4");
    break;
  }
  if (["failed", "canceled", "cancelled"].includes(st.status)) throw new Error(JSON.stringify(st));
  await new Promise((r) => setTimeout(r, 6000));
}`
  }
}

export function buildMultimodalSnippet(
  kind: MultimodalExampleKey,
  lang: 'curl' | 'python',
  baseUrl: string,
  apiKey: string
): string {
  const base = cleanBase(baseUrl)
  const key = cleanKey(apiKey)

  switch (kind) {
    case 'responses_audio':
      if (lang === 'curl') {
        return `# Responses 音频理解（MP3 / WAV，支持 stream: true 流式输出）
AUDIO_B64=$(base64 < sample.mp3 | tr -d '\\r\\n')
curl -N -X POST "${base}/v1/responses" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d "{
    \\"model\\": \\"gpt-6.3-astra\\",
    \\"stream\\": true,
    \\"input\\": [{
      \\"role\\": \\"user\\",
      \\"content\\": [
        { \\"type\\": \\"input_text\\", \\"text\\": \\"请听这段音频并用中文准确总结。\\" },
        { \\"type\\": \\"input_audio\\", \\"audio_url\\": \\"data:audio/mpeg;base64,$AUDIO_B64\\" }
      ]
    }]
  }"`
      }
      return `import base64, requests

with open("sample.mp3", "rb") as f:
    b64 = base64.b64encode(f.read()).decode("ascii")

resp = requests.post(
    "${base}/v1/responses",
    headers={"Authorization": "Bearer ${key}", "Content-Type": "application/json"},
    json={
        "model": "gpt-6.3-astra",
        "stream": True,
        "input": [{
            "role": "user",
            "content": [
                {"type": "input_text", "text": "请听这段音频并准确转录/总结内容。"},
                {"type": "input_audio", "audio_url": f"data:audio/mpeg;base64,{b64}"},
            ],
        }],
    },
    stream=True,
    timeout=120,
)
resp.raise_for_status()
for line in resp.iter_lines(decode_unicode=True):
    if line:
        print(line)`

    case 'chat_audio':
      if (lang === 'curl') {
        return `# Chat Completions 音频理解（标准 OpenAI input_audio 格式，自动兼容流式与非流式）
AUDIO_B64=$(base64 < sample.mp3 | tr -d '\\r\\n')
curl -N -X POST "${base}/v1/chat/completions" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d "{
    \\"model\\": \\"gpt-6.3-astra\\",
    \\"stream\\": true,
    \\"messages\\": [{
      \\"role\\": \\"user\\",
      \\"content\\": [
        { \\"type\\": \\"text\\", \\"text\\": \\"请总结这段音频里说了什么。\\" },
        { \\"type\\": \\"input_audio\\", \\"input_audio\\": { \\"data\\": \\"$AUDIO_B64\\", \\"format\\": \\"mp3\\" } }
      ]
    }]
  }"`
      }
      return `import base64, requests

with open("sample.mp3", "rb") as f:
    b64 = base64.b64encode(f.read()).decode("ascii")

resp = requests.post(
    "${base}/v1/chat/completions",
    headers={"Authorization": "Bearer ${key}", "Content-Type": "application/json"},
    json={
        "model": "gpt-6.3-astra",
        "stream": True,
        "messages": [{
            "role": "user",
            "content": [
                {"type": "text", "text": "请总结这段音频里说了什么。"},
                {"type": "input_audio", "input_audio": {"data": b64, "format": "mp3"}},
            ],
        }],
    },
    stream=True,
    timeout=120,
)
resp.raise_for_status()
for line in resp.iter_lines(decode_unicode=True):
    if line:
        print(line)`

    case 'responses_video':
      if (lang === 'curl') {
        return `# Responses 视频抽帧理解（直接传 video_url，网关自动均匀抽帧；也支持客户端自行预抽帧传多张 input_image）
VIDEO_B64=$(base64 < demo.mp4 | tr -d '\\r\\n')
curl -N -X POST "${base}/v1/responses" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d "{
    \\"model\\": \\"gpt-6.3-astra\\",
    \\"stream\\": true,
    \\"input\\": [{
      \\"role\\": \\"user\\",
      \\"content\\": [
        { \\"type\\": \\"input_text\\", \\"text\\": \\"请按时间顺序描述这段视频的画面与动作变化。\\" },
        { \\"type\\": \\"video_url\\", \\"video_url\\": { \\"url\\": \\"data:video/mp4;base64,$VIDEO_B64\\", \\"max_frames\\": 6 } }
      ]
    }]
  }"`
      }
      return `import base64, requests

with open("demo.mp4", "rb") as f:
    b64 = base64.b64encode(f.read()).decode("ascii")

resp = requests.post(
    "${base}/v1/responses",
    headers={"Authorization": "Bearer ${key}", "Content-Type": "application/json"},
    json={
        "model": "gpt-6.3-astra",
        "stream": True,
        "input": [{
            "role": "user",
            "content": [
                {"type": "input_text", "text": "请按时间顺序描述这段视频的画面变化。"},
                {"type": "video_url", "video_url": {"url": f"data:video/mp4;base64,{b64}", "max_frames": 6}},
            ],
        }],
    },
    stream=True,
    timeout=120,
)
resp.raise_for_status()
for line in resp.iter_lines(decode_unicode=True):
    if line:
        print(line)`

    default:
      if (lang === 'curl') {
        return `# Chat Completions 视频抽帧理解（支持 MP4/WebM/MOV/GIF Base64 或公网视频 URL）
curl -N -X POST "${base}/v1/chat/completions" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-6.3-astra",
    "stream": true,
    "messages": [{
      "role": "user",
      "content": [
        { "type": "text", "text": "请描述这个视频里发生了什么事件。" },
        { "type": "video_url", "video_url": { "url": "https://example.com/demo.mp4", "max_frames": 6 } }
      ]
    }]
  }'`
      }
      return `import base64, requests

with open("demo.mp4", "rb") as f:
    b64 = base64.b64encode(f.read()).decode("ascii")

resp = requests.post(
    "${base}/v1/chat/completions",
    headers={"Authorization": "Bearer ${key}", "Content-Type": "application/json"},
    json={
        "model": "gpt-6.3-astra",
        "stream": True,
        "messages": [{
            "role": "user",
            "content": [
                {"type": "text", "text": "请描述这个视频里发生了什么。"},
                {"type": "video_url", "video_url": {"url": f"data:video/mp4;base64,{b64}", "max_frames": 6}},
            ],
        }],
    },
    stream=True,
    timeout=120,
)
resp.raise_for_status()
for line in resp.iter_lines(decode_unicode=True):
    if line:
        print(line)`
  }
}

export function buildTextAndImageSnippets(baseUrl: string, apiKey: string): {
  responses: string
  chat: string
  images: string
  imageBridge: string
} {
  const base = cleanBase(baseUrl)
  const key = cleanKey(apiKey)
  return {
    responses: `curl -N -X POST "${base}/v1/responses" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-6.3-astra",
    "stream": true,
    "input": "用 3 句话介绍快速排序的核心思想。"
  }'`,
    chat: `curl -N -X POST "${base}/v1/chat/completions" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-6.3-astra",
    "stream": true,
    "messages": [
      { "role": "user", "content": "用 Python 写一个支持指数退避的重试装饰器。" }
    ]
  }'`,
    images: `curl -sS -X POST "${base}/v1/images/generations" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gpt-image-1.5",
    "prompt": "雨后东京巷口暖色调胶片摄影，高细节",
    "size": "1024x1024"
  }'`,
    imageBridge: `# 直接通过对话接口选择生图模型，也支持显式 imageSize: "2K" / "4K"
curl -sS -X POST "${base}/v1/chat/completions" \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "gemini-3.1-flash-image-preview",
    "messages": [
      { "role": "user", "content": "生成一张清晨雾气中的江南水乡写实摄影" }
    ],
    "imageConfig": { "imageSize": "2K", "aspectRatio": "16:9" }
  }'`,
  }
}
