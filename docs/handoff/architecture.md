# 系统架构与功能入口

## 合并版关键路径

| 责任 | 首查位置 | 实际边界 |
| --- | --- | --- |
| 页面与费用确认 | `web/src/pages/creative/ad-reference-studio.tsx`、`components/creative/creative-quote-modal.tsx` | 页面持有本次上限，服务端在事务内校验，任务状态由服务端返回 |
| 创意业务装配 | `backend/cmd/creative-preview/oneclick.go`、`internal/oneclick/http.go` | 进程内装配模型、计费、素材、视觉检测、合成和队列 |
| 按镜头制作 | `replica_plan.go`、`replica_speech.go`、`executor_replica.go` | 同一报价锁定原片时间线。普通片段、口播、定帧和直通分别处理 |
| 云视频工具 | `internal/mediakit`、`internal/oneclick/media_*.go`、`internal/operations/media_video_plan.go` | 目录、参数、动作价格与真实提交分开。助手生成草稿 |
| 达人剪辑 | `internal/commerce`、`internal/creativepreview/commerce_*.go`、`web/src/pages/creative/commerce-edl.ts` | 商品、方案和时间线属于项目。对照原素材起止位置及字幕偏移 |
| 队列与恢复 | `worker.go`、`worker_quoted.go`、`recover_known.go`、`replica_recovery.go` | 生成回执与视觉判词是两类证据。跨版本清点和视觉检查点尚处实验阶段 |

表中省略的 Go 路径以前缀 `backend/` 或 `backend/internal/oneclick/` 补全，前端路径以 `web/src/` 补全。详见[执行路径](production-flow.md)。

## 总体架构

```mermaid
flowchart LR
  subgraph Browser["浏览器（简体中文、桌面优先）"]
    SPA["React 19 SPA<br/>Vite + TypeScript + AntD + Tailwind<br/>Zustand + TanStack Query"]
  end

  subgraph Go["backend/（Go 1.26）"]
    API["cmd/creative-preview<br/>internal/creativepreview 组合入口"]
    AUTH["creativestudio<br/>账号 / 组织 / 邀请码 / 权限 / 审计<br/>模型目录 / 定价 / 外部接口配置"]
    CANVAS["BeefTV 画布运行时<br/>bootstrap ProfileServer + handler"]
    TASKS["画布任务<br/>canvas_tasks / 上游取回"]
    COMMERCE["达人带货<br/>internal/commerce"]
    TOOLS["创作工具箱<br/>internal/mediatools + FFmpeg"]
    ONE["一键制作<br/>internal/oneclick 报价 / 队列 / 预算"]
    MEDIA["素材与对象<br/>internal/tosassets + 资源 API"]
    MW["cmd/media-worker<br/>队列模式 或 内部 HTTP :8090"]
  end

  subgraph Data["持久化与外部依赖"]
    MAIN[("主数据库<br/>SQLite accounts.sqlite<br/>或 PostgreSQL")]
    CANVASDB[("画布文档 SQLite<br/>canvas/open_ai_canvas.db")]
    TASKDB[("画布任务库<br/>canvas-tasks.sqlite 或 PostgreSQL")]
    TOS[("私有 TOS 对象存储")]
    MODELS["平台托管模型上游<br/>OpenAI 兼容 / Ark / 百炼等<br/>按阶段路由"]
    EXT["TikHub / JustOneAPI<br/>飞书公开文档"]
    ASSIST["agent-host<br/>Node 22+ / Node 24 镜像<br/>pi SDK Durable"]
  end

  SPA -->|"HTTPS（生产）或本机 HTTP<br/>Cookie 会话 + X-Creative-Workspace-Id"| API
  SPA --> ASSIST
  API --> AUTH
  API --> CANVAS
  API --> TASKS
  API --> COMMERCE
  API --> TOOLS
  API --> ONE
  API --> MEDIA
  API --> ASSIST
  AUTH --> MAIN
  COMMERCE --> MAIN
  ONE --> MAIN
  CANVAS --> CANVASDB
  TASKS --> TASKDB
  MEDIA --> TOS
  ONE --> TOS
  ONE -.->|队列模式可选独立进程| MW
  MW --> MAIN
  MW --> TASKDB
  MW --> TOS
  API --> MODELS
  TOOLS --> MODELS
  COMMERCE --> MODELS
  COMMERCE --> EXT
  ONE --> MODELS
```

> 图中 `-.-` 表示可选独立进程。当前 `deploy/docker-compose.prod.yml` 与 `deploy/Dockerfile.api` 将 `api` 构建为 `cmd/creative-preview`（打包 Vite 构建产物与 `agent-host`，使用 PostgreSQL、TOS 私有配置文件与 `/api/health/ready` 健康检查），并将 `media-worker` 以 HTTP 模式运行；运营后台、双轨账号、企业入驻、推广员、积分流水、带货与工具箱等路由只由 `cmd/creative-preview` 组装，生产对接与现状说明见 [operations.md](operations.md) 与 [`deploy/README.md`](../../deploy/README.md)。

### 运行时事实与边界

- **组合入口（SaaS 路径）**：`backend/cmd/creative-preview` 是当前仓库唯一引用 `internal/creativepreview` 的包；它组合了双轨账号、企业入驻申请、平台角色与推广员工作台、积分流水、运营后台、画布运行时、画布任务、素材 API、一键制作、达人带货、创作工具箱、创意历史与内置助手桥接。
- **与主仓官方本地应用是不同组合路径**：`backend/cmd/desktop`（Wails 本地单用户工作区，经 `bootstrap.Open` 启动）、`backend/cmd/server`（通用 BeefTV 服务端，`bootstrap.ProfileServer` / `ProfileWeb`；仍可独立构建部署）和 `backend/cmd/beeftv`（连接运行中本地工作区的 CLI/MCP）都不组合 `internal/creativepreview`，不挂载 `/admin/*`、`/api/admin/*`、`/api/commerce/*`、`/api/creative-tools/*`。它们的身份模型（无多租户账号/邀请码）、数据目录与模型配置方式与 `creative-preview` 不同，不能把一方的部署当作另一方已上线。以上只说明本地源码组合关系；阶段五（时间线、模型协议、长视频、运营待核对）与阶段六（移动 H5、企业入驻、推广员、积分流水、脚本方案、任务提醒）已于 2026-12-19 部署到目标环境，并合并发布 `20261219-hit-edit-merge`（见 [validation.md](validation.md) 1.3/1.6/1.7）；目标环境实际版本仍以线上运行检查为准。
- **主数据库范围**：`creative-preview` 的 `-database-url`（`postgres://...`）会让**账号/组织/邀请码/审计/积分账本/模型与定价/外部配置、一键任务与预算、带货项目与商品缓存、TOS 元数据与旧归档映射、画布任务**共用同一个 PostgreSQL 库；但没有 `-database-url` 时这些数据分散在 `accounts.sqlite`、`media-import.sqlite`（仅启用 TOS 旧归档时）、`canvas-tasks.sqlite`。
- **画布文档库**：BeefTV 画布运行时仍以 `bootstrap.Open(ProfileServer, DataDir=<root>/canvas)` 启动，默认使用本地 SQLite `<root>/canvas/open_ai_canvas.db`，即使传入 `-database-url` 也不会自动把画布文档库切到 PostgreSQL（详见 [migration.md](migration.md)）。
- **素材与模型凭据**：媒体对象在私有 TOS，按用户隔离对象键；模型渠道密钥、阶段模型密钥、TikHub/JustOneAPI Token 使用 `<root>/model-keys/.settings-key`（AES-GCM）加密后落库，明文只在服务端处理请求时短暂解密。
- **独立媒体进程**：`cmd/media-worker` 支持两种互斥模式：队列模式消费一键制作持久队列（不开放 HTTP）；HTTP 模式（`MEDIA_WORKER_MODE=http` 或 `-media-http`）中 `/healthz` 为公开健康检查（无需 Bearer），`/v1/*` 内部媒体接口（`/v1/probe`、`/v1/keyframes`、`/v1/reframe`、`/v1/transcribe`）需要 Bearer Token 保护（`backend/cmd/media-worker/media_http.go`）。当前 `creative-preview` 的工具箱与带货渲染在 API 进程内直接调用 `internal/mediatools`（本地 `ffmpeg/ffprobe`），Go 代码尚未消费 `MEDIA_WORKER_API_URL`（编排中已预留该变量）。

## 技术栈与目录职责

| 单元 | 技术栈 | 入口 | 职责 |
| --- | --- | --- | --- |
| `web/` | Vite、React 19、TypeScript、React Router、Ant Design、Tailwind、Zustand、TanStack Query；Bun 管理依赖 | `web/src/application.tsx`、`web/src/router.tsx` | 工作区 UI、画布、带货/工具箱/运营控制台；业务请求统一走 `services/api/request.ts` 的 `http` |
| `backend/` | Go 1.26、Gin（BeefTV 运行时）、GORM、SQLite、PostgreSQL | `cmd/creative-preview`、`cmd/media-worker`、`cmd/server`、`cmd/desktop` | 多租户账号与运营 API、画布与任务、素材、一键制作、带货、工具箱、媒体 Worker |
| `agent-host/` | Node.js、pi SDK（Durable SQLite） | `agent-host/server.mjs` | 内置创作助手会话宿主，经本地端口与 Go `/api/assistant/*` 协作 |
| `deploy/` | Docker、Caddy 2、PostgreSQL 16、Debian Bookworm FFmpeg | `deploy/docker-compose.prod.yml`、`Dockerfile.*` | 生产 HTTPS 入口、数据库、媒体 Worker 与可选开源侧车 |
| `docs/` | Markdown / MDX | `docs/index.md`、`docs/content/docs/` | 公开文档；交接包在 `docs/handoff/` |

后端分层与依赖方向（本仓库工程约定）：

- 调用链保持单向：`HTTP -> handler -> localapp/domain port -> domain/app implementation -> repository/model`；模型上游经 `generation` / `provider` / `protocol` / `outbound` 发出。
- `internal/creativepreview` 是 HTTP 组合与授权边界；领域能力分别在 `internal/creativestudio`（账号/运营/模型/定价）、`internal/commerce`（带货）、`internal/oneclick`（一键任务/预算/队列）、`internal/mediatools`（FFmpeg/ASR/剪辑）、`internal/tosassets`（TOS 对象）、`internal/creativehistory`（只读历史）等包中。
- `internal/handler/` 只处理入参、上下文、端口调用与统一响应；`internal/repository/` 专注 GORM 查询；`internal/model/` 不调用外部服务；`internal/modelregistry` / `oneclick` / 协议插件通过阶段配置解析模型与上游。
- 前端：`pages/` 只做流程编排，页面私有组件留在页面目录；`services/api/` 不依赖 JSX/路由；`stores/` 不放媒体大对象；`lib/` 放纯函数与算法。业务 JSON 请求统一走 `http`，禁止在页面内直接 `axios.create` 或解析 `msg` 判断错误。
- 密钥与模型凭据只在服务端；浏览器端不再配置上游渠道。

## 功能入口

### 前端路由（`web/src/router.tsx`）

| 路由 | 页面/能力 |
| --- | --- |
| `/`（未登录） | 内置登录/注册页（服务端 HTML，展示注册模式与邀请码/企业字段、企业入驻申请标签、登录方式诚实占位）；已登录且挂载前端时跳转 `/canvas` |
| `/canvas`、`/canvas/:id` | BeefTV 画布工作区；`/projects`、`/project` 等画布入口保留 |
| `/studio/oneclick` | 重定向到 `/studio/marketing` |
| `/studio/marketing` | 产品口播广告（首帧自动合成或复用已有首帧，上传商品/人物素材） |
| `/studio/drama` | 短剧创作（剧本初稿/审稿/修订、角色服化道、分镜并发、拼接） |
| `/studio/skit` | 搞笑带货小剧场（15 秒钩子广告、脚本生成/编辑、商品图最多 4 张） |
| `/studio/reference` | 参考广告创作（reference 新片模式：1–5 个参考视频 + 最多 4 张人物/商品参考；edit 原片编辑模式：1 个 4–180 秒原视频 + 明确编辑指令，参考图片最多 4 张、参考音频最多 4 段且合计 ≤15 秒，均可选；支持非整秒，按帧回贴，支持全长遮罩与校正视频，逐段视觉抽查） |
| `/studio/tools` | 创作工具箱：视频抽帧、横转竖改比例、字幕与剧本拆解、爆款提示词广场 |
| `/studio/commerce`、`/studio/commerce/:projectId` | 达人带货四阶段工作台（项目列表/详情）；移动端仅展示阶段 1–3，阶段 4 隐藏并提示电脑端打开 |
| `/tasks` | 任务中心（一键任务、画布任务与只读历史） |
| `/library` | 素材库；`/archive` 旧作品；`/assets` 通用资产页 |
| `/credits` | 当前账号自己的积分流水与余额（分页） |
| `/promoter` | 推广员工作台（仅 `role=promoter` 可访问；我的推广商品、关联项目/视频数、待接入线索/成交占位） |
| `/admin`、`/admin/*` | 独立运营控制台（`/admin` 重定向到 `/admin/analytics`）；`/operations` 重定向 `/admin` |
| `/admin/analytics` | 数据分析（今日/7 天/30 天、KPI、趋势、失败原因、场景/模型、Top 消费者、CSV 导出） |
| `/admin/users` | 用户管理（查询/筛选、新建、详情、积分、重置密码、踢下线、禁用/启用、调整平台角色） |
| `/admin/orgs` | 企业与邀请码（注册策略、公司企业列表、成员、积分、邀请码、企业入驻申请审核） |
| `/admin/pricing` | 定价管理（20 个业务场景、积分/成本/计费单位/毛利率预警） |
| `/admin/promotions` | 推广归属分配（按推广员/关键词筛选、分配/删除推广商品） |
| `/admin/tasks` | 任务监控（三来源、汇总、待核对处理台、恢复/取消退积分/重试、诊断抽屉） |
| `/admin/models` | 模型配置（上游渠道池、平台模型池、业务阶段路由、外部数据接口） |
| `/admin/audits` | 审计日志（动作、操作者、目标、详情、分页） |

`creative-preview` 模式下工作区侧栏为：画布；一键创作（带货项目、产品口播广告、短剧创作、搞笑带货小剧场、参考广告创作、创作工具箱）；资产与管理（素材库、任务中心、积分流水、管理员可见的运营后台）；推广员账号额外显示「推广工作台 → 我的推广商品」。移动端 `≤767px` 使用底部五栏导航替代旧顶栏；普通/推广员/管理员页面入口由服务端 `canvas_ui.go` 白名单与角色校验控制。旧作品归档不在侧栏展示，仍可通过 `/archive` 访问。详细页面操作见 [admin-and-accounts.md](admin-and-accounts.md) 与 [commerce-and-toolbox.md](commerce-and-toolbox.md)。

### 后端挂载的主要接口前缀（`backend/internal/creativepreview/server.go`）

| 前缀/路径 | 模块 |
| --- | --- |
| `/api/auth/config`、`/api/auth/register`、`/api/auth/enterprise-applications`、`/creative-auth/*` | 公开注册策略/登录方式占位、注册、企业入驻申请提交、登录/登出/当前用户/改密等 |
| `/api/credits/ledger` | 当前登录账号自己的积分流水（分页，无目标账号参数） |
| `/api/promoter/assignments`、`/api/promoter/stats` | 推广员自己的推广商品与统计数据（仅 `role=promoter`，身份仅从会话取） |
| `/api/admin/*` | 用户/角色、企业、企业入驻审核、邀请码、注册设置、定价、推广归属分配、任务干预、分析、审计、模型中心 |
| `/api/workspace/bootstrap`、`/api/web/model-config`、`/api/workspace/logout` | 工作区引导、托管模型只读配置、退出 |
| `/api/tasks`、`/api/tasks/:id/*` | 画布任务创建/查询/日志/文本事件 SSE/取消/重试/取回 |
| `/api/timeline/renders`、`/api/timeline/archives` | 画布时间线成片导出与原始素材包归档任务（复用 `/api/tasks*` 查询/取消/重试） |
| `/api/resources/*`、`/file`、`/thumbnail` | 素材上传/列表/读取/缩略图（TOS） |
| `/api/creative-tools/*` | 创作工具箱（`capabilities`、`keyframes`、`reframe`、`transcribe`、`script-breakdown`） |
| `/api/commerce/*`、`/s/commerce/:token`、`/commerce-share.js\|css` | 带货项目 CRUD 与阶段动作（`/projects` 及 `parse-goods`、`fetch-feishu`、`generate-plan`、`select-version`、`suggest-hooks`、`generate-slot`、`sync-slots`、`analyze-raw`、`render`、`storyboard`、`edl`、`share`）、公开只读分享 API `/api/commerce/share/:token`、独立只读分享页与内嵌静态资源 |
| `/api/oneclick/jobs*` | 一键制作能力、报价、确认、任务详情/历史、取回、隐藏/恢复（需 `-oneclick` 且 TOS 就绪） |
| `/api/operations/metrics`、`/api/creative-operations/*` | 管理员运维指标与运营只读数据 |
| `/api/creative-history/*`、`/api/oneclick/*`（旧 HTML 页面） | 只读历史摘要/详情与历史页面入口 |
| `/api/assets/lookup`、`/api/assets/batch`、`/api/assets/:id`、`/api/ops/canvas.task.bind` | 画布资源回填（含批量）与任务绑定 |
| `/api/ai/custom*` | 默认返回 403 `managed_models_only`；不再接受浏览器自定义渠道中继 |
| `/api/ops/canvas.*`、`/api/canvas-folders*`、`/api/canvas-projects*`、`/api/assistant/*` | 经服务端授权后转交 BeefTV 画布运行时；付费生成/本地脚本类助手操作受预览护栏拒绝 |

### 时间线视频上传、最近可用位置与异步上下文（本轮本地源码改动）

- **空白处上传视频**：`CanvasTimelineTrackArea`（`web/src/components/canvas/canvas-timeline-tracks.tsx`）在视频轨空白区域按下/抬起时记录 `trackId` 与点击时刻，并在该位置渲染原生 `<button>`（带 `data-timeline-video-upload-trigger`、`data-timeline-video-upload-at-ms`、明确 `aria-label`，出现后自动聚焦）。`useTimelineTrackVideoUpload`（`web/src/components/canvas/use-timeline-track-video-upload.tsx`）负责文件选择与上传；锁定/缺失的视频轨与非视频文件不会写入项目，取消文件选择不产生片段，上传失败只报错、不伪造成功。
- **落位与最近可用位置**：`insertTargetedVideoMedia`（`web/src/lib/timeline/timeline-media-insertion.ts`）固定在点击时记录的目标视频轨与时刻插入；片段时长取素材 `durationMs`，缺失时默认 4 秒。同轨区间冲突时调用 `findNearestAvailablePlacement`（`web/src/lib/timeline/timeline-placement.ts`）在首段之前、片段间隙与末段之后寻找距目标最近的可用空位；无可用空位时追加到该轨末尾，不移动或覆盖已有片段。画布节点/上传素材默认入轨落点（`web/src/components/canvas/use-timeline-media-insertion.ts`）也复用该函数。
- **异步上下文防串写**：上传完成前可能关闭弹窗、切换画布/项目/节点或重新选择目标；`useTimelineTrackVideoUpload` 以会话计数、挂载状态、弹窗打开状态、`projectId`、`nodeId` 判定上下文，过期结果直接丢弃、不提交草稿。弹窗打开/关闭时的草稿初始化与清理在 `web/src/components/canvas/use-timeline-dialog-hydration.ts`，片段属性与输出编辑在 `web/src/components/canvas/use-timeline-clip-editing.ts`。
- **跨请求身份上下文**：`web/src/services/api/request.ts` 在标签页内存保存工作区绑定（`configureCreativeWorkspaceBinding` / `creativeWorkspaceHeaders`），不写 Cookie 或持久存储；`web/src/services/canvas-external-writes.ts` 的画布事件 SSE 仅在请求目标为同源 `/api/` 时附带该绑定，跨源地址直接中止，401/403/409 均按断连处理。后端 `backend/internal/handler/canvas_events_sse.go` 对不存在的画布返回 404。画布视频任务提交上游后以 `context.WithoutCancel` 持久化 `external_task_id` 与 `upstream_stage`（`backend/internal/creativepreview/canvas_tasks_media.go`），避免请求取消丢失已生成的上游任务号。

### 直连媒体与 Agent 资源校验（本轮本地源码改动）

- 时间线 v2 片段支持 `directMedia`（`kind`、`storageKey` 必填；schema 在 `backend/internal/operations/canvas_timeline.go` 的 `timelineProjectSchema`）。`storageKey` 必须规范化为 `resource:<resourceId>`，资源须属于当前用户且已就绪；`assetId` 必须关联当前工作区自有素材（`backend/internal/timelinesources/resolve.go`）。
- **严格路径（内置助手 / 外部 Agent）**：`canvas.timeline.update`（`backend/internal/operations/canvas_timeline.go`）与外部 Agent 专用的 `canvas.timeline.deliver`（`backend/internal/operations/canvas_deliver.go`，`ExternalOnly` 注册）以 `RequireCanvasDocumentMembership=true`、`RequireAssetLink=true` 解析：资源须出现在画布节点或已保存时间线中，且已关联素材库。
- **已保存直连媒体上传片段**：直连媒体不落画布节点，片段常带合成 `nodeId`（如 `timeline-media-*`）。当 `nodeId` 不在画布节点中但片段是已保存的 `directMedia` 资源引用时，解析不再以 `node_not_in_canvas` 拒绝，仍执行资源归属、就绪状态与素材关联校验（`backend/internal/timelinesources/resolve.go`；用例见 `backend/internal/operations/canvas_deliver_test.go`、`canvas_timeline_test.go`、`backend/internal/timelinesources/resolve_test.go`）。
- **渲染/本地任务路径**：`canvas.timeline.render_adhoc`（`backend/internal/operations/canvas_render.go`）与任务时间线解析（`backend/internal/task/timeline_sources.go`）使用 `RequireCanvasDocumentMembership=false`、`RequireAssetLink=false`，允许尚未进入画布文档的已归属直连媒体，但仍校验资源归属、类型匹配与规范化 `resource:` 引用。

### 模型协议：显式 sub2api 与回退规则（本轮本地源码改动）

- **显式声明**：仅 `video_generate`/`video_edit` 阶段可保存 `videoProtocol`，当前唯一合法值为 `sub2api`（`backend/internal/creativestudio/model_stages.go` 的 `validVideoProtocolForStage` 与 `backend/internal/protocol/sub2api_video.go`）；其他阶段或其他字符串拒绝。CLI 经 `backend/cmd/creative-stage-model/main.go` 的 `-video-protocol` 传入；运营 API 经 `/api/admin/models-center/*` 的 `videoProtocol` 字段读写，未声明时读取返回 `null`（`backend/internal/creativepreview/admin_models_api.go`）。
- **保存时沿用/清除回退**：请求省略 `videoProtocol` 时，仅当「同阶段、同模型 ID、同规范化端点」的同一绑定才沿用旧声明；切换模型或端点且未显式声明时协议重置为空（回退到非 sub2api 的旧行为）；显式 `""` 立即清除声明。`TaskTypeConstraints` 采用同样的同绑定沿用规则。`BindCatalogModelToStage` 也仅在绑定同一目录模型且端点等价时保留协议（`backend/internal/creativestudio/model_catalog_models.go`）。
- **端点规范化与目录回退**：仅当声明为 sub2api 时，裸站点根（空路径或 `/`）规范化为 `/api/v3`，自定义反向代理路径保持不变；模型目录探测对 `/api/v3` 基址优先请求 `/v1/models`，同源 `/api/v3/models` 作为 404 回退（`backend/internal/creativestudio/model_stages.go` 的 `promoteSub2APIEndpoint` / `fetchModelCatalog`）。
- **请求参数边界**：`ApplySub2APIVideoOptions` 仅写协议自有字段：`edit` 模式要求且仅允许 1 段原视频并固定 `duration=-1`、`ratio=adaptive`、`resolution=720p`；带视频/音频参考时时长 4–30 秒整数或 -1，纯图片 5–30 秒整数或 -1，纯图片参考最多 10 张；比例仅 16:9、9:16、1:1、4:3、3:4、21:9（或 adaptive），分辨率仅 720p、1080p、1k、2k、4k；`generate_audio=false` 被拒绝。非 sub2api 绑定保持原有逻辑不变（`backend/internal/oneclick/sub2api_video.go`、`backend/internal/oneclick/seedance.go`、`backend/internal/creativepreview/canvas_tasks_media.go`）。
- **阶段回退（兼容旧任务）**：画布视频编辑类操作（`video_edit`、`inpaint`、`replace_element`、`style_transfer`）优先解析 `video_edit` 阶段，仅当该阶段已解析且显式声明为 `sub2api` 时上传走 `video_edit`，否则回落使用 `video_generate`；请求体中的 `_videoStage` 不被信任。提交成功后记录实际 `upstream_stage`，恢复/取回按该字段选阶段；历史记录无 `upstream_stage` 时按 `video_generate` 兼容（`backend/internal/creativepreview/canvas_tasks_media.go`、`backend/internal/creativepreview/canvas_model_routing.go`）。
- **显式文本模型选择**：画布请求指定目录模型时，按已发布且已验证的目录项解析唯一服务端渠道；不存在、歧义或渠道未验证时返回明确错误，不静默改用其他模型；仅在未指定模型时才按 `canvasTextStageOrder` / `canvasTextFallback` 依次尝试已验证阶段（`backend/internal/creativepreview/canvas_model_routing.go`、`backend/internal/creativestudio/model_catalog_runtime.go`）。

### WebMCP 限定

- 当前仓库源码没有 WebMCP 路由、服务端宿主或前端入口；WebMCP 仅作为隔离验收环境中的工具/浏览器自动化（2026-12-19 使用 Pi CLI + Chrome DevTools MCP 实验性 WebMCP 工具在独立 headless Chrome 中完成生产登录、路由、时间线导出/归档/持久化与带货编辑/分享/撤销验收，见 [validation.md](validation.md) 1.7），不代表产品入口或普通用户浏览器已支持。
- 历史旧画布交接与上述验证均未确认实际解码播放帧、连续播放或音画同步，也不覆盖真实付费模型与移动端真机；不能将隔离 WebMCP 结果外推到未覆盖链路。
- WebMCP 不是本项目的产品入口、对外接口或已上线能力。面向自动化与内置助手的现有路径是本地 `cmd/beeftv`（CLI/MCP）、`backend/internal/operations/` 操作注册与 `/api/assistant/*`；新增能力须同步操作描述符与内置技能。

## 安全架构摘要

1. **身份、租户与请求边界**
   - 会话为服务端签发的不透明 `creative_session` Cookie（HttpOnly、SameSite=Strict；HTTPS 下 Secure；12 小时 TTL）；账号禁用/改密/踢下线/企业停用会吊销对应会话。
   - 入口校验 `Host` 等于配置的公网主机；业务请求要求会话与 `X-Creative-Workspace-Id == 当前账号 ID` 一致（不一致返回 409 `workspace_session_changed`），并拒绝带桌面端/Agent 请求头（`X-Beeftv-*`、`X-Desktop-Token`、`Authorization` 等）；写请求校验 `Origin`，拒绝 `Sec-Fetch-Site: cross-site`；响应设置 `X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`、`Cross-Origin-Resource-Policy: same-origin`，默认 `Cache-Control: no-store`。
   - 前端挂载由 `-canvas-dist` 指定；未认证访问页面被重定向到 `/`，非管理员访问 `/admin*`、`/operations` 返回 403，非推广员访问 `/promoter` 返回 403。HTML 使用 CSP（nonce + strict-dynamic，`connect-src 'self'`）。服务端按账号归属校验所有资源、项目、任务、历史与带货读写，管理员校验在 service 层通过 `requireAdmin` 二次确认，不能依赖前端隐藏按钮；时间线 `directMedia` 的归属、素材关联与 Agent 资源校验见上文对应小节。
   - 公开注册接口按 IP 滑动窗口限流（30 次/10 分钟，最多 4096 个条目）；登录失败有独立限流。转发头仅在直连对端为回环或私网代理时受信。

2. **模型与密钥零前端分发**
   - 上游渠道、平台模型、阶段路由仅管理员在 `/admin/models` 与 `/api/admin/models-center/*` 配置；渠道/阶段 API Key 使用工作区 `.settings-key` 做 AES-GCM 加密后保存，接口只返回掩码预览（`keyPreview` / `hasKey`），不返回明文。
   - 前台 `/api/web/model-config` 只返回单个虚拟托管渠道 `creative-managed`（`baseUrl`、`apiKey`、`secretKey` 均为空字符串，`hasApiKey: true`）以及已验证阶段对应的逻辑模型摘要；`/api/workspace/bootstrap` 返回的 `capabilities` 为 `localAssets=false`、`providerCalls=false`，`features` 中 `shortDramaEnabled`、`taskCenterEnabled`、`customChannelsEnabled`、`frontendModelsEnabled`、`pluginCenterEnabled`、`systemPluginsVisibleToUsers`、`timelineTranscriptionEnabled`、`cloudMediaEnabled` 均为 `false`（`backend/internal/creativepreview/workspace.go`），工作区只读选择模型。
   - **前后台双重锁死**：所有对 `/api/web/model-config` 的写请求，以及所有 `/api/ai/custom*` 请求，均返回 403 `managed_models_only`（提示“模型渠道由平台运营统一配置，前台仅支持选择已上架模型”）；管理员修改模型只能走 `/api/admin/models-center/*`。
   - 存储的渠道密文必须与 `<root>/model-keys/.settings-key` 成对备份；缺失或错误密钥时解密失败，不会自动生成替代密钥去覆盖已有数据（全新目录第一次加密写入时才会生成新密钥）。

3. **SSRF 与外联约束**
   - 模型渠道/阶段端点、TikHub/JustOneAPI 端点和飞书文档请求默认强制公网 HTTPS、拒绝私网/回环/链路本地/IP 字面量以及 URL userinfo、查询串、片段与路径穿越；模型验证在连接时再次检查 DNS 解析结果。
   - 本机联调可显式设置 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 放行 `http://127.0.0.1|localhost|[::1]` 模型网关；`-prod` 模式会**拒绝**该变量与 `CANVAS_STRICT_FAKE_IP_DOH=1`，并要求非回环 HTTPS `-origin`。
   - BeefTV 主服务部署默认 `CANVAS_ALLOW_PRIVATE_UPSTREAMS=false`；如需访问特定私网上游，只能通过 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 精确放行。
   - 媒体与素材：后端仅用账号归属的资源 ID 从 TOS 下载到临时目录后交给 FFmpeg/模型，不接受浏览器传入任意 URL；给模型引用的资源使用后端签发的短时签名链接（普通读取 15 分钟，模型引用 12 小时）。

4. **写路径与审计**
   - 强校验写路径（生成、激活、审批、删除、上传、配额、账务、密钥操作）不使用默认用户/权限/额度兜底；所有管理员操作（创建/禁用/重置密码/踢下线/调积分、企业/成员/邀请码、注册设置、场景定价、模型渠道/目录/阶段/外部配置、任务干预/取消/重试/恢复、平台角色调整、企业入驻审核、推广归属分配）写入 `creative_audits`，并记录操作者与目标。账本变动使用幂等 `operationId` 防止重复加扣。
