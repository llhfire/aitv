# 达人带货与创作工具箱手册

## 本地 main 新增视频处理

从 `/studio/tools` 进入，查看 `GET /api/oneclick/jobs/media-tools` 返回的目录、参数、价格与可用性。参考广告入口可把选中的原片带入拍摄方案工具。助手操作 `media.video_plan` 只准备参数。制作前仍需核对素材归属、外部配置和对应动作报价。任务中心按 `mediakit` 筛选，打开详情查看结果。画面价签和口播比对只作人工复核提示。基础动作清单见[功能清单第九节](feature-inventory.md#mediakit)，验收见[待验收清单](acceptance.md)。

接手达人项目时，先选用已授权的测试商品，记录解析来源和保存后的项目，再关闭并重新打开项目。核对商品标题、图片、用户修改和方案。商城详情与视频挂车解析使用不同接口。检查失败时先区分链接类型、外部接口配置、传输异常和项目保存。请勿用重复付费生成代替保存检查。

适用代码：`backend/internal/commerce/`、`backend/internal/mediatools/`、`backend/internal/creativepreview/{commerce_*,tools_api}.go`、`web/src/pages/creative/{creative-commerce*,commerce-*,creative-toolbox,toolbox-*}.tsx`。

## 1. 达人带货四阶段工作台

入口：`/studio/commerce`（项目列表）与 `/studio/commerce/:projectId`（项目详情）；接口统一在 `/api/commerce/*` 下，要求登录会话、`X-Creative-Workspace-Id` 与同源写请求，所有项目按 `OwnerID` 隔离。持久化：与账号库同一数据库中的 `commerce_projects` 与 `commerce_goods_cache`（`Store.Migrate()` 在启动时自动迁移）。项目采用乐观版本 `version` 更新。

| 阶段 | 页面要点 | 主要后端动作 |
| --- | --- | --- |
| 1. 选品与建档 | 粘贴抖音分享链接/商品 ID 解析商品（标题、价格、主图、SKU 等）；导入飞书公开文档或直接粘贴正文/上传 `.md`/`.txt`，生成 Brief 与商品画像 | `POST /api/commerce/projects`、`POST /projects/:id/parse-goods`、`POST /projects/:id/fetch-feishu`、`PUT /projects/:id` |
| 2. 脚本与拍摄指引 | 生成 3 个差异化方向的多版本脚本矩阵（`ScriptPlan.versions`：切入点、时长、逐镜 `ScriptShot` 对白/动作/运镜/字幕/音效/证件提示 `certificateNote`，以及时间轴槽位 `videoSlots` 与 AI 植入 `aiInsertions`），美妆类默认「机制/养肤/遮瑕」等自适应方向，其他品类按画像自适应；同时输出商品 Brief 提炼 `briefDigest`、单段口播稿 `oralScript`、摘要 `summary`、恰好 5 条发布文案 `publishCopies`、必提/可选话题 `topics.required/optional` 与拍摄准备/合规提示；支持方案内联编辑（分镜、口播、证书位置、槽位时间轴、AI 提示词，经 `PUT /projects/:id` 保存 `scriptPlan`/`selectedVersionId`）、预览、切换选定版本、复制/打印、导出 TXT/Markdown、提词器/打印版、生成/撤销只读分享链接 | `POST /projects/:id/generate-plan`、`PUT /projects/:id`、`POST /projects/:id/select-version`、`PUT /projects/:id/storyboard`、`POST/DELETE /projects/:id/share` |
| 3. 镜头编排与 AI 钩子 | 四段式分镜 `hook / intro / proof / cta`；每个镜头可选 `live_action` 真人实拍、`ai_generated` AI 生成、`product_pip` 商品图画中画；可用 AI 风格化钩子建议、生成候选素材并同步状态；支持上传实拍素材与选择候选 | `POST /projects/:id/suggest-hooks`、`POST /projects/:id/generate-slot`、`POST /projects/:id/sync-slots`、`PUT /projects/:id/storyboard` |
| 4. 口播上传与一键成片 | 上传最多 20 条原片并分析去气口/对齐；审阅时间线 EDL（片段类型 `ai_clip` / `live_clip` / `image_clip`、裁剪区间、倍速、画中画、字幕）；按多个钩子候选批量渲染测流版本，查看成片列表（支持复制分享链接与移动端长按保存提示） | `POST /projects/:id/analyze-raw`、`PUT /projects/:id/edl`、`POST /projects/:id/render` |

### 移动端 H5 行为

- `≤767px` 使用工作区底部五栏导航（`WorkspaceMobileBottomNav`，`use-media-query.ts` 的 `useIsMobileViewport`）；带货工作台阶段 1–3 可正常操作，阶段 4 在移动端隐藏并展示「请在电脑端打开进行剪辑」提示，不提供伪编辑入口。
- 提词器与成片/素材按钮保持触控最小尺寸；分享链接使用复制按钮并提供移动端长按保存提示；窄屏卡片重排、不整体缩放页面。
- 长视频能力不回退：一键参考广告/编辑原片对 30–180 秒视频按确定性分段策略拆分提交并合成，单段 20 积分、失败或未开始分段退款、已完成分段保留复用，超时与 `needs_attention` 由运营待核对任务台处理。

### 能力探测

`GET /api/commerce/capabilities` 返回 `tikhubConfigured`、`justoneConfigured`、`asrConfigured`、`asrModel`、`ffmpeg`、`visionConfigured`、`videoModelConfigured`、`imageModelConfigured`；前端据此提示缺失配置，不阻断用户填写其他阶段内容。当前源码的 `visionConfigured` 只反映 `vision` 阶段是否已配置且通过目录验证。参考广告命中片段报价依赖这个阶段。目录验证不能证明真实图片输入可用。

### 1.1 抖音选品按链接类型查询

`POST /api/commerce/projects/:id/parse-goods` 接收 `{ shareText }`，先查 24 小时商品缓存。未命中时，商城商品查询只需配置 JustOneAPI。只有从视频或笔记中提取挂车商品时才额外需要 TikHub。

| 输入 | 如何取得商品 ID | 查询商品详情需要的配置 |
| --- | --- | --- |
| 15–22 位商品 ID、可提取商品 ID 的商品长链接 | 直接读取 ID | JustOneAPI |
| 商城商品短链或含短链的分享文案 | 读取 `v.douyin.com` 跳转地址，从商品链接提取 ID。读取跳转无需向抖音发送第三方凭据 | JustOneAPI |
| 视频或笔记链接、明确跳转至视频或笔记的短链 | 通过 TikHub 获取挂车摘要，提取商品 ID | TikHub 和 JustOneAPI |

短链跳转后既取不到商品 ID，又无法确认是视频或笔记时，返回 `400 goods_resolve_failed`。服务端不会将未知短链交给 TikHub。请从商品详情页重新分享或直接填写商品 ID。视频或笔记没有挂车商品时返回 `404 goods_not_found`。

缓存未命中时，服务端先读取 JustOneAPI 配置，仅在确认需要挂车解析时读取 TikHub 配置。凭据来自「模型配置 → 外部数据接口」（`creative_external_configs`，依赖 `.settings-key`），未配置时分别回退到 `JUSTONE_TOKEN` 和 `TIKHUB_TOKEN`。出站请求使用严格公网 HTTPS 策略，拒绝回环、私网、非 HTTPS、URL userinfo 与异常路径。能力接口的 `justoneConfigured` 和 `tikhubConfigured` 分别表示凭据配置状态，不能证明上游网络可达或额度充足。

- TikHub 的视频查询使用 `GET /api/v1/douyin/app/v3/fetch_one_video_by_share_url`，以 `share_url` 传入分享链接并使用 Bearer 鉴权，超时 60 秒。业务码为 200 时，从 `data.aweme_detail` 提取挂车摘要。
- JustOneAPI 的商品详情查询使用 `GET /api/douyin-ec/get-item-sku-info/v2`，以 `itemId` 传入商品 ID，使用移动端 UA，可能消耗账户额度。业务码 0 时读取 SKU 与价格。业务码 202 时停止查询，返回 `goods.partial=true`，有挂车摘要时保留摘要，否则提示手填资料。业务码 301 时默认等待 500 毫秒重试一次。业务码 601 表示额度不足，先核对余额再查询。

#### 商品缓存与图片导入

- **项目保存**。解析成功后，服务端将分享文案、商品 ID、商品详情和已导入的图片资源 ID 写入当前账号的带货项目，保存成功后才返回结果。再次打开项目直接读取已保存的资料，无需重新解析。商品名称优先显示已保存的档案名称，其次用商品简称或标题。
- **保留范围**。每个项目保存一份当前商品资料，独立于 24 小时查询缓存。重新解析其他商品会替换该项目的当前商品。要保留两件商品，请分别建项目。删除项目会移除该项目的商品记录，已导入的素材另行管理。
- 解析结果写入 `commerce_goods_cache`，缓存键为去除首尾空白后输入文本的 SHA-256（`goods:<hex>`）。`parse-goods` 整体超时 120 秒，短链解析和上游查询共用这段时间。
- 商品图片最多导入 5 张到 TOS（每张上限 10MB，最多处理 12 个 URL），写入项目 `Goods`；项目名仍是默认「未命名带货项目」时自动改为商品标题。
- 项目详情 `profile`（商品画像）含商品名、目标人群、核心卖点、必提机制/价格、活动机制、达人人设、禁用词等，来自解析与后续脚本生成。

### 1.2 飞书公开文档导入与权限降级

`POST /api/commerce/projects/:id/fetch-feishu {url}`：

- 仅允许 HTTPS，域名白名单为 `feishu.cn`、`larkoffice.com`、`feishu.net`、`larksuite.com` 及其子域名；拒绝 URL userinfo 与 fragment，出站仍走严格公网 HTTPS 校验。
- 单页 HTML 上限 4MB；提取正文最多 30,000 字符，标题最多 500 字符；正文经规范化后写入项目 `BriefText`，标题作为前缀加入。抓取超时 90s。
- 文档遇到登录/通行证路径、权限提示页或 401/403/登录墙时返回 HTTP 422 `feishu_auth_required`，原文：`该飞书文档需要登录权限，请在飞书开启「互联网获得链接的人可阅读」或直接粘贴正文/导入 Markdown`。
- 超时返回 504 `feishu_fetch_timeout`；其他抓取失败返回 502 `feishu_fetch_failed`。
- UI 始终提供「手动粘贴正文」与 `.md`/`.txt` 文件导入作为降级路径，不依赖飞书应用授权或租户 Token。

### 1.3 文本模型、分镜素材与自动剪辑

- **文本模型解析**：带货脚本/画像等文本任务优先使用已验证的 `general_text` 阶段，缺失时回退已验证的 `drama_draft`；均不可用返回 503 `model_not_configured`（原文：`文本模型尚未配置或未验证，请先在「模型设置」中配置并验证文本模型`）。生成脚本所需资料见 1.4。生成后项目状态置为 `planned`，若当前已选脚本版本仍存在则保留选择。
- **AI 分镜候选（`generate-slot`）**：基于画布任务管理器创建 `canvas_image` 或 `canvas_video` 任务，`ClientContextJSON` 记录 `{commerceProjectId, commerceShotId}`；图像为 9:16，视频时长按镜头时长钳制在 4–15 秒（缺省 5 秒）、9:16、720p 文生视频。候选加入镜头 `candidates` 并处于排队态；`sync-slots` 把画布任务状态同步回候选，仍未选择素材时自动选中首个成功结果。运营任务监控即通过该上下文/`ProjectID` 把任务归为「达人带货」。

  > **时长与 Sub2API 执行边界（源码核对）**：`generate-slot` 走独立的带货请求入口，仍在 `backend/internal/creativepreview/commerce_handlers.go` 中把请求时长钳制为 4–15 秒（缺省 5 秒；9:16、720p、`canvas_video`/`text_to_video`），它不调用一键制作的报价/阶段参数校验，也没有带货专属的 Sub2API 时长改写或提前验证。写入 `creative_canvas_tasks` 后由共享画布任务执行器执行：当 `video_generate` 阶段被显式声明 `videoProtocol: "sub2api"` 时，`canvas_tasks_media.go` 会调用 `ApplySub2APIVideoOptions` 应用 Sub2API 规则——本路径没有视频/音频参考，纯图片/文生视频时长只接受 5–30 秒整数或 -1，因此从镜头生成的 4 秒视频会在提交上游前失败，5–15 秒可用；9:16 与 720p 合法。非 sub2api 绑定仍保持原 4–15 秒行为。不要把一键制作的报价校验或 4–30/5–30 规则套用到其它流程（`backend/internal/protocol/sub2api_video.go`、`backend/internal/oneclick/sub2api_video.go`、`backend/internal/creativepreview/canvas_tasks_media.go`）。
- **原片分析去气口（`analyze-raw`）**：`rawVideoIds` 1–20 个且必须为当前账号的视频素材，项目需已有分镜。全局并发信号量 2，超限返回 429。逐条下载到临时目录（单条上限 256MB）：
  1. FFmpeg `silencedetect` 做人声活动检测（VAD 默认值：噪声阈值 -32dB、最短静音 350ms、前后保留 80ms、最短语音 180ms）；无音轨、检测不到静音或过滤后无语音时退回整段。
  2. 提取 16kHz 单声道 WAV（按上下文），若已配置 ASR 则转写；若 ASR 结果无时间戳或只有单段，则用 `DistributeTranscriptToSpeech` 将文本按语音段时长分配。
  3. 可选调用文本模型把转写片段对齐到分镜镜头（`AlignTranscriptToStoryboard`）；模型失败返回 502 `alignment_failed`。保存规范化后的 EDL 到项目。
- **成片渲染（`render`）**：可传 `hookCandidateIds`（最多 5 个，超出返回 400 `too_many_variants`）与 `variantLabel`；没有 EDL 索引项返回 `edl_empty`。每个钩子候选必须是成功且带 `resourceId` 的素材，否则 `hook_candidate_not_found` / `hook_candidate_not_ready`。钩子替换只改 EDL 的 `hook` 段（无 hook 段时前置插入并顺延字幕时间），并保留商品图画中画（默认右上）。输出尺寸：`9:16|空 -> 1080x1920`、`16:9 -> 1920x1080`、`1:1 -> 1080x1080`、`4:3 -> 1440x1080`、`3:4 -> 1080x1440`，帧率按有效范围钳制；片段速度 0.5–2.0，越界返回 `invalid_edl`；画中画位置支持 `top_right`（默认）、`top_left`、`bottom_right`、`bottom_left`。
- **字幕与音画处理**：FFmpeg 按镜头裁剪拼接为 H.264，画中画、响度归一（loudnorm），字幕生成抖音安全区 ASS（1080x1920 基准，避开右侧点赞栏与底部文案区，字体 `Noto Sans CJK SC`，支持高亮样式）。若本机 `ffmpeg` 同时不支持 `subtitles` 与 `ass` 滤镜，则**不失败**：跳过字幕烧录，输出 `BurnedSubs=false`，其余剪辑/响度/PIP 正常完成。
- 成片写入 TOS 视频素材并向项目 `outputs` 追加 `OutputVideoRecord`（变体标签、钩子候选 ID、资源 ID、时长、宽高、是否烧录字幕、创建时间）；任一变体失败会整体报错且不保存部分结果。渲染错误会做敏感信息清洗，不把内部地址或密钥写回项目。
- 当前 `generate-slot` 会创建画布任务并产生模型费用（画布侧未接积分扣减），`analyze-raw` / `render` 本身不扣积分；相关带货场景（`commerce.*`）出现在定价页与分析估算中，后续接入计费时需同时保持阶段/场景价格一致性。

### 1.4 方案编辑、只读分享与生产验收发现（2026-12-19）

- **生成合同**：`generate-plan` 接受已有商品信息，也接受单独保存的 Brief 正文、商品名称或至少一条非空核心卖点。仅填补充要求或达人人设等无商品资料的请求返回 `400 goods_required`。手填方式不生成商品 ID 或图片，生成提示词要求保留未知项。生成成功后 `scriptPlan.versions` 默认 3 套自适应方向，每套含 `shots`、`videoSlots`、`aiInsertions`（AI 植入必须带提示词）；`certificateNote` 为逐镜可选字段，空值可保持为空。
- **内联编辑与导出**：前端 `commerce-plan-editor.tsx` 修改 `scriptPlan` 后经 `PUT /api/commerce/projects/:id` 保存（乐观版本 `version`）；支持 `commerce-plan-preview-modal.tsx` 预览、复制打印稿、导出 TXT/Markdown、`commerce-teleprompter-modal.tsx` 全屏提词器。预览/导出与公开分享共用后端规范化的方案副本。
- **只读分享**：`POST /api/commerce/projects/:id/share` 为项目生成随机 `share_token`（重复调用复用已有令牌），`DELETE` 清空撤销；`GET /api/commerce/share/:token` 返回公开 DTO（仅标题、商品公开字段、画像与规范化脚本方案，移除 `briefDigest`、内部资源 ID、原片、EDL 与成片等字段）；`GET /s/commerce/:token` 返回独立只读页面并加载内嵌 `/commerce-share.js`、`/commerce-share.css`（禁用缓存、`nosniff`/`no-referrer`，页面含 `X-Frame-Options: DENY` 与 `noindex,nofollow`）。撤销后公开 API 返回 404 `share_not_found`。
- **2026-12-19 生产验收**：旧「未识别到有效的抖音分享链接或商品 ID」问题未复现；生产方案生成（`general_text` qwen-flash）、内联编辑保存刷新、预览、TXT/MD 导出、分享生成/匿名预览/撤销均通过；匿名页未泄露账号邮箱、工作区/项目 ID、内部路径或接口路径。阶段 3/4 只读可打开，阶段 3 在商品主图未入库时提示「阶段 1 尚未入库商品主图；解析商品后即可点选作为画中画。」。
- **该次发布的生产发现（历史记录，详见 [validation.md](validation.md) 1.7）**：① 生产 `parse-goods` 返回 502 `goods_fetch_failed`（后台已有 TikHub/JustOneAPI 配置，需核对上游与出口网络）；② 手动 Brief 无商品时无法进入阶段二，且页面无手工商品补录入口；③ `certificateNote` 可保存但未在预览与公开分享页展示；④ 顶部 `TaskAlertToast` 横幅遮挡阶段二底部「选定该版本并进入镜头编排」按钮，关闭后可点；⑤ 登录页面请求 `GET /api/assets`、`/api/canvas-projects/<id>` 等返回 404（组合层路由覆盖缺口）；⑥ 表单字段缺少 `id`/`name`，无障碍告警较多。

## 2. 创作工具箱（`/studio/tools`）

入口组件 `web/src/pages/creative/creative-toolbox.tsx`，四个标签页：**视频抽帧**、**横转竖改比例**、**字幕与剧本拆解**、**爆款提示词广场**。前三项调用 `/api/creative-tools/*`；提示词广场是纯前端静态数据（`web/src/pages/creative/prompt-plaza-data.ts`），无后端请求。

公共约束：所有接口要求登录会话 + `X-Creative-Workspace-Id`，POST 还校验同源 Origin；只处理当前账号拥有的 TOS 素材（通过资源 ID 下载到临时目录，不接收外部 URL）；视频素材上限 256MB、音频素材上限 100MB、JSON 请求体上限 1MB；进程内全局并发信号量 2，超限返回 429 `tool_busy`（「同时运行的媒体处理任务过多，请稍后重试」）。

| 接口 | 能力与参数 |
| --- | --- |
| `GET /api/creative-tools/capabilities` | 返回 `ffmpeg`（`ffmpeg` 与 `ffprobe` 都在 PATH 才为 true）、`asrConfigured`、`asrModel`、`asrSource`（`stage_model` 或 `env`）、`visionConfigured`（仅 `vision`）、`scriptBreakdownConfigured`（`vision` 或 `general_text` 阶段可解析） |
| `POST /api/creative-tools/keyframes` | 选择视频素材，模式 `scene`（镜头切换检测）或 `interval`；`maxFrames` 1–24、`threshold` 0.05–0.95、`interval` 0.5–60 秒；`scene` 无切换时自动回退均匀抽帧；返回 base64 JPEG 帧 |
| `POST /api/creative-tools/reframe` | 视频转比例：`ratio` 支持 `9:16`、`16:9`、`1:1`、`3:4`、`4:3`；`fit` 支持 `pad_blur`、`crop`、`pad_black`；可选 `width`/`height`（240–1920，自动偶数钳制）；返回 `video/mp4` 并保存为新素材 |
| `POST /api/creative-tools/script-breakdown` | 拆解视频为分镜/脚本：优先 `vision` 阶段，否则回退 `general_text`；抽帧数 `maxFrames` 默认 6、范围 2–12；返回结构化拆解结果 |
| `POST /api/creative-tools/transcribe` | 语音转写与字幕（见下节） |

### 2.1 语音转写（ASR）配置与协议

统一解析顺序（`resolveCreativeASRConfig`）：

1. **优先**：已验证的业务阶段 `voice_transcribe`（在 `/admin/models → 业务阶段路由` 配置模型、端点与密钥并验证通过）；
2. **回退**：环境变量 `CREATIVE_ASR_ENDPOINT` + `CREATIVE_ASR_API_KEY` + `CREATIVE_ASR_MODEL`（模型缺省 `whisper-1`）；`capabilities.asrSource` 会标明当前来源 `stage_model` 或 `env`；
3. 两者都没有时，转写接口返回 503 `asr_not_configured`（原文：`语音转写模型尚未配置，请在「模型配置」中配置并验证「语音转写」模型`），`/capabilities` 报 `asrConfigured=false`。

调用协议（`backend/internal/mediatools/asr.go`）：

- **OpenAI 兼容转写**：multipart 上传到 `<endpoint>/v1/audio/transcriptions`，默认 `response_format=verbose_json`；返回文本、语言、时长、SRT 与分段。
- **阿里百炼/Qwen ASR**：当模型名同时包含 `qwen` 且包含 `asr`（如 `qwen3-asr-flash`、`qwen-audio-asr-realtime`）时，改为调用 chat/completions 兼容接口，把音频以 base64 data URL 放入消息；端点会规范化到 `/compatible-mode/v1/chat/completions` 形式（具体以现有 `asr.go` 实现为准）。
- 单向媒体上传上限 256MB，响应体上限 8MB，超时 2 分钟；端点必须公网 HTTPS（仅在 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 的非生产联调下允许回环地址）。转录文本与 SRT 用于工具箱字幕展示、带货原片对齐等场景。
- 同一 ASR 解析逻辑也被带货 `analyze-raw` 复用；仅配置了 `voice_transcribe` 阶段即可同时服务工具箱与带货，不必再配环境变量。

### 2.2 FFmpeg 字幕差异：本机 macOS 与生产 Docker

| 环境 | FFmpeg 与字体 | 行为 |
| --- | --- | --- |
| 本机 macOS 开发/预览 | 使用 PATH 中 `ffmpeg`/`ffprobe`；Homebrew 默认构建通常不带 libass，`subtitles` 与 `ass` 滤镜可能都不存在 | 工具箱 `capabilities.ffmpeg` 只检查二进制存在；带货成片仍可剪辑/拼接/响度/PIP，但字幕自动降级为不烧录（`BurnedSubs=false`），不会伪造已烧录。需要验证字幕时请安装带 libass 的 FFmpeg 或使用生产镜像 |
| 生产 `Dockerfile.media-worker` | Debian Bookworm + 完整 `ffmpeg`/`ffprobe`、`libass9`、`fontconfig`、`fonts-noto-cjk`（Noto Sans CJK SC / 思源黑体）；构建期校验 `ffmpeg -filters` 包含 `subtitles` 且 `fc-list :lang=zh` 含 Noto；非 root 用户 | 支持 ASS 字幕烧录、中文排版；HTTP 模式 `/healthz` 返回 `{ok,ffmpeg,libass}`；队列模式可用 `-check-runtime -require-subtitles` 自检 |
| 生产 `Dockerfile.api` | 运行镜像同样安装 `ffmpeg`、`fontconfig` 与 Noto 系列字体 | 当前工具箱与带货渲染在 API 进程内直接调用本地 FFmpeg，因此 API 镜像也具备字幕能力；若后续把媒体重活切到独立 media-worker 的 `/v1/*` 接口，需在 API 侧补齐客户端调用（`MEDIA_WORKER_API_URL` 目前仅预留在编排中） |

生产部署与 Media Worker 内部接口的完整说明见 [`deploy/README.md`](../../deploy/README.md)。

### 2.3 提示词广场

- 纯前端静态数据；分类：全部、口播带货、短剧剧本、搞笑小剧场、参考复刻、画面运镜。
- 每个模板含标题、分类、标签、摘要、提示词正文与目标路由（如 `/studio/marketing` 等）；支持复制提示词或跳转对应创作入口。修改模板只更新 `prompt-plaza-data.ts`，不涉及后端与积分。
