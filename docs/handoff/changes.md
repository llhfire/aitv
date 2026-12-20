# 改造记录与阶段边界

## 本地 main 接管版

`e78ab95a` 合入创意工作台，`fd82ec0d` 再整合达人剪辑及 MediaKit。新建整片复刻可省略文案，首次报价冻结制作要求，按本次明确上限自动确认。四条复核路径拒绝多义响应，后批失败保留已核实的问题。视频工具与复刻共用报价和任务记录。合并范围和验证依据见[交接验收记录](integration.md)。本次未发布。

## 合并前沿革

分支 `feat/long-video-studio-admin-attention` 已包含阶段五与阶段六提交并已推送至远端；2026-12-19 已更新到目标环境（部署冒烟见 [validation.md](validation.md) 1.3），随后合并时间线导出修复、参考广告命中片段编辑与带货编辑/分享分支并发布 `20261219-hit-edit-merge`（验证见 1.6/1.7）。远端仓库地址以 `<REPO_URL>` 或本地 `git remote` 为准，具体提交以 `git log` 为准。本文按阶段概述功能演进与**当时/当前的真实能力边界**；不是逐行作者归属表，也不替代源码、测试与运行记录。较早阶段的条目可能已被后续实现扩展或替换，发生冲突时以当前代码与 [validation.md](validation.md) 的证据为准。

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
- **真实状态说明（阶段六后更新）**：`deploy/Dockerfile.api`、`deploy/creative-preview-entrypoint.sh` 与 `deploy/docker-compose.prod.yml` 已切换为构建/启动 `cmd/creative-preview`（含 `web/dist`、`agent-host`、PostgreSQL、TOS 私有配置与 `/api/health/live|ready` 健康检查）；本地仅完成 `docker compose config` 与入口脚本语法检查，Docker daemon 未运行，尚未构建镜像或验证容器运行。`media-worker` 在编排中以 HTTP 模式运行，但当前 Go API 尚未调用 `MEDIA_WORKER_API_URL`；仓库模板更新也不等于已部署上线（详见 [`deploy/README.md`](../../deploy/README.md) 与 [operations.md](operations.md)）。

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

## 阶段五：时间线、模型协议、长视频与运营待核对（已提交至 `203424a2`）

> 阶段五已落在提交 `53812636`..`203424a2`（含时间线空白上传、`directMedia`、Sub2API 显式视频协议、长视频分段补跑、四工坊列表/详情与运营待核对任务处理台），并随阶段六于 2026-12-19 部署到目标环境；部署冒烟结果见 [validation.md](validation.md) 1.3，随后合并发布与生产 Pi + WebMCP 验收见 1.6/1.7，真实付费与视觉阶段仍未验证。行为描述来自当前代码与对应测试用例路径。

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
- 参考广告「编辑原视频」同步合同更新后已运行 `cd backend && go test ./internal/oneclick/...`、`go test ./internal/creativepreview -run 'TestOneClick|TestOneclick|TestCanvasTaskSub2API|TestAdminStageVideoProtocolJSONPointer'`、`go test ./internal/protocol -run Sub2API`、`cd web && bun test test/creative-studio-draft.test.ts`、`bun run lint`、`bun run build`、`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs` 与 `./scripts/audit-public-docs.sh`，均通过；全量 `go test ./...` 中 `internal/protocol` 因当前工作区缺少已构建的官方插件归档失败（既有环境前置，相关 `Sub2API` 定向用例通过）。未调用真实付费上游，未做登录态浏览器视觉验收或任何部署操作（该时点记录；后续异步命中片段改造、合并部署与生产浏览器验收见 [validation.md](validation.md) 1.4–1.7）；上述行为结论来自当前本地源码与本地隔离测试，不应当作线上验收结果。

## 阶段六：达人工作台路线图收口（已提交并部署）

| 范围 | 改动与路径 |
| --- | --- |
| 移动端 H5 壳 | 新增 `web/src/hooks/use-media-query.ts`、`web/src/components/layout/workspace-mobile-bottom-nav.tsx`，在 `app-top-nav.tsx` 注入底部五栏导航；`≤767px` 隐藏旧顶栏，带货阶段 1–3 可操作，阶段 4 隐藏并提示「请在电脑端打开进行剪辑」；提词器与分享按钮适配触控尺寸，成片列表支持复制分享链接与长按保存提示（`web/src/pages/creative/commerce-teleprompter-modal.tsx`、`commerce-outputs-grid.tsx`、`creative-job-status-panel.tsx`）。 |
| 登录/注册页 | 服务端渲染页（`backend/internal/creativepreview/ui/`）新增「企业入驻」标签与申请表单、无 JS `/form/enterprise-application` 提交；登录方式标签按 `/api/auth/config` 的 `loginMethods` 展示，当前仅开启账号password，手机短信验证码与微信扫码标注「暂未开通」并保留诚实占位，不伪造登录流程。 |
| 企业入驻审核 | `backend/internal/creativestudio/enterprise_applications.go`、`backend/internal/creativepreview/enterprise_api.go`、`web/src/pages/admin/admin-enterprise-applications-tab.tsx`：公开提交（公司/联系人/电话/邮箱/说明，校验重复企业名与重复待审申请），管理员在 `/admin/orgs → 企业入驻申请` 列表、搜索、通过或驳回；通过时事务创建活跃企业组织与 `org_member` 邀请码（`maxUses=seatLimit`），记录审计；驳回只改状态。 |
| 推广员与数据隔离 | `backend/internal/creativestudio/promotions.go`、`backend/internal/creativepreview/promoter_api.go`、`web/src/pages/creative/promoter-page.tsx`、`web/src/pages/admin/admin-promotions-page.tsx`：平台角色扩展 `admin|user|promoter`（`SetAccountRole`、管理端用户管理「调整平台角色」）；管理员 `/admin/promotions` 分配/删除推广商品；`/promoter` 仅推广员可进，仅从会话账号读取自己的推广商品、关联项目和视频数量（按 `commerce_projects.owner_id` 与 `product_id` 过滤），接口拒绝非推广员与任何冒充 ID；线索/成交/GMV 返回 `pending_integration` 占位。 |
| 积分流水 | `backend/internal/creativestudio/credits_ledger.go`、`backend/internal/creativepreview/credits_api.go`、`web/src/pages/creative/credits-page.tsx`、`web/src/services/api/creative-credits.ts`：`GET /api/credits/ledger` 分页返回当前登录账号自己的流水，入口 `/credits`；不接受目标账号参数。 |
| 带货脚本方案与导出 | `backend/internal/commerce/planner.go`、`models.go`、`web/src/pages/creative/commerce-stage-script.tsx`：脚本方案包含摘要、单段口播稿、5 条发布文案、必提/可选话题与逐镜证件提示；默认 3 个差异方向且按商品类别自适应（美妆默认机制/养肤/遮瑕等），前端支持复制、导出 TXT/Markdown。 |
| 任务异常提醒 | `web/src/components/creative/task-alert-toast.tsx`：工作区壳定时轮询 `needs_attention` 与 `failed` 任务数量，显示可关闭的提醒并提供 `/tasks` 直达链接。 |
| 部署与健康探针 | `backend/internal/creativepreview/health_api.go` 新增 `/api/health/live` 与 `/api/health/ready`（数据库 ping，失败 503）；`deploy/Dockerfile.api`、`deploy/creative-preview-entrypoint.sh`、`deploy/docker-compose.prod.yml` 与 `deploy/README.md` 切换为 `cmd/creative-preview` 生产入口。 |
| 活跃任务配额 | `backend/internal/oneclick/queue.go` 增加每账号 `queued`/`running` 任务上限 `ErrTooManyActive`（默认 5，`CREATIVE_MAX_ACTIVE_ONECLICK_JOBS` 1–100），确认报价与失败补跑均校验并返回 `429` + `Retry-After: 30`，PostgreSQL 通过账号行锁串行化配额检查；拒绝时不扣积分、不创建/重启任务。 |
| 参考广告服务就绪 | 本机预览因未开启 `-oneclick-worker` 导致参考广告创作页显示「当前制作服务暂未就绪」；以 `-oneclick-worker` 重启后恢复。`web/src/components/creative/use-creative-studio-workspace.ts` 在能力不可用期间定时与窗口聚焦自动重查 `/api/oneclick/jobs/capabilities`，`creative-studio-shell.tsx` 提示同时覆盖队列未启动与模型/价格未配置，`cmd/creative-preview/main.go` 启动日志显式说明 worker 状态。 |
| 编辑原视频提交失败 | 本机 Fake-IP DNS 使 TOS 签名域名解析到 `198.18.x.x`，严格公网校验拒绝参考素材链接；本机预览以 `CANVAS_STRICT_FAKE_IP_DOH=1` 重启修复。`backend/internal/oneclick/seedance.go` 对素材不可读取/链接未通过安全校验返回明确安全文案，避免只显示未计费退回；新增 `TestSeedanceEditReportsUnsafeReferenceLink`。补跑真实任务已到达同步上游，但约 96 秒连接中断落为 `needs_attention`，需运营核对上游网关读超时与上游记录后再处理。 |
| 仍待外部/后续项 | 手机短信验证码、微信扫码与电商回调本轮明确暂不接入（需外部供应商凭据与联调条件后另行排期），登录页与推广员工作台保持诚实占位；移动端阶段 4 剪辑桌面限定；独立 `media-worker` HTTP 模式尚未被 API 消费；中间分段资源过期清理缺少安全删除原语与引用核对；队列优先级/自动退避尚未单独设计（当前已有每账号活跃任务上限与手动补跑）。 |

**阶段六验证边界**

- 本地已运行：`cd backend && go test ./internal/creativestudio/... ./internal/commerce/...`、`go test ./internal/creativepreview/...`（修复蒙版测试伪造 PNG 输入/输出后全包通过，含新增 `TestEnterpriseApplicationAPIFlow`、`TestPromoterAPIRoleIsolation`、`TestHealthProbesReportDatabaseReadiness`）、`go test ./internal/oneclick -count=1`（含活跃任务上限确认/补跑/HTTP 429 用例）、`cd web && bun test test/creative-commerce.test.ts`、`bun run build`、`bun run lint`、`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`sh -n deploy/creative-preview-entrypoint.sh` 与 `docker compose -f deploy/docker-compose.prod.yml config`（占位变量）；重建并重启本机隔离预览后 `/api/health/live` 与 `/api/health/ready` 返回 200，刷新登录页确认「企业入驻」标签与登录方式占位。
- 2026-12-19 交付前再次运行定向后端测试（`internal/oneclick`、`internal/creativestudio`、`internal/commerce`、`internal/creativepreview` 重点用例）、前端定向测试（32 pass / 0 fail）、`bun run build`、`bun run lint` 与三项仓库门禁，均通过；同日已按发布流程备份并部署到目标环境，重启前确认无活跃一键任务，健康检查与公开冒烟见 [validation.md](validation.md) 1.3。该阶段交付时未调用真实付费上游，Docker daemon 未运行未做仓库模板镜像构建/容器启动；登录态浏览器与核心链路验收已于同日通过 Pi + WebMCP 补做（见 [validation.md](validation.md) 1.7），真实付费上游、生产 `vision` 阶段与移动端真机仍待验收。

## 阶段六后前端体验增量（已提交并部署）

- **创作工坊列表封面**（`0273b2a4`）：`web/src/pages/creative/studio-list-page.tsx` 的列表卡片封面从固定高度裁切改为 `aspect-video` 容器 + `object-contain`，9:16 等竖屏成片在卡片内完整等比展示。
- **进行中任务生成阶段动画与轮询**（`0ad9d2d7`）：新增 `web/src/components/creative/creative-job-generating-status.tsx`，按视频/配音任务展示轮换的等待阶段文字（分析素材、构思分镜、生成关键场景、生成人物/动作、合成成片等）、动态省略点与滑动进度条；文案明确为等待示意。`CreativeJobStatusPanel` 进行中提示与列表卡片占位复用该组件，并尊重 `prefers-reduced-motion`。`web/src/components/creative/creative-studio-constants.ts` 新增单一常量 `ONECLICK_ACTIVE_POLL_INTERVAL_MS = 30_000`，列表、详情与共享工作区 hook 统一按 30 秒轮询活跃任务。已在本机隔离预览完成浏览器视觉与约 30 秒实际轮询验证，并完成前端增量部署。

## 参考原片短分段并行编辑（2026-12-19 测试并部署）

- **可配置短分段编辑**：`backend/internal/oneclick/long_video.go` 新增 `splitEditVideoSegments` 与 `editSegmentTargetSeconds`，读取可选环境变量 `CREATIVE_EDIT_SEGMENT_SECONDS`（4–15 整秒，默认未设置）；目标生效且原片时长大于目标时分段为尽量均匀的整秒段（如 29 秒按 10 秒目标分为 `[10,10,9]`，31 秒分为 `[8,8,8,7]`，超限或不足 4 秒的段回退默认策略）；默认仅在原片 >30 秒时分段，≤30 秒不拆分。`budget.go` 的 `plannedStepsFor`、`resolveVideoPlan`、切分与并行执行共享同一分段计划，`composer_long.go` 的 `SplitEditSource` 允许显式分段计划下的 ≤30 秒原片。`long_video_test.go` 新增 `TestEditSegmentTargetOverride` 与 `TestTOSComposerSplitsSubThirtySecondEditPlan`；`docs/content/docs/backend/http-api.mdx` 与 `overview/features.mdx` 同步说明。
- **生产验证与结果**：在目标环境部署包含该改动的发布目录，测试期间临时设置 `CREATIVE_EDIT_SEGMENT_SECONDS=10`，以真实 29 秒原片 + 产品图完成了一次 3 段并行编辑 + 本地合并（60 积分）：成片总时长保持 29.000 秒、720×1280/30fps、原片音轨恢复；产品包装替换成功。首次尝试第 1 段在约 7 分 21 秒收到上游 HTTP 502 落为 `needs_attention`（2 段完成、40 积分已结算，第 1 段 20 积分 `inflight` 待核对），第二次成功。质量边界：前约 13 秒镜头/字幕/人物动作较接近原片，14–27 秒原片快速产品特写蒙太奇被模型收敛为重复礼盒/阿胶糕特写，检测到约 7 个镜头切换（原片约 16 个），节奏未完全 1:1；详见 [validation.md](validation.md) 1.4。测试结束后已移除生产临时环境变量并重启核对默认 29 秒报价恢复为单段 20 积分；新发布目录仍保留可选环境变量能力。

## 原视频命中片段编辑与异步 Seedance 编辑协议（2026-12-19 已合并并部署）

- **命中片段识别**（`backend/internal/oneclick/edit_hits.go`、`edit_plan.go`）：新增 `QwenEditHitDetector`，通过已配置并验证的 `vision` 阶段视觉模型（OpenAI 兼容 `chat/completions`）对原片约每秒抽帧（最多 48 帧，按 12 帧批次、最多 3 路并行），对照编辑指令与参考图返回严格 JSON 的逐帧命中结果，并映射为整秒半开区间 `EditHitSpan`。提示词要求只命中编辑需求明确指定且作为画面主要展示对象的大礼盒/主包装，小包装零食袋、背景被裁切遮挡的目标不算命中。`QwenEditHitDetector` 还会在本地调用 FFmpeg 场景切换检测（`mediatools.DetectVideoSceneCuts` + `MergeSceneCutsToShots`）得到整秒镜头切点，并将 `EditHitPlan`（`spans` + `shotCuts`）缓存到新表 `creative_edit_hit_plans`（按提示词版本 v2、owner、原片、指令、参考图与时长哈希，表中新增 `shot_cuts` 列），报价、报价校验、补跑预览与执行共享同一分析结果。`planHitEditSegments` 对命中区间做裁剪/排序/合并、不足 4 秒向相邻扩展，再按真实镜头切分：命中区间内镜头切点作为边界，一镜到底连续镜头最多 30 秒保持完整，单个连续镜头超过 30 秒均衡拆为不超过 30 秒的整秒段，短镜头片段用动态规划合并为 4–30 秒有效段（优先保留最多切点边界），无法合法分组时回退均衡切分，最多 12 段（超过时回退命中总范围均衡切分）；无命中直接拒绝报价。整片一段命中保持单 `reference-edit`，否则生成 `reference-edit-01..NN` + `reference-merge`。
- **异步 Seedance 视频编辑**（`seedance.go`、`seedance_test.go`、`sub2api_video_test.go`）：编辑步骤按新异步任务文档改为 `POST /contents/generations/tasks`（`omni_reference_task_type=edit`、`content` 数组：文本 + 唯一 `video_url` `reference_video` + 可选 `image_url`/`audio_url`，`duration=-1`、`ratio=adaptive`、`resolution=720p`、派生 `Idempotency-Key`），轮询 `GET /contents/generations/tasks/{id}`；仅 `status=succeeded`、`errors` 为空且 `content.video_url` 非空时下载保存；`failed/expired/cancelled` 按上游失败记录安全错误码，轮询异常/5xx 进入结果待核对，4xx（408/429 除外）为明确失败并保留洗敏原因。恢复时按已存上游任务 ID 继续轮询，不重复提交。
- **命中时间线合成与执行**（`composer_long.go`、`executor_long.go`、`long_video.go`、`budget.go`、`executor.go`、`worker_quoted.go`、`http.go`、`cmd/creative-preview/oneclick.go`、`cmd/media-worker/worker.go`）：`SplitEditRanges` 按任意整秒区间确定性切出命中片段资源（`editsegrange:<job>:<start>:<end>`）；`runReferenceEditHits` 并发编辑命中片段并调用 `ComposeEditedTimeline`，用原片对应区间填充未命中时间槽、按槽对齐编辑片段、恢复原片整段音轨并校验总时长，最终总时长与原片一致。`HTTPHandler` 支持传入共享 `BudgetService`，避免报价接口另建预算服务而绕过 `EditPlanner`；前端 `createOneClickQuote` 超时提升到 180 秒以覆盖首次视觉分析。
- **文档**：同步 `docs/content/docs/backend/http-api.mdx`、`backend-database.mdx`、`overview/features.mdx` 与 `docs/handoff/operations.md` 4.3；生产部署状态与验证记录见 [validation.md](validation.md) 1.5–1.7。该能力已随 2026-12-19 合并发布部署（`20261219-hit-edit-merge`）；生产 `vision` 阶段验证与真实付费命中片段编辑仍待完成。

## 分支合并、生产部署与全链路测试（2026-12-19）

- **合并与发布**：当前分支依次合并 `llhfire/fix-timeline-export-404`（时间线导出 404 修复、`POST /api/timeline/renders` 成片导出与 `POST /api/timeline/archives` 素材包归档）、`llhfire/fix-douyin-share-link`（抖音分享链接识别、带货方案内联编辑/预览/TXT·MD 导出、只读分享 `POST/DELETE .../share`、`/api/commerce/share/:token`、`/s/commerce/:token`）以及本分支的 3 套自适应方向、`briefDigest`、口播稿/发布文案/话题/证书位置、槽位与 AI 植入和参考广告按镜头命中片段异步编辑。合并后以 systemd 独立发布包部署 `20261219-hit-edit-merge`（备份 unit、旧二进制与四库 SQLite 快照，`quick_check` 正常；服务 `-prod` 运行且一键 worker 启用；`creative_edit_hit_plans` 表与分享路由可用）。
- **自动化回归（Pi 子代理并行）**：后端 `go test ./internal/commerce -count=1`、`go test ./internal/creativepreview -run '^TestCommerce' -count=1`、`go test ./internal/oneclick -count=1`、`go test ./internal/timelinesources -count=1` 通过（`timelinearchive` 无测试文件）；前端 commerce 相关 37 pass / 0 fail（313 expect），时间线归档/一等/持久化/往返 5 个文件 27 pass / 0 fail（122 expect），`bunx tsc --noEmit` 与 `structure-budget`/`deadcode-budget`/`audit-public-docs` 门禁通过。
- **生产 Pi + WebMCP 验收（6 个子代理并行）**：API 烟测 12/12 功能项通过；登录后工作区与 8 个管理员页面路由渲染通过；时间线测试上传本地 29 秒样片、成片导出两次、素材包归档与保存刷新持久化全部通过且无 404；带货链接识别、方案生成（3 套自适应方向、`briefDigest`、口播/文案/话题/槽位/AI 植入）、编辑保存、预览、TXT/MD 导出、分享生成/匿名预览/撤销全部通过，匿名分享页未泄露账号邮箱、工作区/项目 ID、内部路径或接口路径。详细结果与测试残留见 [validation.md](validation.md) 1.7。
- **本轮生产发现（未修复代码）**：生产 `parse-goods` 返回 502 `goods_fetch_failed`（外部接口上游/配置待核对）；仅手动 Brief 无商品时 `generate-plan` 返回 `goods_required` 且无手工商品入口；任务提醒横幅遮挡阶段二底部主按钮；`certificateNote` 未在预览/分享展示；登录页面 `GET /api/assets`、`/api/ops/external-writes`、`/api/skills/market/publish-plans`、`/api/web/media/quota`、`/api/canvas-projects/<id>` 等 404（组合层路由覆盖缺口，非时间线导出回归）；生产 `vision` 阶段 `verified=0` 而 `visionConfigured` 因 `general_text` 回退为 true；反向代理暴露 nginx 版本头；`/studio/reference` 首次导航偏慢；表单字段缺少 `id`/`name`。
- **仍未验证**：真实付费参考广告命中片段编辑、带货 `generate-slot`/`render` 付费链路、生产 `vision` 阶段验证、移动端 H5 真机视觉、企业入驻/邀请码/推广员/积分流水写入操作、短信/微信/电商回调、画布图文音视频付费生成、仓库 Compose 模板镜像构建/容器联调。

## 当前整体能力边界（交接速览）

1. **多租户创意 SaaS 路由只在 `cmd/creative-preview` 中组装**；主仓官方本地应用（`cmd/desktop`、`cmd/server`、`cmd/beeftv`）是不同组合路径。`deploy/` Compose 已切换为 `cmd/creative-preview` 模板但尚未完成本地 Docker 构建与容器联调；目标环境线上通过独立发布包运行 `cmd/creative-preview`，阶段五、阶段六与 2026-12-19 合并发布 `20261219-hit-edit-merge` 已部署（见 [validation.md](validation.md) 1.3/1.6/1.7），后续再部署须核对目标环境实际版本。
2. **数据面混合**：`-database-url` 可把账号、运营、一键、带货、任务、TOS 元数据放到 PostgreSQL，但画布文档 SQLite（`canvas/open_ai_canvas.db`）与 `.settings-key` 仍是本地文件；生产备份必须同时覆盖两类存储。
3. **媒体重活仍在 API 进程内**：工具箱与带货渲染直接调用本地 FFmpeg；独立 `media-worker` 队列模式可承接一键队列，HTTP 模式接口已实现但 API 端尚未接入。
4. **字幕与外部依赖**：生产字幕依赖带 `libass` 与 Noto CJK 的镜像；抖音解析、飞书文档、ASR、各上游模型均需在目标网络配置并验证后才算真实可用。
5. **历史未闭环项**：参考原片编辑上游失败、口型生产凭据、旧数据逐字段全量验收与旧画布交接未验证实际解码播放帧的边界仍在；Pi + WebMCP 生产浏览器验收范围见 [validation.md](validation.md) 1.7，仍未覆盖真实付费与移动端真机；完成新环境复验前不要升级为已通过承诺。
6. **许可口径**：本项目已获商业合规授权，第三方开源侧车许可边界详见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。
7. **阶段六线上验收进度**：阶段六与后续合并发布已于 2026-12-19 部署到目标环境，并通过 Pi + WebMCP 完成登录、管理员页面路由渲染、带货脚本编辑/导出/分享与时间线导出/归档/持久化的生产浏览器验收（见 [validation.md](validation.md) 1.7）；移动端 H5 真机视觉、企业入驻/推广员/积分流水写入操作、真实付费上游与生产 `vision` 阶段仍待另行验收。
8. **2026-12-19 生产测试待处理项**：商品解析 502 `goods_fetch_failed`、手动 Brief 无商品被 `goods_required` 阻断、任务提醒横幅遮挡阶段二主按钮、`certificateNote` 未在预览/分享展示、组合层部分路由 404、`vision` 阶段未验证但 `visionConfigured` 回退为 true、反向代理暴露 nginx 版本头及表单 `id`/`name` 无障碍告警均尚未修复；详见 [validation.md](validation.md) 1.7。
