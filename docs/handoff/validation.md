# 状态、验证命令与上线前待办

本文区分三类信息：① 当前可重复执行的检查命令与最近一次已验证基线；② 历史时点验收记录；③ 正式上线前仍需在目标环境完成的外部事项。测试与演练结果只代表对应代码与数据的那个时点，不替代生产环境验收；若环境变化或命令失败，应如实记录新的结果。

## 1. 历史交接基线与本次工作区核对

### 1.0 历史交接基线（时点记录，未在本次全量复跑）

下表为交接整理时留下的时点记录，**不代表当前工作区或最新时间线功能已全量通过**；本轮实现验证与本次文档修改说明见 1.1。真实付费模型、外网 TOS、目标服务器和最新时间线浏览器交互均未由本节证明。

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
| 浏览器验证 | 开发过程中曾使用 Playwright 做浏览器验证，违反本项目规定的 WebMCP 浏览器验证方式；随后已删除新建的 Playwright 测试及工具。**WebMCP 未能验证最新时间线功能，因此不能宣称浏览器验收通过。** |

说明：

- 上述 Go 定向通过、前端时间线定向通过、构建与 lint 通过是上一轮实现后的验证记录；更早的失败命令（包括较早的前端定向失败）不作为最新最终测试结果，本次文档修改也未复跑这些测试。
- 本次文档修改没有运行业务测试、没有做浏览器验收、没有进行线上复核；文档中所有“通过/失败/已部署”均须按对应时点与范围理解，不代表本次修改后的新验证结果。

此前较早的检查记录（非本轮最终验证结果，保留供追溯）：

- 公开文档审计与仓库门禁：本次文档修改后已重新执行 `./scripts/audit-public-docs.sh`、`node scripts/structure-budget.mjs`、`git diff --check -- docs/handoff`，均通过；死代码预算（`node scripts/deadcode-budget.mjs`）此前整理文档时曾记录通过，本次最终未复跑。
- 较早的后端定向测试曾记录 `internal/creativepreview`、`internal/creativestudio`、`internal/oneclick` 中 Sub2API/协议/续查相关用例通过；较早的多包命令曾因 `internal/protocol` 缺少 `*.beeftv-plugin` 归档失败并在后续包超时。这些均不作为最新最终全量结果。
- 较早一次前端定向命令曾记录 34 通过、1 失败（`timeline-ui.browser.test.ts` 中「CanvasTimelineDialog 桌面端预览和轨道可交互，能定位播放头并分割片段」因找不到「播放预览」按钮超时）；该结果不是上一轮时间线实现后的最终验证结果，本次文档修改未复跑，仅作为历史记录保留。

本轮已验证/已知的实现范围（对应源码与上述定向测试）：

- **Sub2API 视频协议与三条独立策略**：`video_protocol=sub2api` 的异步生成（纯图片/含音视频）时长、比例、分辨率与参数校验，与旧 Seedance/画布视频 4–15（参考广告含音视频 4–30）策略分开；一键参考广告「编辑原视频」另按新版同步 `POST /v1/videos/generations` 合同执行：原片 4–30 秒/支持比例、仅原片且 ≤15 秒可保留毫秒时长、超过 15 秒或带参考素材须整秒、参考音频合计 ≤15 秒，报价与提交前均由 ffprobe 真实探测，且仅允许绑定 `video_protocol=sub2api` 的 Seedance 2.5 系列 `video_edit` 阶段。旧任务的 `upstream_stage=video_edit` 续查按编辑阶段恢复；特定纯图 4 秒等非法请求在发送前拒绝且不创建 provider 调用。具体合同见 [operations.md](operations.md) 4.3 与源码；这些是源码与本地隔离测试结论，不代表目标服务器实际网络/供应商可用。
- **幂等与已知任务续查**：一键任务保留安全上游任务 ID，`RetryKnownResults`/重复恢复只查询原任务不再次 POST；未知提交被拒绝；画布失败视频带外部 ID 时可 `recover` 轮询原任务不重提；这些由定向测试覆盖，但未做真实付费/重启后的生产演练。
- **失败安全呈现与计费**：本地只保留白名单安全错误码/脱敏文案；`needs_attention` 保留预算 `reserved`/`inflight` 且不自动退款或重提；画布任务自身无积分账本。测试覆盖安全摘要与账面保留，不代表真实上游账单已核对。
- **局部重绘蒙版、时间线上传与外部写入等最新前端改动**：本轮时间线上传定向测试 5/5 与相关定位/持久化定向测试通过；原有非浏览器定向记录包括蒙版 data URL 上传、画布外部写入 SSE 等。浏览器侧未完成合规的 WebMCP 验证（开发中违规使用 Playwright 且相关新建测试/工具已删除），因此不宣称完整浏览器/真机验收通过。

### 1.2 当前本地运行与线上部署状态（已知信息，非本次在线验证）

- 本机 `creative-preview` 之前从旧隔离工作区数据启动过，启用 TOS 与 `-oneclick`，未开启 `-oneclick-worker`；主机、端口和根目录均为运行时配置，公开文档统一使用 `<HOST>`、`<PORT>`、`<ORIGIN>`、`<DATA_ROOT>` 等占位符，不记录机器地址或私有路径。启动前的备份、插件目录与真实队列核对流程见 [operations.md](operations.md) 1.2.1。
- 按此前部署与交接记录，**Sub2API 协议和生产 HTTPS 入口已经部署**；产品口播、两镜短剧有成功生成记录，参考广告上游失败。以上均为历史时点记录，**本次文档修改未做线上复核**，也未登录或访问生产入口。**不能据此称最新时间线已部署或已完成线上验收**：最新时间线功能仅在本地工作区，尚未部署到服务器入口。仓库 `deploy/` 模板仍以 `cmd/server` 为 API 入口（见第 4 节），但模板现状不等同于线上实际入口，不能仅凭模板否定已部署的创意 SaaS/Sub2API 能力。
- 本机曾启动预览，不代表本次文档修改完成了最新时间线的浏览器验证、真实模型/计费验证或生产部署验证。所有“已发布/已部署”结论均须以目标环境和实际运行结果重新核对。

> 说明：旧记录中「`creative-preview` 仅能回环监听、无法公网部署」已过期。当前 `cmd/creative-preview` 已支持 `-prod`（非回环 HTTPS `-origin`、安全 Cookie、拒绝回环模型/Fake-IP 开关）与 `-database-url` PostgreSQL 模式；仓库 `deploy/` 现有生产模板仍以 `cmd/server` 为 API 入口，与已部署的生产 HTTPS 入口需分开核对。正式切换或新增部署前须按 [operations.md](operations.md) 与 [`deploy/README.md`](../../deploy/README.md) 完成入口对接和部署验证。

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
- `/admin/analytics`、`users`、`orgs`、`pricing`、`tasks`、`models`、`audits` 七个页面可打开；注册模式、邀请码、企业席位、积分幂等操作可用。
- 画布打开/保存、素材上传/读回、任务创建/取消/重试、`/api/tasks/:id/text-events` SSE 游标续传；带货解析（无真实 Token 时按配置缺失报错）、工具箱能力探测与任务提交（使用测试素材与模拟/已验证测试模型）。
- `/api/operations/metrics` 仅管理员可读，且请求携带正确的 `X-Creative-Workspace-Id`。
- 在明暗双主题、窄窗口与桌面宽度下检查关键弹窗、抽屉、滚动与焦点；浏览器自动化不能替代人工确认视觉与真实交互。

## 3. 历史时点验收记录

以下为早期隔离副本/演练留下的证据，不代表当前版本已全部重新验收；状态或限制已变化处已注明。

| 项目 | 历史证据及限制 |
| --- | --- |
| 账号与隔离 | 两个测试账号的画布、TOS 资源、运营权限隔离 HTTP 检查；一键任务与历史导入另有归属、重放与 race 测试。最终部署仍需多账号全链路验收。 |
| 四类一键制作 | 按真实会话记录，产品口播、两镜短剧有成功生成记录（产品口播使用已有首帧；短剧为控成本使用两个短分镜并清空对白）；参考广告上游失败，不能宣称参考广告或四类制作均已稳定通过。后续界面与参数有演进，需在目标配置下复验。 |
| 参考原片编辑 | 历史单次真实 `edit` 上游返回 `chat_stream_incomplete`，按原任务取回仍失败、未重新创建；该限制说明上限取决于上游能力与稳定性，不可宣称已稳定。当前一键参考广告编辑已按新版《视频编辑使用文档》改为同步 `POST /v1/videos/generations`（`omni_reference_task_type=edit`、`content` 数组：文本 + 唯一原视频 `video_url`，可选 `image_url`/`audio_url` 参考图片/音频；Sub2API 网关对 `omni_reference_task_type=edit` 不接受 `reference_media`，会返回 400），服务端用 ffprobe 校验原片 4–30 秒/比例/整秒条件与参考音频合计 ≤15 秒，报价与提交前均执行；成功成片经严格判据保存后以资源 ID 作为步骤标识，恢复取回不重复提交。本地隔离测试 `internal/oneclick` 覆盖同步请求体、引用归属校验、失败不确定与结果保存；未调用真实付费上游验证，上线前须在目标模型配置下另做单次真实编辑验收并核对计费。 |
| 配音与口型 | Qwen 配音做过单项真实音频生成与回读；MediaKit 口型当前仅注册协议，需运营配置有效凭据与验证后方可使用，不能视为已验收。 |
| 历史与素材 | 历史摘要/详情在独立副本重复导入；错误与日志解密逐字段对照源快照，接口仅展示过滤后的安全内容。部分旧媒体文件与 TOS 对象有大小/哈希校验，不代表全部历史数据逐字段验收。 |
| 旧画布交接 | 隔离环境通过 WebMCP/浏览器完成打开旧画布、选择与交接；验证了旧节点保留、新节点追加和 `video` 元素出现，未把实际解码播放帧作为已验收项。 |
| 数据保护 | 某次预览更新前确认无运行中任务并备份；更新前后表摘要一致、三库 `quick_check` 正常、密钥未变。该比较只覆盖当时窗口与当时库，不替代上线前按 [operations.md](operations.md) 重新备份。 |

## 4. 上线前必须完成的外部事项

1. **生产入口与部署对接**
   - 仓库内 `deploy/Dockerfile.api` / `deploy/docker-compose.prod.yml` 仍启动 `cmd/server`，不包含 `/admin/*`、`/api/admin/*`、`/api/commerce/*`、`/api/creative-tools/*`。这是仓库模板现状，不等同于线上实际部署；此前 Sub2API 协议和生产 HTTPS 入口已经部署，本次文档修改未做线上复核。若使用这些模板交付完整创意 SaaS，需将生产入口切换到 `cmd/creative-preview`（或明确仅部署 `cmd/server` 的 BeefTV 能力），并调整镜像构建、`web/dist` 挂载、永久数据目录、`-root` 标记与 `.settings-key` 路径，验证 `-prod`、HTTPS、Caddy 转发与 SSE 不缓冲。**最新时间线功能尚未部署到生产入口，上线前需单独完成部署与线上验收。**
   - 明确 `MEDIA_WORKER_API_URL` 的取舍：当前 Go API 未调用独立 media-worker HTTP API，工具箱/带货 FFmpeg 在 API 进程内运行；若要在生产把转码/字幕重活隔离到 worker，需要先补齐客户端接入并验证，否则不要让编排中的 `media-worker` 造成「已生效」的误判。

2. **外部凭据、模型与费用**
   - 在目标网络（大陆云服务器）实际验证每个上游模型端点、协议适配和阶段验证；模型验证与实际调用都依赖外部网络，本机测试不代表生产可达。
   - 由运营配置并验证全部使用的阶段模型（文本、视觉、图像、视频、语音、语音转写、视频编辑、口型等）与 20 个业务场景价格；确认供应商计费、积分换算、毛利与退款策略，禁止以测试零积分价格上线。
   - 准备并验证私有 TOS 桶、对象生命周期、读签名有效期与权限；在离线渠道交付 TikHub / JustOneAPI Token（后台加密配置或环境变量回退）、飞书公开文档访问策略、可选 ASR 配置（优先 `voice_transcribe` 阶段，或 `CREATIVE_ASR_*` 回退）。
   - 首个管理员没有公开 CLI/HTTP 初始化入口：通过离线账号库恢复或一次性内部工具调用 `BootstrapAdmin`（登录验证后立即移除工具），不得向公网暴露初始化路径。

3. **真实环境功能与安全验收**
   - 生产 HTTPS 域名/DNS/证书、`-prod` 启动、Cookie Secure 属性、CORS/Origin、`X-Creative-Workspace-Id` 会话变化 409、跨站与禁用账号行为。
   - 浏览器真机/真实网络完成：登录与注册（`invite_only` / `open` / `admin_only`）、邀请码核销与企业席位、管理员全页面、带货四阶段真实解析/脚本/分镜/渲染、工具箱四项能力与提示词广场、素材上传与读回、历史作品与画布恢复。
   - 原生视频生成与取回全链路：真实上游成功后产物落 TOS、可播放、刷新后仍在；服务重启后保留外部任务 ID 的「继续取回」不重复扣费；管理员取消/重试/预算 `inflight` 行为符合 [operations.md](operations.md)。
   - 备份与回滚演练：停写一致备份、`PRAGMA quick_check` / PostgreSQL `pg_dump` 校验、在隔离环境恢复数据库 + `.settings-key` + 画布 SQLite + TOS 对象，确认历史模型密文、账号、任务和画布可读；保留原现场不覆盖。
   - 兼容性：macOS 本机可能缺少 FFmpeg `libass` 导致带货字幕自动降级（`BurnedSubs=false`）；生产必须使用带 `subtitles` 滤镜与 Noto CJK 的镜像并通过字幕/拼接/转场实际成片验收。
   - 历史未闭环项（参考广告上游失败、参考原片编辑上游失败、口型协议缺生产凭据、部分旧媒体与历史字段未逐字段比对、旧 WebMCP 验证仅限隔离工具）在对应供应商权限与配置就绪后单独验收；未完成前不得在面向用户的产品文案或运营承诺中宣称已通过。

4. **运行保障**
   - `/api/operations/metrics` 是进程内计数且随重启归零；上线前仍需接入外部监控、日志留存/告警、容量与并发评估、故障转移演练。
   - 当前 `cmd/creative-preview` 是本机单进程组合服务（即使使用 PostgreSQL，画布文档库仍是本地 `<DATA_ROOT>/canvas/open_ai_canvas.db`，模型密钥是本地文件）；多实例水平扩展、高可用与画布库共享需要单独设计与验证，不能仅靠 Compose 多副本宣称已支持。
   - 许可口径：本项目已获商业合规授权，第三方开源侧车许可边界详见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。上线前仍建议按实际镜像/模型权重核对第三方声明与部署清单。

### 公网模型接入核验

- 应用服务按模型目录核验结果发布文字模型；画布文字任务按所选目录项解析服务端渠道，未验证或不存在的选择不会静默回退到其他模型。模型目录核验不提交生成任务，不能作为计费额度、实际生成质量或协议全链路的验收结果。
- 视频阶段通过接入服务器限制来源的固定 HTTPS 转发访问供应商，默认模型已通过目录验证；画布下载支持逐次校验的安全跳转，并有隔离测试，这不代表已完成实际视频生成和下载验收。文生图阶段使用公网渠道，通过一次真实生图及结果下载验证并已发布；该渠道的模型目录为空，验证依据是实际生成而非目录。图像编辑阶段通过一次独立真实编辑及结果下载验证；上游结果可能改动蒙版外内容，服务端会在保存前按蒙版合成以保留未选择区域。 局部重绘蒙版直接从 data URL 转为二进制上传，避免受页面连接策略拦截；上传失败会在编辑器中展示原因。视觉阶段仍未验证。


## 5. WebMCP 与浏览器验证约束

- 当前仓库没有 WebMCP 产品路由、服务端宿主或前端入口；历史交接中的 WebMCP 记录只属于**隔离验收环境中的工具/浏览器自动化**：当时使用实验性接口并受 Modern Web Guidance / Origin Trial 类约束，仅安装在隔离副本中，不代表任何生产浏览器、普通用户环境或最新工作区已支持/通过。
- 历史隔离 WebMCP 演练只覆盖打开旧画布、选择与交接、旧节点保留、新节点追加及 `video` 元素出现；**未验证实际解码播放帧、连续播放、音画同步或最新时间线交互**。最新时间线功能开发过程中曾使用 Playwright 验证，违反本项目 WebMCP 约束，相关新建 Playwright 测试与工具随后已删除；**WebMCP 未能验证最新时间线功能**。此前较早一次 `timeline-ui.browser.test.ts` 失败记录不是本轮最终结果且本次文档修改未复跑。因此不能宣称浏览器验证通过，也不能将隔离 WebMCP 结果外推到最新时间线、Sub2API 视频协议或生产入口。
- 自动化与内置助手的当前正式路径是本地 `cmd/beeftv`（CLI/MCP）、`backend/internal/operations/` 操作注册与 `/api/assistant/*`，不是 WebMCP；新增能力须同步操作描述符与技能说明（见 [architecture.md](architecture.md) 与 `AGENTS.md`）。
- 本文所有本地源码/定向测试结论仅针对当前工作区代码；服务器入口此前已部署的 Sub2API 协议与生产 HTTPS 入口，与本地尚未部署的最新时间线必须分开看待。本次文档修改未做线上复核；最新时间线上线前需在目标环境重新完成部署、模型、TOS、任务取回、计费与 WebMCP/浏览器验收，并保留真实运行记录。
