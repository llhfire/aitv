# 改造记录与阶段边界

已提交基线为 `main` 分支 `4cfbdea8` 及之前提交，已推送到远端 `<REPO_URL>`（或使用本地 `git remote` 核对）。交接时本地工作区另有本轮未提交改动（见阶段五），尚未提交或推送。其中时间线空白上传与助手 `directMedia` 等本轮新入口仅在本地源码，尚未部署；此前一部分改动（Sub2API 视频协议、画布角色修复、模型绑定与生产 HTTPS 入口）已在目标服务器部署，并有配置启用及真实口播/短剧运行成功记录，目标环境实际版本仍须核对。本文按阶段概述功能演进与**当时/当前的真实能力边界**；不是逐行作者归属表，也不替代源码、测试与运行记录。较早阶段的条目可能已被后续实现扩展或替换，发生冲突时以当前代码与 [validation.md](validation.md) 的证据为准。

## 前置基础（`7a626db` 之前）

- 以 BeefTV 作为工作区与画布基础，保留本地优先的 SQLite/本地文件模型、画布节点与渲染交互、图片/视频/文本生成、模型渠道协议插件、内置助手宿主（`agent-host/`）与桌面/服务端入口。
- 早期在隔离副本中完成旧 MarketStudio 与旧 BeefTV 作品、画布、素材和只读历史任务的导入演练；旧数据迁移是一次性快照演练，不是持续增量同步，详见 [migration.md](migration.md)。
- 创意工作台首版在 `cmd/creative-preview` 中组合受限多租户预览；初始阶段只允许本机回环访问，后续才增加 `-prod`、PostgreSQL 模式与更大范围的 SaaS 能力。

## 阶段一：创意工作台后端与前端（`7a626db` + `08bbf53`）

| 提交 | 内容 |
| --- | --- |
| `7a626db` feat(backend): 创意工作台后端 | 新增受限预览入口 `cmd/creative-preview`；账号/会话/角色/运营初始化、积分账本与审计；一键制作任务/阶段/报价/预算预留与队列；TOS 素材上传、签名读取、归档与旧历史只读接口；BeefTV 画布运行时与多租户授权/画布任务交接；独立 `cmd/media-worker` 队列模式。 |
| `08bbf53` feat(web): 创意工作台前端 | 新增一键创作（产品口播、短剧、搞笑带货小剧场、参考广告）、任务中心、素材库、旧作品与创作工具箱页面；完善画布工作区与侧栏导航，将运营入口纳入工作区壳。 |

**能力边界与已知限制**

- 受限预览入口默认只监听本机；部分付费生成助手操作在预览护栏中被禁用，仅开放对话策划与画布编排（该护栏列表在当前代码仍存在）。
- 历史真实验证中，参考原片编辑（`edit`）遇到上游 `chat_stream_incomplete`；这是上游/协议链路限制，不能据此宣称编辑链路已稳定。口型同步仅完成协议注册与任务接线，需要运营配置有效凭证并通过阶段验证，不能默认已可用。
- 一键制作阶段结算依赖管理员在后台逐阶段配置并验证模型与价格；语音等供应商能力需实际配置验收。预算确认会在确认时扣减任务所有者的个人账号积分并预留，不等同于企业共享池自动扣费。
- FFmpeg 成片/字幕依赖运行环境；本机 macOS 若缺少 `libass` 等滤镜会降级为不烧录字幕，真实成片验收必须在目标生产镜像完成。

## 阶段二：生产部署编排与公开文档同步（`bc3e179`）

- 新增 `deploy/Caddyfile.prod`、`Dockerfile.api`、`Dockerfile.media-worker`、`docker-compose.prod.yml`、`docker-compose.postgres.yml`、`docker-compose.tools.yml` 以及早期 `deploy/creative-saas/` 模板；提供 Caddy HTTPS 入口、PostgreSQL 16、独立 Media Worker 与可选开源侧车说明。
- 同步更新 `docs/content/docs/` 中数据库、HTTP API、任务稳定性、功能概览等公开文档与交接目录初始版本。
- **真实状态说明**：`deploy/Dockerfile.api` 与 `deploy/docker-compose.prod.yml` 构建/启动的是 `cmd/server`，不是组合了运营后台、带货与工具箱的 `cmd/creative-preview`；`media-worker` 在编排中以 HTTP 模式运行，但当前 Go API 尚未调用 `MEDIA_WORKER_API_URL`。因此现有 Compose 模板提供了基础设施与安全基线，不等于已把全部创意 SaaS 路由部署上线（详见 [`deploy/README.md`](../../deploy/README.md) 与 [operations.md](operations.md)）。

## 阶段三：达人带货工作台后端与前端（`b8b240cf` + `4f33b6e8`）

| 提交 | 内容 |
| --- | --- |
| `b8b240cf` feat(backend): 达人带货工作台后端 | 新增 `internal/commerce` 与 `/api/commerce/*`：带货项目 CRUD、抖音选品解析（TikHub/JustOneAPI 两步链路、24 小时商品缓存、202/301 容错）、飞书公开文档抓取与权限/超时降级、脚本与分镜生成、镜头位生成（复用画布任务）、原始视频分析（FFmpeg 静音检测 VAD + ASR + 可选 LLM 对齐）、EDL 剪辑与一键成片渲染（多画幅、倍速、画中画、钩子替换、ASS 字幕、TOS 输出）；外部接口 Token 加密配置。 |
| `4f33b6e8` feat(web): 达人带货工作台前端 | 新增 `/studio/commerce` 项目列表与四阶段工作台（选品与建档、脚本与拍摄指引、镜头编排与 AI 钩子、口播上传与一键成片），接入 `/api/commerce/*` 与画布任务状态展示。 |

**能力边界与已知限制**

- 抖音解析依赖外部 Token；未配置时接口返回明确错误，不做静默假数据。两步链路中 JustOneAPI 的 202 仅保留挂车摘要并标注提示，301 重试一次，其他错误按失败返回；这不是对抖音全部商品类型的完整覆盖保证。
- 飞书导入只允许公开可读文档；遇到登录/权限墙返回 422 `feishu_auth_required`，需用户改为公开访问或直接粘贴正文/Markdown/文本；超时返回 504，其他抓取错误 502。
- 口播分析受 FFmpeg/ASR/模型配置影响；无有效 ASR 配置时按能力返回未配置错误；全局并发信号量为 2，超限返回 429 `tool_busy`。
- 成片渲染最多 5 个钩子候选、单条候选必须已成功产出资源；画幅与倍速有限制；字幕烧录依赖 FFmpeg `subtitles`/`ass` 能力，缺少时降级为 `BurnedSubs=false` 而非伪报成功。
- 带货任务在当前实现中不自动扣减积分；企业管理与定价字段属于运营配置与统计口径，不能据此假定带货流程已接入企业池计费。

## 阶段四：运营管理后台后端与前端（`bd5ebf29` + `4cfbdea8`）

| 提交 | 内容 |
| --- | --- |
| `bd5ebf29` feat(admin): 运营管理后台后端 | 新增个人/企业双轨账号、企业席位与成员角色、邀请码与注册模式（默认 `invite_only`，可切换 `open` / `admin_only`）、积分账本幂等操作、模型渠道池/平台模型池/15 个业务阶段路由与验证、20 个场景定价与毛利、外部数据接口配置、管理员用户/企业/任务/分析/审计 API；前台模型配置与自定义渠道接口锁死为只读托管模型。 |
| `4cfbdea8` feat(web): 运营管理后台前端 | 新增 `/admin/analytics|users|orgs|pricing|tasks|models|audits` 七个独立运营页面与导航；前台工作区收敛为只选平台模型、不配置上游渠道。 |

**能力边界与已知限制**

- 首个管理员没有公开 HTTP/CLI 入口，只能在空库时通过内部 `BootstrapAdmin` 一次性初始化，或从离线账号库/PostgreSQL 备份恢复（见 [README.md](README.md)）。
- 企业共享积分池、成员月配额、折扣与并发字段已是管理/统计模型；当前一键制作预算扣减仍作用于任务所有者的个人账号积分，画布/带货/工具箱任务也没有自动积分扣减。不要将这些字段理解为已全面强制执行的企业计费。
- 前台 `/api/web/model-config` 与 `/api/ai/custom*`（包括 GET）返回 403 `managed_models_only`；模型渠道只能在 `/admin/models` 配置。历史 `model_admin.go` 中的 `/admin/models?legacy=1` HTML 页面仍保留可用。
- 模型阶段验证必须在目标网络实际调用上游完成；仅保存渠道/阶段配置不等于已验证。定价默认值只是初始配置，上线前须结合供应商成本与运营策略复核，不能以零积分或默认值直接服务生产。
- 后台任务干预能力受状态约束：管理员 `recover` 仅适用于有外部任务 ID 的失败 `canvas_video` 任务，查询原上游结果且不重复提交；一键任务不支持管理员 `recover`，取消时若预算明细存在 `inflight` 行会返回 409 `budget_inflight` 阻止不一致退款。任务重试可能重新触发上游费用，操作前须核对任务与账本。

## 阶段五：本轮本地工作区改动（未提交，基于 `4cfbdea8` 的本地源码，交接时点）

> 以下均为交接时本地工作区已存在但尚未提交/推送的源码改动；行为描述来自当前代码与对应测试用例路径。时间线空白上传、异步上下文与 `directMedia` 等本轮新入口尚未部署；涉及 Sub2API 视频协议、画布角色、模型绑定与 HTTPS 入口的部分此前已在目标服务器部署，本地阶段五仍包含后续改动，目标环境实际版本须核对，不能据此宣称本地工作区已整体部署或已完成线上验收。

| 范围 | 本地源码改动与路径 |
| --- | --- |
| 时间线空白处上传视频 | `web/src/components/canvas/canvas-timeline-tracks.tsx` 记录视频轨空白点击的轨道与时刻并渲染可聚焦原生上传按钮；`web/src/components/canvas/use-timeline-track-video-upload.tsx` 处理选文件、上传与结果回写；`web/src/components/canvas/canvas-timeline-dialog.tsx` 接入控制器与隐藏文件输入。锁定/缺失轨道与非视频文件不写入项目，上传失败只报错、不伪造成功。 |
| 最近可用位置 | `web/src/lib/timeline/timeline-media-insertion.ts` 的 `insertTargetedVideoMedia` 按点击轨道/时刻落位，冲突时调用 `web/src/lib/timeline/timeline-placement.ts` 的 `findNearestAvailablePlacement` 在首段前、间隙、末段后寻找最近可用空位，无空位则追加到轨尾，不覆盖已有片段；画布节点/上传素材默认入轨同样复用该函数（`web/src/components/canvas/use-timeline-media-insertion.ts`）。 |
| 异步上下文 | 上传用会话计数、挂载状态、弹窗开关、`projectId`、`nodeId` 判定上下文，关闭弹窗/切换画布或节点后丢弃过期上传结果（`web/src/components/canvas/use-timeline-track-video-upload.tsx`）；时间线弹窗初始化与清理拆至 `web/src/components/canvas/use-timeline-dialog-hydration.ts`，编辑逻辑拆至 `web/src/components/canvas/use-timeline-clip-editing.ts`。`web/src/services/api/request.ts` 标签页内存工作区绑定 + `web/src/services/canvas-external-writes.ts` 同源 `/api/` SSE 携带身份、跨源中止、401/403/409 断连（用例 `web/test/canvas-external-writes.test.ts`）；后端画布事件流对不存在画布返回 404（`backend/internal/handler/canvas_events_sse.go`）；画布视频任务提交后以 `context.WithoutCancel` 持久化 `external_task_id`/`upstream_stage`（`backend/internal/creativepreview/canvas_tasks_media.go`）。 |
| `directMedia` / Agent 资源校验 | `backend/internal/timelinesources/resolve.go` 规范化为 `resource:<id>` 并校验资源归属、就绪与素材关联；`backend/internal/operations/canvas_timeline.go` 与 `backend/internal/operations/canvas_deliver.go`（外部 Agent 用的 `canvas.timeline.deliver`）使用严格成员/素材关联校验，但接受带有合成 `nodeId` 的已保存直连媒体上传片段；schema 在 `backend/internal/operations/canvas_timeline.go` 的 `timelineProjectSchema` 中声明 `directMedia` 必填 `kind`/`storageKey`。渲染任务路径（`backend/internal/operations/canvas_render.go`、`backend/internal/task/timeline_sources.go`）允许未进画布文档的已归属直连媒体。用例 `backend/internal/timelinesources/resolve_test.go`、`backend/internal/operations/canvas_deliver_test.go`、`canvas_timeline_test.go`、`canvas_timeline_schema_test.go`。 |
| 参考广告「编辑原视频」同步合同 | 一键 `ad-reference` 编辑模式改用文档版同步 `POST /v1/videos/generations`（`omni_reference_task_type=edit`、`ratio=adaptive`、`duration=-1`、`resolution=720p`、`content` 数组：文本 + 唯一原视频 `video_url` + 可选 `image_url`/`audio_url` 参考图片/参考音频），要求 `video_edit` 阶段绑定 `video_protocol=sub2api` 与 Seedance 2.5 系列模型；`edit_source_probe.go` 用 ffprobe 校验原片 4–30 秒/支持比例/（>15 秒或带参考素材时）整秒与参考音频合计 ≤15 秒；成功判据为 `status=succeeded`、`errors` 为空、`video_urls` 非空，下载保存后以资源 ID 作为步骤外部标识供恢复取回，不重复提交。前端 `/studio/reference` 编辑模式允许原片独编辑、可选最多 4 张参考图与 4 段参考音频并移除「至少 1 张人物/商品图」限制（`backend/internal/oneclick/seedance.go`、`edit_source_probe.go`、`budget.go`、`executor.go`、`http.go`、`sub2api_video.go`、`tos_video_assets.go`、`internal/creativepreview/ui/oneclick.*`、`web/src/pages/creative/ad-reference-studio.tsx`）。 |
| 模型协议显式 `sub2api` 与回退 | 仅 `video_generate`/`video_edit` 可声明 `videoProtocol: "sub2api"`（`backend/internal/creativestudio/model_stages.go`、`backend/internal/protocol/sub2api_video.go`）；`backend/cmd/creative-stage-model` 与运营 API（`backend/internal/creativepreview/admin_models_api.go`）显式读写。省略声明只在同模型同规范化端点的同一绑定时沿用，换模型/端点即回退为空，显式空串清除声明；`TaskTypeConstraints` 同理；`model_catalog_models.go` 的 `BindCatalogModelToStage` 同绑定才保留。裸站点根仅在 sub2api 声明下提升为 `/api/v3`；目录探测优先 `/v1/models`、同源 `/api/v3/models` 作 404 回退。画布视频按操作选择阶段（编辑类操作仅在 `video_edit` 已解析且声明 sub2api 时使用，否则回落 `video_generate`，不信任 `_videoStage`），提交后持久化 `upstream_stage` 用于恢复，历史缺省按 `video_generate` 兼容；非 sub2api 路径保持旧行为（`backend/internal/creativepreview/canvas_tasks_media.go`、`backend/internal/creativepreview/canvas_model_routing.go`、`backend/internal/oneclick/sub2api_video.go`、`backend/internal/oneclick/seedance.go`）。 |
| 显式文本模型 | 指定目录模型时按已发布、已验证目录项解析唯一渠道，不存在/歧义/未验证直接报错，不静默回退到其他模型；未指定时才按阶段顺序尝试已验证阶段（`backend/internal/creativepreview/canvas_model_routing.go`、`backend/internal/creativestudio/model_catalog_runtime.go`）。 |
| WebMCP 限定 | 当前仓库没有 WebMCP 路由或宿主实现；历史 WebMCP 仅作为隔离验收工具记录（[validation.md](validation.md)），未验证真实解码播放帧，不是产品入口或线上能力；现有自动化路径为 `backend/cmd/beeftv`（CLI/MCP）、`backend/internal/operations/` 与 `/api/assistant/*`。 |
| 组合路径区分 | `backend/cmd/creative-preview` 是唯一组合 `internal/creativepreview` 的 SaaS 路径；主仓官方本地应用（`backend/cmd/desktop`、`backend/cmd/server`、`backend/cmd/beeftv`）不组合该包，账号、数据目录与模型配置不同，不能互相当作已部署证明。 |

**本轮文档更新时点的验证边界**

- 前述文档整理时点只运行了文档与结构门禁：`./scripts/audit-public-docs.sh`、`node scripts/structure-budget.mjs`。
- 参考广告「编辑原视频」同步合同更新后已运行 `cd backend && go test ./internal/oneclick/...`、`go test ./internal/creativepreview -run 'TestOneClick|TestOneclick|TestCanvasTaskSub2API|TestAdminStageVideoProtocolJSONPointer'`、`go test ./internal/protocol -run Sub2API`、`cd web && bun test test/creative-studio-draft.test.ts`、`bun run lint`、`bun run build`、`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs` 与 `./scripts/audit-public-docs.sh`，均通过；全量 `go test ./...` 中 `internal/protocol` 因当前工作区缺少已构建的官方插件归档失败（既有环境前置，相关 `Sub2API` 定向用例通过）。未调用真实付费上游，未做登录态浏览器视觉验收或任何部署操作；上述行为结论来自当前本地源码与本地隔离测试，不应当作线上验收结果。

## 当前整体能力边界（交接速览）

1. **多租户创意 SaaS 路由只在 `cmd/creative-preview` 中组装**；主仓官方本地应用（`cmd/desktop`、`cmd/server`、`cmd/beeftv`）是不同组合路径，不能把 `deploy/` 当前 Compose 当作已启动运营后台与带货/工具箱；阶段五的时间线空白上传等新入口尚未部署，此前已部署部分与目标环境实际版本须核对。
2. **数据面混合**：`-database-url` 可把账号、运营、一键、带货、任务、TOS 元数据放到 PostgreSQL，但画布文档 SQLite（`canvas/open_ai_canvas.db`）与 `.settings-key` 仍是本地文件；生产备份必须同时覆盖两类存储。
3. **媒体重活仍在 API 进程内**：工具箱与带货渲染直接调用本地 FFmpeg；独立 `media-worker` 队列模式可承接一键队列，HTTP 模式接口已实现但 API 端尚未接入。
4. **字幕与外部依赖**：生产字幕依赖带 `libass` 与 Noto CJK 的镜像；抖音解析、飞书文档、ASR、各上游模型均需在目标网络配置并验证后才算真实可用。
5. **历史未闭环项**：参考原片编辑上游失败、口型生产凭据、旧数据逐字段全量验收与旧 WebMCP 隔离验证的边界仍在；完成新环境复验前不要升级为已通过承诺。
6. **许可口径**：本项目已获商业合规授权，第三方开源侧车许可边界详见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。
7. **本轮本地改动未完成线上验收**：阶段五的时间线空白上传、异步上下文与 `directMedia`/Agent 资源校验仅存在于本地未提交源码，尚未部署；显式 sub2api 协议、画布角色修复、模型绑定与生产 HTTPS 入口此前已在目标服务器部署并有配置启用及真实口播/短剧成功运行记录，但阶段五的后续本地改动是否已在目标环境需核对实际版本；真实上游与生产字幕/FFmpeg 表现仍应在目标环境另行核验。
