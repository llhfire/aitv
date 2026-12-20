# 状态、验证命令与上线前待办

> **先读[合并版验证结果](integration.md)及[验收缺口](acceptance.md)。** 本页的日期、部署、计费和样片记录描述当时环境。不得将历史测试标记迁移至本地 main。

本文区分三类信息：① 当前可重复执行的检查命令与最近一次已验证基线；② 历史时点验收记录；③ 正式上线前仍需在目标环境完成的外部事项。测试与演练结果只代表对应代码与数据的那个时点，不替代生产环境验收；若环境变化或命令失败，应如实记录新的结果。

## 1. 历史交接基线与本次工作区核对

### 1.0 历史交接基线（时点记录，未在本次全量复跑）

下表为交接整理时留下的时点记录，**不代表当前工作区或阶段五/阶段六功能已全量通过**；阶段六验证见 1.2。真实付费模型、外网 TOS、目标服务器与浏览器交互均未由本节证明。

| 范围 | 历史时点记录 |
| --- | --- |
| 后端全包竞态测试 | 历史记录曾记为 `go test -race ./...` 全部包通过（含 `internal/creativepreview`、`internal/creativestudio`、`internal/commerce`、`internal/mediatools`、`internal/oneclick`、迁移与恢复相关包）。单次通过不覆盖真实外网上游；本次未复现全量通过。 |
| 前端自动化 | 历史记录曾记为 14 个测试文件、97 个测试用例、935 条断言通过（`bun test` 套件执行范围内）。较早一次定向执行曾记录失败，但不是本轮实现最终结果，见 1.1 说明。 |
| 前端静态与构建 | 历史记录曾记为 TypeScript 类型检查、ESLint（含退场门禁）、生产构建均通过（`bun run typecheck`、`bun run lint`、`bun run build`）；本轮实现后的 `bun run build`/`bun run lint` 见 1.1，本次文档修改未重跑。 |
| 仓库质量门禁 | `node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`./scripts/audit-public-docs.sh` 三项门禁此前整理文档时记录通过；本次文档修改未重跑。 |
| 隔离预览真机冒烟 | 历史记录曾记有一次真实浏览器关键页面冒烟，用于登录跳转、侧栏导航、管理页权限、模型只选不配与弹窗基本检查。该记录不等于当前最新时间线功能、最新未提交改动或本次浏览器验收通过；本次没有做浏览器真机验收。 |

### 1.1 本轮实现验证与本次文档修改说明

本节区分两个时点：**上一轮时间线功能实现后的验证记录**（历史时点，不是本次文档修改重跑的结果）与**本次文档修改**（仅修改交接文档，未重跑业务测试，也未做线上复核）。

| 检查 | 本轮实现后的验证结果（历史时点） |
| --- | --- |
| 时间线上传定向测试 | `bun test test/timeline-track-video-upload.test.tsx`：**5/5 通过**。 |
| 时间线定位/持久化定向测试 | 相关时间线定位与持久化定向测试：**通过**。 |
| 前端构建与门禁 | `bun run build`：**通过**；`bun run lint`：**通过**。 |
| 后端定向测试 | `go test ./internal/timelinesources ./internal/operations ./internal/task -count=1`：**通过**；operations policy fixture 测试：**通过**。 |
| 后端全量测试 | `go test ./...` 运行约 **669 秒并失败**：`internal/app`、`internal/creativepreview`、`internal/editing`、`internal/generation`、`internal/handler`、`internal/modelcatalog`、`internal/plugins`、`internal/protocol` 等包失败。已知原因包括缺失插件打包产物、`internal/editing` 缺少 `libass`、`internal/app` 超时，以及 `internal/creativepreview` 原有蒙版测试冲突；已知失败原因**不直接指向本次时间线改动，其他失败仍需逐项定位**，也不能宣称后端全量通过。 |
| 浏览器验证 | 开发过程中曾使用 Playwright 做浏览器验证，违反本项目规定的 WebMCP 浏览器验证方式；随后已删除新建的 Playwright 测试及工具。**当时 WebMCP 尚未验证最新时间线功能，因此该时点不能宣称浏览器验收通过；2026-12-19 已用 Pi + WebMCP 完成最新生产验收，见 1.7。** |

说明：

- 上述 Go 定向通过、前端时间线定向通过、构建与 lint 通过是上一轮实现后的验证记录；更早的失败命令（包括较早的前端定向失败）不作为最新最终测试结果，本次文档修改也未复跑这些测试。
- 本次文档修改没有运行业务测试、没有做浏览器验收、没有进行线上复核；文档中所有“通过/失败/已部署”均须按对应时点与范围理解，不代表本次修改后的新验证结果。

此前较早的检查记录（非本轮最终验证结果，保留供追溯）：

- 公开文档审计与仓库门禁：本次文档修改后已重新执行 `./scripts/audit-public-docs.sh`、`node scripts/structure-budget.mjs`、`git diff --check -- docs/handoff`，均通过；死代码预算（`node scripts/deadcode-budget.mjs`）此前整理文档时曾记录通过，本次最终未复跑。
- 较早的后端定向测试曾记录 `internal/creativepreview`、`internal/creativestudio`、`internal/oneclick` 中 Sub2API/协议/续查相关用例通过；较早的多包命令曾因 `internal/protocol` 缺少 `*.beeftv-plugin` 归档失败并在后续包超时。这些均不作为最新最终全量结果。
- 较早一次前端定向命令曾记录 34 通过、1 失败（`timeline-ui.browser.test.ts` 中「CanvasTimelineDialog 桌面端预览和轨道可交互，能定位播放头并分割片段」因找不到「播放预览」按钮超时）；该结果不是上一轮时间线实现后的最终验证结果，本次文档修改未复跑，仅作为历史记录保留。

本轮已验证/已知的实现范围（对应源码与上述定向测试）：

- **Sub2API 视频协议与三条独立策略**：`video_protocol=sub2api` 的异步生成（纯图片/含音视频）时长、比例、分辨率与参数校验，与旧 Seedance/画布视频 4–15（参考广告含音视频 4–30）策略分开；一键参考广告「编辑原视频」已改为命中片段异步任务合同（详见 1.5 与 [operations.md](operations.md) 4.3）：`vision` 视觉模型识别命中整秒片段，仅命中片段通过 `POST /contents/generations/tasks` 异步编辑，未命中片段保留原片并由本地时间线合成恢复原音轨；原片 4–180 秒/支持比例、仅原片且 ≤15 秒可保留毫秒时长、超过 15 秒或带参考素材须整秒、参考音频合计 ≤15 秒，报价与提交前均由 ffprobe 真实探测，且仅允许绑定 `video_protocol=sub2api` 的 Seedance 2.5 系列 `video_edit` 阶段。旧任务的 `upstream_stage=video_edit` 续查按编辑阶段恢复；特定纯图 4 秒等非法请求在发送前拒绝且不创建 provider 调用。具体合同见 [operations.md](operations.md) 4.3 与源码；这些是源码与本地隔离测试结论，不代表目标服务器实际网络/供应商可用。
- **幂等与已知任务续查**：一键任务保留安全上游任务 ID，`RetryKnownResults`/重复恢复只查询原任务不再次 POST；未知提交被拒绝；画布失败视频带外部 ID 时可 `recover` 轮询原任务不重提；这些由定向测试覆盖，但未做真实付费/重启后的生产演练。
- **失败安全呈现与计费**：本地只保留白名单安全错误码/脱敏文案；`needs_attention` 保留预算 `reserved`/`inflight` 且不自动退款或重提；画布任务自身无积分账本。测试覆盖安全摘要与账面保留，不代表真实上游账单已核对。
- **局部重绘蒙版、时间线上传与外部写入等最新前端改动**：本轮时间线上传定向测试 5/5 与相关定位/持久化定向测试通过；原有非浏览器定向记录包括蒙版 data URL 上传、画布外部写入 SSE 等。该时点浏览器侧未完成合规的 WebMCP 验证（开发中违规使用 Playwright 且相关新建测试/工具已删除）；2026-12-19 已用 Pi + WebMCP 补做生产登录态浏览器验收（见 1.7），但不外推到未覆盖的付费与真机场景。

### 1.2 当次阶段六实现验证（本地时点，2026-12-18）

| 检查 | 结果 |
| --- | --- |
| 后端账号/推广/企业入驻/积分账本 | `cd backend && go test ./internal/creativestudio/... ./internal/commerce/...`：**通过**（含 `TestEnterpriseApplicationReviewProvisioning`、`TestPromoterRoleAndAssignmentIsolation`、积分流水用例）。 |
| 后端创意预览 API | `go test ./internal/creativepreview/...`：新增 `TestEnterpriseApplicationAPIFlow`、`TestPromoterAPIRoleIsolation` 与既有注册/管理用例通过；原失败 `TestCanvasTaskMaskEditSendsImageAndMaskMultipartParts` 已修复（测试原用伪造 PNG 头导致合成解码失败，改为合法 PNG 输入/上游输出并校验合成结果可解码），定向复跑通过。 |
| 健康探针与活跃任务配额 | `backend/internal/creativepreview/health_api_test.go` 的 `TestHealthProbesReportDatabaseReadiness` 与 `cd backend && go test ./internal/oneclick -count=1`（含新增 `TestConfirmEnforcesPerOwnerActiveJobLimit`、`TestResumeEnforcesActiveJobLimitWithoutDebiting`、`TestHTTPActiveJobLimitReturnsTooManyRequests`、`TestHTTPResumeReturnsTooManyRequestsAtActiveLimit`，并对配额用例跑 `-race`）：**通过**；`go vet ./internal/oneclick ./internal/creativepreview` 通过。 |
| 后端全量测试 | `cd backend && go test ./...`：本分支相关包 **通过**（`internal/creativepreview`、`internal/creativestudio`、`internal/commerce`、`internal/oneclick`、`internal/tosassets`）；全量仍因既有本地环境前置失败（缺少已构建的官方 `plugin-packages/*.beeftv-plugin` 归档导致 `internal/protocol`、`internal/plugins`、`internal/modelcatalog`、`internal/generation` 等大量用例报「插件未安装」，以及 `internal/app`/`internal/handler`/`internal/editing` 的既有超时或环境失败），不能宣称后端全量通过。 |
| 部署模板与入口脚本 | `sh -n deploy/creative-preview-entrypoint.sh`：**通过**；注入占位变量执行 `docker compose -f deploy/docker-compose.prod.yml config`：**通过**。Docker daemon 未运行，未执行镜像构建与容器启动。 |
| 本机预览冒烟（重建后） | 重建本地隔离预览二进制并重启（未启用 `-oneclick-worker`），`GET /api/health/live` 与 `GET /api/health/ready` 均返回 HTTP 200 与 `checks.database = true`；浏览器刷新登录页后可见「企业入驻」标签、登录方式中手机验证码与微信扫码为「暂未开通」禁用态，点击「企业入驻」可打开申请表单；本机未做登录后的全页面截图验收（目标环境生产验收见 1.7）。 |
| 参考广告制作服务就绪修复 | 原因为本机预览重启时未带 `-oneclick-worker`，worker 未运行导致 `/api/oneclick/jobs/capabilities` 全 false；以 `-oneclick -oneclick-worker` 重启后能力恢复 `ad-reference=true` 等，浏览器刷新 `/studio/reference/new` 后「当前制作服务暂未就绪」消失、主按钮恢复可用。同时将能力不可用提示改为同时说明「制作队列尚未启动或模型/阶段价格未配置」，工作区 hook 在不可用期间每 10 秒及窗口重新聚焦时自动重查能力，`creative-preview` 启动日志显式打印 worker 是否启用。 |
| 编辑原视频提交失败修复 | 本机任务在 `reference-edit` 步骤约 11.6 秒失败且仅显示「生成步骤失败，未计费步骤已退回」：实测原片探测通过（29 秒），但本机 Fake-IP DNS 将 TOS 域名解析为 `198.18.x.x`，`Seedance` 严格公网链接校验拒绝 TOS 签名素材链接，代码把它归为无详情的 `ErrDefiniteFailure`。已以 `CANVAS_STRICT_FAKE_IP_DOH=1` 重启本机预览，验证视频与参考图签名链接均通过严格校验；`seedance.go` 对素材读取/链接安全校验失败返回明确安全提示（不泄露签名 URL），新增 `TestSeedanceEditReportsUnsafeReferenceLink`；任务中心补跑后越过原先 11.6 秒失败点并进入 `submitting`，但约 96 秒时同步上游连接中断，任务按规则落为 `needs_attention`（无外部任务号，保留预占积分，UI 提示联系运营核对上游后再决定是否重提）；同一 `sub2api` 域名响应头为 `nginx`，需运营核对同步编辑路由的反向代理读超时是否达到至少 22 分钟，不能自动重复提交。 |
| 前端定向测试 | `cd web && bun test test/creative-commerce.test.ts`：**13 pass / 0 fail**（145 expect）；`bun test test/creative-admin-console.test.ts test/beeftv-skill-marketplace.test.ts`：**20 pass / 0 fail**。 |
| 前端全量测试 | 修复两处测试断言（管理路由数 7→8；旧源码测试路径改指向 `workspace-sidebar-nav-config.ts`）后重跑 `cd web && bun run test`：主套件 **3042 pass / 0 fail**（457 files），另含若干独立套件合计 **3114 pass / 1 fail**；唯一失败为既有浏览器测试 `test/asset-preview-loading.browser.test.ts` 启动 Chromium 时发现本机缺少 Playwright 缓存可执行文件，属运行环境缺失，未执行该浏览器用例。 |
| 前端构建与 lint | `bun run build` 与 `bun run lint`：**通过**。 |
| 门禁 | `node scripts/structure-budget.mjs`（将新增移动壳/任务提醒样式从 `02-workspace-shell.css` 迁至 `03-changelog-and-surfaces.css` 以满足 750 行拆分上限）、`node scripts/deadcode-budget.mjs`、`./scripts/audit-public-docs.sh`、`git diff --check`：**通过**。 |
| 未验证 | 阶段六本地实现时未调用真实付费上游、未做登录后的全页面浏览器真机截图验收；2026-12-19 已部署到目标环境，基础冒烟见 1.3，登录态浏览器与核心链路验收见 1.7（仍不含真实付费上游、生产 `vision` 阶段与移动端真机视觉验收）。 |

阶段六覆盖范围（对应源码与上述测试）：移动 H5 壳/底部导航与带货阶段 4 桌面限定、登录/注册页企业入驻与登录方式占位、企业入驻审核与企业组织/邀请码开通、平台角色 `promoter` 与推广归属分配/推广员数据隔离、积分流水 `/credits`、带货脚本方案新字段与导出、任务异常提醒 `TaskAlertToast`。真实外部供应商（短信/微信/电商回调）本轮明确暂不接入，后续接入时须单独验收；生产部署仍须单独验收。

### 1.3 当前本地运行与线上部署状态（2026-12-19 部署复核）

- 本机 `creative-preview` 从旧隔离工作区数据启动，启用 TOS、`-oneclick` 与 `-oneclick-worker`，并为本机 Fake-IP DNS 设置 `CANVAS_STRICT_FAKE_IP_DOH=1`（仅本机非生产；`-prod` 会拒绝该开关）；主机、端口和根目录均为运行时配置，公开文档统一使用 `<HOST>`、`<PORT>`、`<ORIGIN>`、`<DATA_ROOT>` 等占位符，不记录机器地址或私有路径。启动前的备份、插件目录与真实队列核对流程见 [operations.md](operations.md) 1.2.1。
- **2026-12-19 目标环境部署记录**：阶段五与阶段六改动已提交推送到分支 `feat/long-video-studio-admin-attention`，并按现有 systemd 发布流程更新到目标环境的新发布目录（服务仍以 `-prod` 监听本地并经由 HTTPS 入口对外，运行环境未启用本机 Fake-IP 或回环模型开关）。重启前以只读方式核对生产 SQLite：一键任务状态为 `cancelled=6 / completed=10 / failed=4`，无 `queued`/`running` 活跃任务；随后备份 systemd unit、旧二进制与 `accounts.sqlite`、`media-import.sqlite`、`canvas-tasks.sqlite`、`canvas/open_ai_canvas.db` 的 SQLite 在线快照，四库 `PRAGMA quick_check` 均为 `ok`。服务端使用离线缓存重新编译 `cmd/creative-preview` 并组装新发布目录（包含新 `web/dist`、`agent-host` 与 `plugin-packages`），切换 unit 后重启。
- **部署后冒烟结果**：`systemctl is-active` 为 `active`，启动日志显示「一键制作队列 worker 已启用」；本地与公开 HTTPS 入口的 `GET /api/health/live`、`GET /api/health/ready` 均返回 HTTP 200，`ready` 返回 `checks.database=true`；公开 `GET /api/auth/config` 返回新字段（`enterpriseApplicationEnabled=true`、`loginMethods` 仅账号password为 `true`、`phoneSms=false`、`wechat=false`、`registrationMode=invite_only`）；未登录 `/api/admin/overview` 返回 401；公开 `/` 返回 200 登录页且静态资源可加载。运行时进程环境中未发现 `CANVAS_STRICT_FAKE_IP_DOH` 或 `CREATIVE_ALLOW_LOOPBACK_MODELS` 测试覆盖项。
- **2026-12-19 前端体验增量发布记录**：提交 `0273b2a4`（创作工坊列表封面改为 `aspect-video` + `object-contain`，竖屏成片完整等比展示不裁切）与 `0ad9d2d7`（进行中任务展示轮换生成阶段文字与进度动画，文案标注为等待示意；列表、详情与共享工作区对活跃任务的轮询统一为每 30 秒）已推送。本地定向测试 `bun test test/creative-job-status-panel.test.tsx` 4 pass / 0 fail，相关 5 个测试文件 17 pass / 0 fail；`bun run build`、`bun run lint`、`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`git diff --check` 通过。本机隔离预览（`ONECLICK_WORKER=0`，使用隔离测试数据并将单个本机测试任务临时置为 `running` 后还原）浏览器核对：列表卡片显示生成阶段文字与进度条、详情显示等待示意说明且文字随阶段切换，详情接口实际轮询间隔约 30.0 秒，全程未调用付费上游。生产确认无 `queued`/`running` 活跃一键任务后仅替换前端发布包并切换到新前端发布目录，服务 `active`，`/api/health/live` 与 `/api/health/ready` 正常，公开入口静态资源已指向新构建分片；未中断任何进行中付费任务。
- **截至 2026-12-19 的剩余未验证项**：生产登录态浏览器与核心链路验收已由 1.7 补齐（登录、主要工作区与管理员页面渲染、时间线导出/归档/持久化、带货脚本编辑/导出/分享/撤销）；仍未验证真实付费的参考广告命中片段编辑（生产 `vision` 阶段尚未完成验证，旧同步编辑通道已退场，报价接口反向代理读超时需覆盖前端 180 秒视觉分析等待）、带货 AI 槽位生成与字幕/FFmpeg 成片渲染、画布图文音视频全链路付费生成、移动端 H5 真机视觉以及短信/微信/电商回调（明确暂不接入）。仓库 `deploy/` Docker 模板仍未完成镜像构建/容器联调；当前线上运行的是 systemd 独立发布包，不是 Compose 模板。

> 说明：旧记录中「`creative-preview` 仅能回环监听、无法公网部署」已过期。当前 `cmd/creative-preview` 已支持 `-prod`（非回环 HTTPS `-origin`、安全 Cookie、拒绝回环模型/Fake-IP 开关）与 `-database-url` PostgreSQL 模式，并新增 `/api/health/live`、`/api/health/ready` 探针；`deploy/Dockerfile.api`、`deploy/creative-preview-entrypoint.sh` 与 `deploy/docker-compose.prod.yml` 已切换为 `cmd/creative-preview` 入口并打包 `web/dist` 与 `agent-host`。本地 `docker compose ... config` 与入口脚本语法检查通过，但 Docker daemon 未运行，尚未执行镜像构建或容器启动；正式切换到 Compose 模板前仍须按 [operations.md](operations.md) 与 [`deploy/README.md`](../../deploy/README.md) 完成容器构建与联调验证。

### 1.4 参考原片 29 秒分段并行编辑实测（2026-12-19 生产验证）

- **改动与门禁**：`CREATIVE_EDIT_SEGMENT_SECONDS`（4–15 整秒）可选开启更短编辑分段；29 秒原片按 10 秒目标均分为 `[10,10,9]`，报价、worker 校验、切分与执行共用 `splitEditVideoSegments`/`plannedStepsFor`，默认行为（仅 >30 秒分段）不变；`SplitEditSource` 在显式分段计划下允许 ≤30 秒原片。新增 `TestEditSegmentTargetOverride` 与 `TestTOSComposerSplitsSubThirtySecondEditPlan`（真实 ffmpeg 切分/合并 29 秒片源），并补充 `http-api.mdx`/`features.mdx` 说明。本地通过：`go test ./internal/oneclick -count=1`、`go test ./internal/creativepreview -run 'TestOneClick|TestOneclick' -count=1`、`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`./scripts/audit-public-docs.sh`、`git diff --check`。
- **生产部署与执行**：目标环境备份原 unit、旧二进制与四个 SQLite 快照（`quick_check` 正常）后，以新发布目录部署包含该改动的 `cmd/creative-preview`，测试期间在 unit 中临时设置 `CREATIVE_EDIT_SEGMENT_SECONDS=10`。通过生产登录会话调用报价/确认接口：29 秒原片（720×1280、30fps，含原声）加 1 张产品图，报价为 `reference-edit-01`、`reference-edit-02`、`reference-edit-03`（各 20 积分）与 `reference-merge`（0 积分），合计 60 积分。首次提交在 3 段并行中的第 1 段等待约 7 分 21 秒后收到上游 HTTP 502，按既有规则落为 `needs_attention`（2 段已完成并结算 40 积分，第 1 段 20 积分保持 `inflight`，不自动重提或改账，待运营核对上游）。随后以保留原片字幕的提示重新报价并提交第二次任务，3 段于同一秒内并行提交，约 5 分 07 秒全部成功，本地合并约 40 秒完成，任务状态 `completed`，合计扣费 60 积分，成片已保存为当前管理员账号的素材并通过生产资源接口回读。
- **成片核验（相对原片）**：总时长 **29.000 秒**、分辨率 **720×1280**、**30fps**、音频为原片 AAC 44.1kHz 立体声 29.000 秒（与原片音量一致，反相混合残差约 -43.5 dB，确认原片音轨已恢复）；切分边界位于约 10.03 秒/20.07 秒，观感为硬切，无黑帧或明显拼接故障。产品替换覆盖了礼盒及大面积红色包装镜头，新的红色“好想你·健康好礼”包装样式贯穿成片。**局限**：检测到的镜头切换约 7 处（原片约 16 处），前约 13 秒镜头顺序、人物动作和原有字幕大体保留，但 14–27 秒原片的快速产品特写蒙太奇被合并为重复的阿胶糕/礼盒特写，节奏未完全 1:1；字幕由模型重绘，个别文字与位置有轻微差异；整片缩放后 SSIM 约 0.469。说明 >30 秒分段/短分段方案可保证总时长、原声、并行执行与产品替换，但镜头级节奏仍受上游同步编辑模型能力限制，后续若追求更严格复刻需在提示词中给出逐镜头时间点或评估更细粒度分段与模型能力。
- **生产收尾**：确认生产无 `queued`/`running` 活跃任务后，移除临时 `CREATIVE_EDIT_SEGMENT_SECONDS` 环境变量并重启服务，保留包含可选能力的新发布目录；`systemctl is-active` 为 `active`，`/api/health/live`、`/api/health/ready` 为 200；随后通过生产报价接口复核 29 秒原片默认恢复为单段 `reference-edit` 20 积分。尚未处理首次 HTTP 502 任务的 20 积分 `inflight` 人工核对；该 `needs_attention` 任务保留在管理员的创作工坊列表中。

### 1.5 原视频命中片段编辑（2026-12-19 本地实现、合并与部署）

- **实现范围**：编辑原片不再整片或按固定时长直接送上游，而是报价阶段先用 `vision` 阶段视觉模型（Qwen4，管理员配置并验证）抽帧识别命中编辑目标的时间段，同时本地用 FFmpeg 场景切换检测（`mediatools.DetectVideoSceneCuts` + `MergeSceneCutsToShots`）提取镜头切点并取整到整秒；命中区间 `spans` 与镜头切点 `shot_cuts` 一并缓存于 `creative_edit_hit_plans`（提示词/规划版本 `edit-hit-v2`，旧 v1 缓存不复用）。命中区间按整秒取整、不足 4 秒向相邻片段扩展、重叠合并，切分依据真实镜头而非固定时长：命中区间内的镜头切点作为分段边界，一镜到底的连续镜头保持完整（最多 30 秒，即编辑模型单次输入上限），单个连续镜头超过 30 秒时均衡拆为不超过 30 秒的整秒段，多个短镜头片段用动态规划合并为 4–30 秒有效段并尽量保留最多镜头边界，无法合法分组时回退均衡切分，最多 12 段（超过时回退为命中总范围均衡切分）；无命中直接拒绝报价。仅命中片段走新的异步 Seedance 编辑协议 `POST /contents/generations/tasks`（`omni_reference_task_type=edit`、`content` 数组、`duration=-1`、`ratio=adaptive`、`resolution=720p`、派生 `Idempotency-Key`），轮询 `GET /contents/generations/tasks/{id}`，成功需 `status=succeeded`、`errors` 为空且 `content.video_url` 非空；旧同步 `/v1/videos/generations` 通道已移除。任意整秒命中区间由 `SplitEditRanges` 确定性切分，`ComposeEditedTimeline` 将编辑后片段按原始时间槽对齐并保留未命中区间原片画面与原片整段音轨。报价、报价校验、补跑预览与执行共用同一个 `EditHitPlanner` 和缓存命中结果；`HTTPHandler` 改为可共享同一个 `BudgetService`，修复了报价阶段另建预算服务导致未使用命中计划的问题，并补 HTTP 回归测试。
- **本地验证（2026-12-19，镜头切分更新后）**：`go test ./internal/oneclick -count=1` 通过（52.3 秒），覆盖命中解析、镜头切分计划（一镜到底保持整段、多镜头按切点拆分、短镜头合并、超 30 秒均衡拆分、不可行分组回退、最多 12 段、旧 `CREATIVE_EDIT_SEGMENT_SECONDS` 不影响一镜到底）、`spans`+`shot_cuts` 缓存复用、报价/确认/执行/补跑流程、异步 Seedance 请求与轮询（成功、`failed/expired/cancelled`、`errors` 非空、`content.video_url` 缺失、网络/5xx 不确定）、命中片段 HTTP 报价共享计划及真实 ffmpeg 时间线合成（保留非命中原片画面与原频率音轨、精确总时长）；`TestQwenEditHitDetectorDetectsShotCutsAndPlansByShot` 用真实 ffmpeg 合成 12 秒三镜头视频（白/黑/白，各 4 秒）检出切点 `[4,8]` 并规划为 `[0,4)`、`[4,8)`、`[8,12)`；`TestEditHitFlowSplitsAtShotCutsButKeepsOneTakeWhole` 覆盖报价、执行、合并全链路。`go build ./...`、`go vet` 与 `gofmt` 通过；前端定向测试 7 pass / 0 fail、`bunx tsc --noEmit` 通过。以本地 29 秒样片运行当前 FFmpeg 镜头切点检测得到整秒切点 `[7,10,15,17,19,21,23,25,27]`；结合此前真实 Qwen4 抽帧命中 `[{0,15},{27,29}]` 与短片段扩展（`[25,29)`），当前规划为 `[0,7)`、`[7,15)`、`[25,29)`（25–29 秒一镜到底保持整段），不再按固定时长均分。此前真实 Qwen4 抽帧测试耗时约 11.17 秒；由于缓存版本升至 v2，下次本地/线上报价会重新执行抽帧与镜头检测，本次镜头切分改动后未再调用真实 Qwen4，也未确认/提交付费编辑任务。
- **前端与文档**：`web/src/services/api/creative-oneclick.ts` 为首次报价请求设置 180 秒超时（视觉分析可能较长）；`docs/content/docs/backend/http-api.mdx`、`backend-database.mdx`、`overview/features.mdx`、`docs/handoff/operations.md` 已同步命中片段流程、异步协议与 `creative_edit_hit_plans` 表。
- **生产状态**：2026-12-19 已随分支合并部署到目标环境（见 1.6）。截至 1.7 的生产验收：目标环境仍未完成 `vision` 阶段验证（阶段配置 `verified=0`，但能力探测接口在 `vision` 不可用时会回退检查已验证的 `general_text` 并返回 `visionConfigured=true`，不能据此认为视觉阶段已就绪），尚未执行生产命中片段编辑任务；`/studio/reference` 与 `/studio/reference/new` 可只读打开。后续线上使用前需先在管理后台完成 `vision` 阶段验证，并确认报价接口反向代理读超时覆盖前端 180 秒视觉分析等待。

### 1.6 分支合并与生产部署（2026-12-19）

- **合并内容**：当前分支合并 `llhfire/fix-timeline-export-404`（时间线导出 404 修复、时间线归档与渲染）与 `llhfire/fix-douyin-share-link`（达人带货商品解析、Brief 提炼、分镜/槽位/AI 植入方案编辑与只读分享预览），并保留本分支 3 套自适应方向、文档摘要/一段式口播稿/发布文案/证书位置与参考广告按镜头命中片段编辑。冲突合并时保留两分支的 DTO、模型、API 类型、导出与页面能力；分享页与导出文案格式兼容两套测试。
- **验证**：`go test ./internal/commerce -count=1` 通过（0.5s）；`go test ./internal/creativepreview -run '^TestCommerce' -count=1` 通过（36.6s，含 Plan/Storyboard/Hooks、槽位生成、分析与渲染、分享生命周期与公开页）；`go test ./internal/oneclick` 与此前定向测试见 1.5；`bun test test/creative-commerce.test.ts test/creative-commerce-plan.test.ts` 21 pass / 0 fail；`bunx tsc --noEmit`、`bun run lint`、`bun run build` 通过；`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`git diff --check` 通过。`internal/creativepreview` 全包测试因 PBKDF2 登录夹具较慢，在 90 秒短超时下未跑完，未作为失败/通过依据；修改涉及的 commerce 定向集合已完整通过。
- **生产部署**：重启前只读核对无 `queued`/`running`/`submitting` 活跃一键任务（`creative_oneclick_jobs` 当前仅 `cancelled`/`completed`/`failed`/`needs_attention`，`creative_canvas_tasks` 无活跃任务）；备份 unit、旧二进制与 `accounts.sqlite`、`media-import.sqlite`、`canvas-tasks.sqlite`、`canvas/open_ai_canvas.db` 在线快照至私有目录，四库 `PRAGMA quick_check` 均为 `ok`。服务端用离线 Go 缓存编译当前 HEAD 的 `cmd/creative-preview`，组装新发布目录 `20261219-hit-edit-merge`（含新 `web/dist`、现有 `agent-host`/`plugin-packages` 与更新后的操作描述 fixture），切换 unit 后重启；`systemctl is-active` 为 `active`，日志显示一键队列 worker 已启用。
- **部署后冒烟**：本地与公开入口 `/api/health/live`、`/api/health/ready` 均返回 200，`checks.database=true`；新表 `creative_edit_hit_plans` 已创建；公开 `/commerce-share.js`、`/commerce-share.css` 与 `/s/commerce/<invalid>` 分享页路由可达（200）；未登录 `/api/admin/overview` 后续 1.7 复核返回 401 `unauthenticated`。生产仍待配置/验证 `vision` 阶段并用真实账号执行命中片段编辑；登录态前端全链路验收见 1.7。

### 1.7 合并后生产全链路测试（2026-12-19，Pi + WebMCP 多子代理并行）

- **方式与边界**：在目标环境当前发布 `20261219-hit-edit-merge` 上，并行启动 6 个 Pi CLI 子代理（`pi --print`，独立 `--agent-dir`、独立 headless Chrome + Chrome DevTools MCP 实验性 WebMCP 工具，并排除写文件工具避免改动仓库）执行自动化回归、生产 API/路由烟测、时间线导出与带货全流程验收。测试使用既有管理员账号登录生产公开入口，新建并删除隔离测试项目；未提交付费视频/图像/语音/成片/一键任务，仅带货方案生成调用 1 次 `general_text` 模型（qwen-flash），以及时间线上传本地 29 秒样片（13 MB、720×1280、30fps）。凭据、Cookie 与完整分享令牌未写入文档。

| 子任务 | 结果 |
| --- | --- |
| Pi 前端回归与门禁 | PASS：`bun test test/creative-commerce-plan.test.ts test/creative-commerce.test.ts test/creative-commerce-bridge.test.ts` 37 pass / 0 fail（313 expect）；时间线归档/一等/持久化/往返 5 个测试文件 27 pass / 0 fail（122 expect）；`bunx tsc --noEmit` 通过；`structure-budget`、`deadcode-budget`、`audit-public-docs` 三项门禁通过。 |
| Pi 后端回归 | PASS：`go test ./internal/commerce -count=1`、`go test ./internal/creativepreview -run '^TestCommerce' -count=1`（约 54 秒）、`go test ./internal/oneclick -count=1`（约 44 秒）、`go test ./internal/timelinesources -count=1` 通过（`timelinearchive` 无测试文件）。 |
| Pi 生产 API 烟测 | 12/12 功能检查 PASS：健康探针 `live/ready` 200 且 `checks.database=true`；`/api/auth/config` 为 `invite_only`、企业入驻开启、仅账号登录开启、`phoneSms/wechat=false`、`defaultBonusCredits=0`；未登录 `/api/admin/overview` 与 `/api/commerce/projects` 401；公开分享页 `<invalid>` 返回 200 壳（CSP、`X-Frame-Options: DENY`、`noindex,nofollow`），`/commerce-share.js` 与 `/commerce-share.css` 200（27082/12513 字节），公开分享 API 无效令牌 404 `share_not_found`，根路径 200 登录页。低风险发现：响应暴露 `Server: nginx/1.24.0 (Ubuntu)` 版本信息。 |
| Pi + WebMCP 生产路由烟测 | PASS：登录后 `/canvas`、`/studio/commerce`、`/studio/reference`、`/tasks`、`/library`、`/credits` 渲染正常；`/admin` 跳转 `/admin/analytics`，`/admin/users`、`/admin/orgs`、`/admin/pricing`、`/admin/promotions`、`/admin/tasks`、`/admin/models`、`/admin/audits` 全部可打开且接口 200；`/api/oneclick/jobs/capabilities` 可用项全 true，`/api/commerce/capabilities` 全 true；缺少 `X-Creative-Workspace-Id` 返回 409 `workspace_session_changed`。未登录 `/api/oneclick/jobs/capabilities` 返回纯文本「请先登录」而非 JSON 信封（格式不一致）。 |
| Pi + WebMCP 时间线导出/归档/持久化 | PASS：新建隔离画布并在时间线上传本地样片（`POST /api/resources` 200、`PUT /api/assets/...` 200、Range 读取 206，片段显示 00:29.0、3 轨）；两次 `POST /api/timeline/renders` 200，任务约 10.1–10.8 秒成功，输出约 9.88 MB / 29 秒 MP4，提示「成片导出完成」，无 404；`POST /api/timeline/archives` 200，约 2 秒完成并提示素材包约 13 MB，下载走 `/api/tasks/{id}/archive`；保存时间线（`POST /api/ops/canvas.document.patch`，`fields.timeline` version=2）后刷新仍保留片段/轨道；测试画布已删除，原有 5 个画布保留。`/studio/reference` 与 `/studio/reference/new` 可只读打开，无 JS 错误，显示 3 条历史任务，无未验证提示，未上传或报价。 |
| Pi + WebMCP 带货全流程 | 大部分 PASS，存在阻塞项：旧「未识别到有效的抖音分享链接或商品 ID」未复现（链接识别已修复）；生产 `parse-goods` 两次在 11–17 秒返回 502 `goods_fetch_failed`，商品标题/价格/图片/SKU 未入库。手动 Brief 正文保存成功，但点击生成方案返回 `goods_required`（「请先解析商品信息后再生成脚本方案」），页面无手工商品入口，降级路径无法进入阶段二；测试子代理仅以同源登录会话向测试项目注入最小商品字段后继续。生成方案成功：显示 `briefDigest`，3 套版本（实用场景向 41 秒/7 镜/7 槽/1 AI；性价比机制向 40 秒/6/6/1；对比测评向 45 秒/6/6/1），`summary`、约 163 字 `oralScript`、5 条 `publishCopies`、3 个必提/3 个可选话题、`videoSlots` 与每版本 1 个 AI 植入及提示词完整；`certificateNote` 字段存在（食品类目内容为空）且可编辑。修改口播稿、第 1 镜证书位置与 AI 提示词并保存后刷新均保留；预览、复制打印稿、TXT/MD 导出、分享链接生成成功；匿名打开 `/s/commerce/<token>` 可看 3 套版本、商品、口播、分镜、槽位与 AI 植入，页面源码不含账号邮箱、工作区/项目 ID、内部路径或接口路径；撤销分享后公开 API 404。阶段 3/4 可只读打开，阶段 3 显示「阶段 1 尚未入库商品主图；解析商品后即可点选作为画中画。」；测试项目已删除。 |

**本轮发现的待处理项（本次文档更新未修复代码）**

- **高/中**：① 生产 `parse-goods` 返回 502 `goods_fetch_failed`（数据库已有 TikHub/JustOneAPI 外部配置，需运营核对上游连通性、Token 与出口网络）；② 仅手动 Brief 无商品时 `generate-plan` 必返回 `goods_required` 且界面无手工商品兜底，阶段一降级路径不可用；③ 任务提醒横幅（「1 个任务待核对，3 个任务失败」）覆盖阶段二底部主按钮「选定该版本并进入镜头编排」，点击被拦截，关闭横幅后恢复；④ 生产 `vision` 阶段验证状态仍为 `verified=0`，但能力探测接口回退检查已验证的 `general_text` 并返回 `visionConfigured=true`，容易误判为视觉阶段可用；参考广告命中片段报价仍要求 `vision` 阶段实际验证通过。
- **低**：① `certificateNote` 可保存但未在方案预览与公开分享页展示；② 登录后多个页面请求 `GET /api/assets`（含分页参数）返回 404 纯文本，另有 `/api/ops/external-writes?canvasId=...`、`/api/skills/market/publish-plans`、`/api/web/media/quota`、`/api/canvas-projects/<id>` 等 404——属于 `creative-preview` 路由覆盖缺口，不是时间线导出回归；③ `/studio/reference` 首次导航空白超过 10 秒，刷新后约 7.5 秒渲染；④ 表单字段缺少 `id`/`name`（带货页约 140 处 a11y 警告）；⑤ 反向代理暴露 nginx 版本与发行版信息；⑥ 未登录 `/api/oneclick/jobs/capabilities` 返回 `text/plain`，与其他接口 JSON 信封不一致；⑦ 阶段三只读提示依赖商品主图入库，商品解析失败时无法点选画中画。
- **未覆盖的验证**：真实付费参考广告命中片段编辑、带货 `generate-slot`/`render` 付费链路、`vision` 阶段验证、移动端 H5 真机视觉、企业入驻/邀请码/推广员/积分流水写入操作、短信/微信/电商回调、画布图文音视频付费生成。
- **测试残留**：时间线测试上传资源 `1fa97594440d429750d7beb02e28d64e`、两次渲染输出资源 `7f7e53fec49bca6919372c00ac0626d9`/`771c6a88564323388c049c57f3bc4387` 与任务 `3a91340919b538253b15af37bc3317a1`（归档）、`3aad5d454891dba4b362266bbf6e7512`/`c0982aa2e9244b0d0804a50c1a40749c`（渲染）保留在生产存储中，需要清理时按这些运行时 ID 核对（非访问凭据）；带货与画布测试项目已删除。

### 1.8 带货修复版部署与公网验证（2026-12-19）

- **发布**使用当前工作区的构建清单，版本为 `20261219-commerce-efe2f2ced930`。应用机核对 1,954 个文件的 SHA-256 后离线编译。保留上一版、服务配置、密钥目录和运行数据备份，四个 SQLite 快照的 `quick_check` 均通过。重启前后任务状态统计和历史待核账记录一致，一键 worker 启动成功。
- **公网验证**通过。存活与就绪探针均返回 200，数据库检查通过。入口、带货、工具箱、参考广告和布局共 7 个脚本及样式文件与构建产物一致。未登录访问管理、带货项目和一键能力接口均返回 401，失效分享接口返回 404。WebMCP 在 1200 和 375 像素宽度下核对登录跳转，在 375 像素宽度下核对失效分享提示，均无横向溢出。
- **登录态 WebMCP 验收**使用独立生产测试项目。抖音短链解析失败后，仅填写 Brief，确认没有商品或商品 ID。生成方案请求约 89 秒返回 200，得到口播稿和 3 套脚本。任务提醒保持显示时，1200 和 375 像素宽度下主按钮中心均可点击。375 像素宽度下选定版本并进入镜头编排，刷新后仍有 6 个镜头。无商品主图时保留画中画缺图提示。测试项目已删除，复查返回 404，退出后项目接口返回 401。仅执行一次脚本生成，未提交图片、视频或成片任务。
- **商品解析仍未通过**。样例抖音短链约 17 秒后返回 502，页面提示手填。服务端脱敏日志指向 TikHub 请求失败。应用机对同一接口的两次无凭据探测均能解析域名，但 TCP 建连超时，未取得 HTTP 鉴权结果。同期 JustOneAPI 主页可达，商品详情接口及余额未核验。下一步核对应用机到 TikHub 的 HTTPS 出口连通性，再复测短链与商品主图入库。
- **模型状态显示通过**。工具箱和带货能力接口均返回 `visionConfigured=false`，工具箱返回 `scriptBreakdownConfigured=true`，字幕与剧本拆解页提示会尝试使用通用文本模型。视觉阶段尚未验证，未实测图片理解。

### 1.9 商城商品与视频挂车分流（2026-12-19）

- **样例核对**。在本机和生产应用机读取两条短链的跳转地址。1.8 中触发 TikHub 超时的是视频分享链接，商城文档的样例跳转到带商品 ID 的详情页。
- **真实商品查询**。在生产应用机用本次发布代码运行独立只读检查，通过正式配置读取 JustOneAPI，未提供 TikHub 凭据。返回商品 ID 与跳转一致，有标题、店铺、价格、11 个 SKU、主图、6 张商品图和 6 张详情图，结果完整。未写入生产素材库，未验证商品图在生产环境的下载、存储和页面回显。视频挂车仍依赖 TikHub，前次连接超时尚未解决。
- **服务和浏览器**。版本 `20261219-mall-01bd6b2423ed` 切换前保留上一版并校验四库备份。切换后服务、数据库和一键 worker 正常，公网 8 个静态文件与发布产物一致。WebMCP 登录验证模型配置页的供应商说明、带货页面和无效短链，实测约 0.4 秒返回 400，提示重新分享商品或直接输入商品 ID。测试项目删除后复查 404，退出登录后项目接口返回 401。

### 1.10 商品保存与重新打开（2026-12-19）

- 在正式带货工作台新建项目，提交一次商城商品短链，解析接口约 4 秒返回 200。项目保留了原分享文案、商品 ID、标题、店铺、价格、11 个 SKU、6 张商品图和 6 张详情图的来源信息，其中 5 张商品图已导入素材库。按需求保留该项目。
- 旧界面重新打开时商品卡片能显示，分享文案和未手填档案的商品名称却为空。前端修复版 `20261219-product-ba0438ec4a46` 用项目记录回填，保留用户已保存的商品名称。发布前核对四库备份并保留旧静态资源，后端程序未变。
- 服务重启后，WebMCP 在桌面端从带货列表进入原项目，并在 375 像素宽度下复查。链接、名称与商品信息恢复，已入库的 5 张图片均加载成功，重新打开没有再次调用商品解析接口。

### 1.11 参考广告视觉阶段（2026-12-19）

生产通过现有百炼渠道绑定 `vision` 到 `qwen4-max`。后台目录校验已通过，WebMCP 刷新后确认「图片识别」显示已验证，工具箱和带货能力接口均返回 `visionConfigured=true`。

在生产应用机使用只读配置和当前版本的 `QwenEditHitDetector`，对 6 秒合成视频进行抽帧识别。中央方块在 1 至 5 秒为红色，其余时间为蓝色。仅要求定位红色方块，实际命中区间为 `[1, 5)`，耗时约 3 秒。未使用用户素材，未提交视频编辑或生成任务。后续真实制作结果见 1.12。

### 1.12 参考广告编辑与提示词优化（2026-12-19）

- 在发布优化入口前用通用文本阶段起草指令，人工核对原片及参考包装图后，线上视觉阶段识别出 0–15、27–29 秒。按镜头和最短 4 秒限制，实际编辑 0–7、7–15、25–29 秒。三段同秒提交，全部完成并合并，账务状态已结算。原有待核对任务未变。当前线上单进程仅有一个一键制作 worker，同一账号最多 5 个排队或运行中项目，一个项目最多同时编辑 3 个片段。
- 下载成片核对，时长 29 秒，720×1280、30 fps，AAC 双声道 44.1 kHz，原片与成片反相混音平均残差约 −43.5 dB。15–25 秒原片与合成画面 SSIM 约 0.979。主体礼盒替换成功，部分同款次要礼盒仍是旧包装，字幕、开场构图、开盒和结尾切点有变化。后续应重点复核短镜头扩展带来的非目标画面变化。
- 新版本通过 WebMCP 验证原片加一张参考图的两阶段优化、保留原稿、采用后继续修改和首次报价时间预览。390 像素宽页面无横向溢出，报价弹窗取消后没有再次制作。线上 FFmpeg 4.4 不支持 `-fps_mode`，定时抽帧改由 fps 滤镜直接控制，场景抽帧使用 `-vsync vfr`。抽样编号与实际帧号无关，优化接口已移除原片抽样序号并校验意外帧号。
- 发布 `20261219-prompt-011d496de0be` 前核对一键队列和画布无活跃任务，备份服务配置、旧程序及四个 SQLite 快照，完成完整性和健康检查，切换前后任务计数与历史预留一致。未更改并发配置。
- 前端定向测试 15 项、构建和 lint 通过。后端按包串行复核参考广告报价、命中分析、提示词优化及关键帧抽取通过。结构预算、死代码和公开文档检查通过。全量 `go test ./...` 未通过，多个包达到 10 分钟超时，桌面更新流程有测试失败，本机 FFmpeg 缺少字幕滤镜导致字幕渲染测试失败。

### 1.13 参考广告按帧回贴与复核（2026-12-19）

- 目标环境已部署按帧回贴、命中区间外音画隔离、可选全长遮罩和校正片、合并前逐段视觉抽查、仅剩免费合成时替换校正素材的入口。WebMCP 核对过桌面和窄屏新建页及任务详情入口。后台视频生成与视频编辑都绑定标准版，视觉阶段保留 Qwen4 Max。
- 真实 946 帧原片提交了三段视频编辑。首次提交的整秒范围包含部分相邻镜头，随后上线的送模隔离已在真实原片上验证边缘定帧与区间外静音。原始候选存在跨镜头改写和礼盒重复，视觉抽查拦截。更新校正素材后复用三个已完成步骤，未重新提交视频生成，第三段复核通过，前两段仍被标记漏改。未出线上合成成片，不能宣称真实感验收通过。
- 本地跟踪校正版的视频帧时间戳、音频包时间戳及音频内容和原片一致。贴图在转动、遮挡和反光处仍有局限。后续重点评估自然镜头独立编辑与短样验收，区分送模分段、真实镜头、要保留的原片区间和额外补帧。

## 2. 可重复检查命令（无付费）

### 2.1 后端（Go 1.26）

在仓库根目录执行：

```bash
cd backend
go test ./...
go test -race ./...
go vet ./...
go build -o "<BUILD_ROOT>/creative-preview" ./cmd/creative-preview
go build -o "<BUILD_ROOT>/media-worker" ./cmd/media-worker
```

按改动范围可缩小到目标包（例如 `go test -race ./internal/creativepreview ./internal/creativestudio ./internal/commerce ./internal/mediatools`）；涉及迁移、资源、任务、权限或账本时至少运行对应包与 `-race`。测试不访问真实模型时不需要上游凭据；若测试使用临时 SQLite/模拟上游，不要连接生产库或真实 TOS 桶。

### 2.2 前端（Bun + Vite）

```bash
cd web
bun install --frozen-lockfile
bun run typecheck
bun run lint
bun run build
bun run test
# 定向测试示例
bun test test/<target>.test.ts
```

- `bun run lint` 是项目 ESLint 门禁（含禁用 AntD `Empty` 与静态 `Modal.confirm` 的规则），不是样式或格式审查。
- `bun run build` 会先执行 `tsc --noEmit` 再执行 `vite build`；构建产物位于 `web/dist`（或按需复制到固定 `-canvas-dist` 目录，见 [operations.md](operations.md)）。
- 前端测试遵循真实行为断言；不要为测试读取 `src/` 源码文本做字符串断言。

### 2.3 仓库门禁

```bash
node scripts/structure-budget.mjs
node scripts/deadcode-budget.mjs
./scripts/audit-public-docs.sh
```

- 修改 `backend/` 时同时运行死代码预算；修改公开文档、根目录说明或 `AGENTS.md` 时运行公开文档审计（该脚本同时扫描 `docs/` 的禁用模式与 Markdown 相对链接）。
- 大改动或周期清理后可用 `node scripts/structure-budget.mjs --hotspots 7` 查看高频修补热点，再按规则收紧基线。

### 2.4 本机预览冒烟（使用测试数据与隔离目录）

准备独立 `<DATA_ROOT>`、标记文件、已存在的 `accounts.sqlite`、测试用 `.settings-key` 与私有 `tos.env`；不要指向生产数据。按 [README.md](README.md) 与 [operations.md](operations.md) 启动（先不开启 `-oneclick-worker`），至少核对：

- 未登录访问 `/` 显示登录/注册页；管理员登录后跳转 `/canvas`；错误密码/禁用账号/踢下线返回预期错误；非管理员访问 `/admin/*` 返回 403。
- `/api/workspace/bootstrap`、`/api/web/model-config` 返回预期结构；对 `/api/web/model-config` 写请求与 `/api/ai/custom*` 返回 403 `managed_models_only`。
- `/admin/analytics`、`users`、`orgs`、`pricing`、`promotions`、`tasks`、`models`、`audits` 八个页面可打开；注册模式、邀请码、企业席位、积分幂等操作可用。
- 画布打开/保存、素材上传/读回、任务创建/取消/重试、`/api/tasks/:id/text-events` SSE 游标续传；带货解析（无真实 Token 时按配置缺失报错）、工具箱能力探测与任务提交（使用测试素材与模拟/已验证测试模型）。
- `/api/operations/metrics` 仅管理员可读，且请求携带正确的 `X-Creative-Workspace-Id`。
- 在明暗双主题、窄窗口与桌面宽度下检查关键弹窗、抽屉、滚动与焦点；浏览器自动化不能替代人工确认视觉与真实交互。

## 3. 历史时点验收记录

以下为早期隔离副本/演练留下的证据，不代表当前版本已全部重新验收；状态或限制已变化处已注明。

| 项目 | 历史证据及限制 |
| --- | --- |
| 账号与隔离 | 两个测试账号的画布、TOS 资源、运营权限隔离 HTTP 检查；一键任务与历史导入另有归属、重放与 race 测试。最终部署仍需多账号全链路验收。 |
| 四类一键制作 | 按真实会话记录，产品口播、两镜短剧有成功生成记录（产品口播使用已有首帧；短剧为控成本使用两个短分镜并清空对白）；参考广告上游失败，不能宣称参考广告或四类制作均已稳定通过。后续界面与参数有演进，需在目标配置下复验。 |
| 参考原片编辑 | 历史单次真实 `edit` 上游返回 `chat_stream_incomplete`，按原任务取回仍失败、未重新创建；该限制说明上限取决于上游能力与稳定性，不可宣称已稳定。当前分支的一键参考广告编辑已改为命中片段异步任务合同（见 1.5 与 [operations.md](operations.md) 4.3），不再走同步 `/v1/videos/generations`：服务端用 ffprobe 校验原片 4–180 秒/比例/整秒条件与参考音频合计 ≤15 秒，`vision` 阶段识别命中片段并缓存到 `creative_edit_hit_plans`，仅命中片段以 `POST /contents/generations/tasks`（`omni_reference_task_type=edit`、`content` 数组、`duration=-1`、`ratio=adaptive`、`resolution=720p`、派生 `Idempotency-Key`）异步提交并轮询 `GET /contents/generations/tasks/{id}`，成功需 `status=succeeded`、`errors` 为空且 `content.video_url` 非空，未命中片段保留原片并由本地时间线合成恢复原音轨与总时长。本地隔离测试 `internal/oneclick` 覆盖异步请求体、引用归属校验、失败不确定与结果保存；该改动已随 2026-12-19 合并发布部署（1.6/1.7）；旧短分段并行编辑已真实付费验证（1.4），命中片段异步协议尚未在生产完成 `vision` 阶段验证与真实付费验收。 |
| 配音与口型 | Qwen 配音做过单项真实音频生成与回读；MediaKit 口型当前仅注册协议，需运营配置有效凭据与验证后方可使用，不能视为已验收。 |
| 历史与素材 | 历史摘要/详情在独立副本重复导入；错误与日志解密逐字段对照源快照，接口仅展示过滤后的安全内容。部分旧媒体文件与 TOS 对象有大小/哈希校验，不代表全部历史数据逐字段验收。 |
| 旧画布交接 | 隔离环境通过 WebMCP/浏览器完成打开旧画布、选择与交接；验证了旧节点保留、新节点追加和 `video` 元素出现，未把实际解码播放帧作为已验收项。 |
| 数据保护 | 某次预览更新前确认无运行中任务并备份；更新前后表摘要一致、三库 `quick_check` 正常、密钥未变。该比较只覆盖当时窗口与当时库，不替代上线前按 [operations.md](operations.md) 重新备份。 |

## 4. 上线前必须完成的外部事项

1. **生产入口与部署对接**
   - 仓库 `deploy/Dockerfile.api` / `deploy/creative-preview-entrypoint.sh` / `deploy/docker-compose.prod.yml` 已切换到 `cmd/creative-preview`（`-prod`、PostgreSQL、`web/dist` 与 `agent-host` 打包、`/data` 持久卷标记、`.settings-key` 只读挂载、0600 TOS 配置文件、`/api/health/live|ready` 健康检查）。本地已完成 `docker compose config` 与 `sh -n` 检查，但 Docker daemon 未运行，**仓库 Compose 模板尚未实际构建镜像或启动容器**。阶段五、阶段六与 2026-12-19 合并发布已通过独立发布包部署到目标环境，基础冒烟与登录态浏览器验收见 1.3/1.6/1.7；若后续切换为 Compose 部署，仍须在具备 Docker 的环境完成镜像构建与容器健康检查，并验证 `-prod`、HTTPS、Caddy 转发、SSE 不缓冲、既有数据卷/密钥可解密与完整登录/任务流程。
   - 明确 `MEDIA_WORKER_API_URL` 的取舍：当前 Go API 未调用独立 media-worker HTTP API，工具箱/带货 FFmpeg 在 API 进程内运行；若要在生产把转码/字幕重活隔离到 worker，需要先补齐客户端接入并验证，否则不要让编排中的 `media-worker` 造成「已生效」的误判。

2. **外部凭据、模型与费用**
   - 在目标网络（大陆云服务器）实际验证每个上游模型端点、协议适配和阶段验证；模型验证与实际调用都依赖外部网络，本机测试不代表生产可达。
   - 由运营配置并验证全部使用的阶段模型（文本、视觉、图像、视频、语音、语音转写、视频编辑、口型等）与 20 个业务场景价格；确认供应商计费、积分换算、毛利与退款策略，禁止以测试零积分价格上线。
   - 准备并验证私有 TOS 桶、对象生命周期、读签名有效期与权限；在离线渠道交付 TikHub / JustOneAPI Token（后台加密配置或环境变量回退）、飞书公开文档访问策略、可选 ASR 配置（优先 `voice_transcribe` 阶段，或 `CREATIVE_ASR_*` 回退）。
   - 首个管理员没有公开 CLI/HTTP 初始化入口：通过离线账号库恢复或一次性内部工具调用 `BootstrapAdmin`（登录验证后立即移除工具），不得向公网暴露初始化路径。

3. **真实环境功能与安全验收**
   - 生产 HTTPS 域名/DNS/证书、`-prod` 启动、Cookie Secure 属性、CORS/Origin、`X-Creative-Workspace-Id` 会话变化 409、跨站与禁用账号行为。
   - 2026-12-19 已通过 Pi + WebMCP 多子代理在生产完成登录、主要工作区与管理员页面路由渲染、时间线导出/归档/持久化、带货脚本编辑/导出/分享/撤销链路（见 1.7）；生产 `vision` 阶段后续验证见 1.11。仍未覆盖真实付费视频编辑、短信/微信/电商回调、企业入驻/邀请码/推广员/积分流水写入操作与移动端 H5 真机视觉验收。
   - 原生视频生成与取回全链路：真实上游成功后产物落 TOS、可播放、刷新后仍在；服务重启后保留外部任务 ID 的「继续取回」不重复扣费；管理员取消/重试/预算 `inflight` 行为符合 [operations.md](operations.md)。
   - 备份与回滚演练：停写一致备份、`PRAGMA quick_check` / PostgreSQL `pg_dump` 校验、在隔离环境恢复数据库 + `.settings-key` + 画布 SQLite + TOS 对象，确认历史模型密文、账号、任务和画布可读；保留原现场不覆盖。
   - 兼容性：macOS 本机可能缺少 FFmpeg `libass` 导致带货字幕自动降级（`BurnedSubs=false`）；生产必须使用带 `subtitles` 滤镜与 Noto CJK 的镜像并通过字幕/拼接/转场实际成片验收。
   - 历史未闭环项（参考广告上游失败、参考原片编辑上游失败、口型协议缺生产凭据、部分旧媒体与历史字段未逐字段比对、旧画布交接未验证实际解码播放帧）在对应供应商权限与配置就绪后单独验收；未完成前不得在面向用户的产品文案或运营承诺中宣称已通过。Pi + WebMCP 的生产浏览器验收范围见 1.7。

4. **运行保障**
   - `/api/operations/metrics` 是进程内计数且随重启归零；上线前仍需接入外部监控、日志留存/告警、容量与并发评估、故障转移演练。
   - 当前 `cmd/creative-preview` 是本机单进程组合服务（即使使用 PostgreSQL，画布文档库仍是本地 `<DATA_ROOT>/canvas/open_ai_canvas.db`，模型密钥是本地文件）；多实例水平扩展、高可用与画布库共享需要单独设计与验证，不能仅靠 Compose 多副本宣称已支持。
   - 许可口径：本项目已获商业合规授权，第三方开源侧车许可边界详见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。上线前仍建议按实际镜像/模型权重核对第三方声明与部署清单。

### 公网模型接入核验

- 应用服务按模型目录核验结果发布文字模型；画布文字任务按所选目录项解析服务端渠道，未验证或不存在的选择不会静默回退到其他模型。模型目录核验不提交生成任务，不能作为计费额度、实际生成质量或协议全链路的验收结果。
- 视频阶段通过接入服务器限制来源的固定 HTTPS 转发访问供应商，默认模型已通过目录验证；画布下载支持逐次校验的安全跳转，并有隔离测试，这不代表已完成实际视频生成和下载验收。文生图阶段使用公网渠道，通过一次真实生图及结果下载验证并已发布；该渠道的模型目录为空，验证依据是实际生成而非目录。图像编辑阶段通过一次独立真实编辑及结果下载验证；上游结果可能改动蒙版外内容，服务端会在保存前按蒙版合成以保留未选择区域。 局部重绘蒙版直接从 data URL 转为二进制上传，避免受页面连接策略拦截；上传失败会在编辑器中展示原因。视觉阶段仍未验证。


## 5. WebMCP 与浏览器验证约束

- 当前仓库没有 WebMCP 产品路由、服务端宿主或前端入口；WebMCP 在本项目中只属于**隔离验收环境中的工具/浏览器自动化**（实验性接口，受 Modern Web Guidance / Origin Trial 类约束），不代表任何生产浏览器、普通用户环境或产品对普通用户提供 WebMCP 能力。
- 历史隔离 WebMCP 演练只覆盖打开旧画布、选择与交接、旧节点保留、新节点追加及 `video` 元素出现，未验证实际解码播放帧、连续播放或音画同步。此前最新时间线开发中曾违规使用 Playwright，相关新建 Playwright 测试与工具已删除；2026-12-19 已改用 Pi CLI + Chrome DevTools MCP 实验性 WebMCP 工具在独立 headless Chrome 中并行完成生产验收（见 1.7），覆盖登录、主要工作区/管理员页面路由渲染、时间线导出/归档/持久化与带货方案编辑/导出/分享/撤销；**仍未验证实际解码播放帧、连续播放、音画同步、移动端 H5 真机视觉或真实付费模型生成**，不能把该结果外推到未覆盖的付费链路与设备。
- 自动化与内置助手的当前正式路径是本地 `cmd/beeftv`（CLI/MCP）、`backend/internal/operations/` 操作注册与 `/api/assistant/*`，不是 WebMCP；新增能力须同步操作描述符与技能说明（见 [architecture.md](architecture.md) 与 `AGENTS.md`）。
- 本文 1.7 为 2026-12-19 当前发布 `20261219-hit-edit-merge` 的生产验证记录；其余本地源码/定向测试结论仅针对对应时点代码。后续新改动上线前需在目标环境重新完成部署、模型、TOS、任务取回、计费与浏览器验收，并保留真实运行记录。
