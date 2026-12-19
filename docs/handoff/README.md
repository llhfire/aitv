# BeefTV 创意 SaaS 工作台：源码与运维交接

本项目是以 BeefTV 为基础的 **商用 AI 创作 + 达人带货 SaaS 工作台**，包含独立创意工作台（`/studio/*`、`/tasks`、`/library`）、运营管理后台（`/admin/*`）、双轨账号与邀请码注册、模型渠道/目录/分阶段定价、达人带货四阶段工作台、创作工具箱，以及 PostgreSQL + Caddy + Media Worker 的生产部署编排。已提交基线为 `main` 分支 commit `4cfbdea8`；交接时本地工作区还包含本轮**未提交**改动（见 [changes.md](changes.md) 阶段五）。时间线空白上传与助手 `directMedia` 等本轮新入口仅在本地源码，尚未部署；此前一部分改动（Sub2API 视频协议、画布角色修复、模型绑定与生产 HTTPS 入口）已在目标服务器部署，并有配置启用及真实口播/短剧运行成功记录，目标环境实际版本仍须核对。

- 代码仓库：<REPO_URL>（或使用本地 `git remote`），分支 `main`；`4cfbdea8` 及之前提交已推送到远端，本轮改动仍在本地工作区。
- 运行数据（数据库备份、`.settings-key`、TOS 凭据、模型上游密钥、第三方 Token 等）不在 Git 中，须通过离线安全渠道交接（见下文清单）。
- 许可口径：本项目已获商业合规授权，第三方开源侧车许可边界详见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。
- 本文档不记录任何本机私有路径、真实密钥、个人姓名、内部账号或机器专属信息；统一使用 `<DATA_ROOT>`、`<REPO_ROOT>`、`creative.localhost`、`example.com` 等占位。

## 文档地图

| 文档 | 内容 |
| --- | --- |
| [README.md](README.md) | 定位、文档索引、Day-1 启动、离线交接材料清单（本文） |
| [architecture.md](architecture.md) | 总体架构图、技术栈、目录与依赖方向、功能入口、安全架构 |
| [operations.md](operations.md) | 本机开发/预览参数、数据文件与备份、升级与静态资源热替换、生产速查、故障恢复 |
| [admin-and-accounts.md](admin-and-accounts.md) | 个人/企业双轨账号、角色、积分池与配额、注册模式与邀请码、`/admin/*` 七个页面、前后台模型隔离 |
| [commerce-and-toolbox.md](commerce-and-toolbox.md) | 达人带货四阶段流程、抖音选品两步链路与缓存、飞书文档权限降级、创作工具箱四项能力与 ASR、FFmpeg 字幕差异 |
| [validation.md](validation.md) | 可重复验证命令、最近一次基线结论、上线前仍需外部完成的项 |
| [changes.md](changes.md) | 分阶段里程碑（含真实能力边界与已知限制） |
| [migration.md](migration.md) | 历史导入原则与演练记录，以及本地多 SQLite 到生产统一 PostgreSQL 的迁移步骤与注意事项 |
| [`deploy/README.md`](../../deploy/README.md) | 生产部署：Caddy HTTPS、PostgreSQL 16、Media Worker（libass + Noto CJK）、可选开源侧车、环境变量与备份回滚 |

公开专题文档（细节合同以源码与这些专题为准）：

- 功能与代码地图：[功能概览](../content/docs/overview/features.mdx)、[代码地图](../content/docs/backend/code-map.mdx)、[功能与许可范围](../content/docs/overview/licensing.mdx)
- 后端与数据：[HTTP API](../content/docs/backend/http-api.mdx)、[后端数据库](../content/docs/backend/backend-database.mdx)、[本地开发](../content/docs/backend/local-development.mdx)、[任务运行时稳定性](../content/docs/backend/task-runtime-stability.mdx)、[生成失败归类](../content/docs/backend/generation-errors.mdx)、[视频模型合同](../content/docs/backend/video-model-contracts.mdx)
- 插件与第三方协议：[第三方 API 总览](../content/docs/plugins/third-party-api.mdx)
- 仓库根说明：[README](../../README.md)、[快速开始](../../QUICKSTART.md)、[第三方声明](../../THIRD_PARTY_NOTICES.md)、[LICENSE](../../LICENSE)

## 本轮工作区改动速览（本地未提交源码）

以下为交接时本地工作区已存在、尚未提交推送的改动；行为结论以当前源码与对应测试用例路径为准，其中时间线空白上传等新入口**尚未部署**，不代表目标环境已包含这些本地改动或已完成生产验收；此前已部署部分与目标环境实际版本须另行核对。完整规则与边界见 [architecture.md](architecture.md) 对应小节与 [changes.md](changes.md) 阶段五。

- **时间线视频轨空白处上传**：点击时间线空白处会记录目标视频轨与时刻并显示可聚焦的原生上传按钮；上传完成后按该轨道/时刻插入片段；与已有片段重叠时复用 `findNearestAvailablePlacement` 的最近可用位置策略，不覆盖已有片段（`web/src/components/canvas/canvas-timeline-tracks.tsx`、`web/src/components/canvas/use-timeline-track-video-upload.tsx`、`web/src/lib/timeline/timeline-media-insertion.ts`、`web/src/lib/timeline/timeline-placement.ts`）。
- **异步上下文**：上传结果只在同一弹窗打开状态与画布/项目/节点上下文内回写；关闭弹窗、切换画布/节点或取消选择会清理目标并丢弃过期结果；上传失败只报错、不产生片段（`web/src/components/canvas/use-timeline-track-video-upload.tsx`、`web/src/components/canvas/use-timeline-dialog-hydration.ts`）。跨请求身份绑定在 `web/src/services/api/request.ts` 标签页内存中维护，画布 SSE 仅在目标为同源 `/api/` 时附带该绑定，401/403/409 视为断连（`web/src/services/canvas-external-writes.ts`）。
- **直连媒体与 Agent 资源校验**：`directMedia` 仅接受规范化 `resource:<资源ID>` 且属于当前用户、已就绪的资源；助手/外部 Agent 的时间线操作执行严格画布成员与素材关联校验，但接受已保存的直连媒体上传片段（其合成 `nodeId` 不要求是画布节点）；渲染任务路径允许尚未进入画布文档的已归属直连媒体（`backend/internal/timelinesources/resolve.go`、`backend/internal/operations/canvas_timeline.go`、`backend/internal/operations/canvas_deliver.go`、`backend/internal/operations/canvas_render.go`、`backend/internal/task/timeline_sources.go`）。
- **模型协议显式 sub2api 与回退**：`video_generate`/`video_edit` 阶段只能显式声明 `videoProtocol: "sub2api"`；字段省略仅在「同模型且同规范化端点」的同一绑定时沿用旧声明，切换模型或端点即回退为空（旧行为），显式 `""` 清除声明；裸站点根仅在该声明下提升为 `/api/v3`；模型目录探测优先 `/v1/models`，同源 404 时回退 `/api/v3/models`（`backend/internal/protocol/sub2api_video.go`、`backend/internal/creativestudio/model_stages.go`、`backend/internal/oneclick/sub2api_video.go`、`backend/internal/creativepreview/canvas_tasks_media.go`）。
- **参考广告「编辑原视频」同步合同**：`ad-reference` 编辑模式走同步 `POST /v1/videos/generations`（`omni_reference_task_type=edit`、`content` 数组（文本 + 唯一原视频 `video_url`，可选 `image_url`/`audio_url` 参考图/音频）），要求 `video_edit` 阶段为 `video_protocol=sub2api` 的 Seedance 2.5 系列；服务端用 ffprobe 校验原片 4–30 秒/比例/整秒条件与参考音频合计 ≤15 秒，成功下载保存后以资源 ID 作为步骤外部标识供恢复取回；前端允许原片独编辑并可选参考图/音频（`backend/internal/oneclick/edit_source_probe.go`、`seedance.go`、`web/src/pages/creative/ad-reference-studio.tsx`）。
- **WebMCP 限定**：仓库源码没有 WebMCP 路由或宿主；历史 WebMCP 仅作为隔离验收环境中的工具记录在 [validation.md](validation.md)，不是当前产品入口或线上能力；现有自动化入口为 `cmd/beeftv`（CLI/MCP）、Go 操作注册与 `/api/assistant/*`。
- **两条不同组合路径**：`backend/cmd/creative-preview` 是当前唯一组合 `internal/creativepreview` 的 SaaS 路径；主仓官方本地应用（`cmd/desktop` 单用户工作区、`cmd/server` 通用服务端、`cmd/beeftv` 本地 CLI/MCP）不组合 `internal/creativepreview`，账号、数据目录与模型配置路径不同，不能把一方部署当作另一方已上线（见 [architecture.md](architecture.md)）。

## Day-1 快速开始

### 1. 环境前置

| 依赖 | 要求 | 说明 |
| --- | --- | --- |
| Go | 1.26（以 `backend/go.mod` 为准） | `creative-preview`、`media-worker`、`server` 统一使用 |
| Bun | 与 `web/bun.lock` 匹配 | 前端安装、测试、构建；仓库不使用 pnpm/npm 锁文件 |
| Node.js | 22+（生产镜像用 Node 24） | 内置 `agent-host/` 的 pi SDK 运行时 |
| FFmpeg / ffprobe | 建议完整版；字幕烧录需 `subtitles` 或 `ass` 滤镜与中文字体 | macOS 本地缺少 libass 时带货字幕自动降级为不烧录（`BurnedSubs=false`）；生产由 `Dockerfile.media-worker` 提供 libass9 + `fonts-noto-cjk` |
| PostgreSQL 16 | 可选，仅生产/验收 `-database-url` 时使用 | 本地单机预览默认 SQLite |
| Docker Compose | 可选，仅生产部署/侧车 | 见 [`deploy/README.md`](../../deploy/README.md) |

### 2. 克隆与构建

```bash
git clone <REPO_URL>
cd aitv

# 前端构建
cd web
bun install --frozen-lockfile
bun run build

# 后端构建（产物放在仓库外或按需指定构建目录）
cd ../backend
go build -o "<BUILD_ROOT>/creative-preview" ./cmd/creative-preview
go build -o "<BUILD_ROOT>/media-worker" ./cmd/media-worker
```

### 3. 准备数据目录与配置

`creative-preview` 的本地预览模式有严格的数据目录约束：

- `<DATA_ROOT>` 必须是**已存在的绝对路径、非符号链接目录**，且包含标记文件 `.creative-preview-only`，内容必须严格为一行 `creative-preview-v1`。
- SQLite 模式还要求 `<DATA_ROOT>/accounts.sqlite` 是**已存在的普通文件（非符号链接）**，服务不会自动创建空账号库。
- 指定 `-tos-env-file` 时，还要求 `<DATA_ROOT>/media-import.sqlite` 已存在；`-oneclick` 必须同时配置 TOS 与 `-tos-env-file`。
- 私有 TOS 配置文件必须是绝对路径的普通文件（非符号链接），权限不得对组或其他用户开放，例如 `chmod 600`。字段为 `TOS_BUCKET`、`TOS_REGION`、`TOS_ENDPOINT`、`TOS_ACCESS_KEY_ID`、`TOS_SECRET_ACCESS_KEY`；禁止提交或打印值。
- 模型渠道密钥、外部接口 Token 等加密数据使用工作区密钥 `<DATA_ROOT>/model-keys/.settings-key`（32 字节原始二进制，权限 `0600`）。**已有数据必须交接并恢复原密钥**；丢失或替换后历史密文无法解密。全新空目录会在首次加密写入时生成新密钥，但不应在没有备份的情况下让程序覆盖已有部署的密钥。

### 4. 首次管理员初始化（重要）

当前仓库**没有公开的 HTTP 注册管理员入口，也没有独立的首次管理员 CLI**；`creativestudio.Store.BootstrapAdmin(ctx, username, password)` 只在空账号表时创建首个 `admin` 账号（写入 `creative_bootstrap_guard` 防重复）。因此首次上线按以下任一方式：

1. **推荐**：直接从离线交接包恢复既有账号库（SQLite 的 `accounts.sqlite` 或生产 PostgreSQL 备份），沿用已存在的管理员账号。
2. **全新环境**：由接手开发者在模块内写一个**一次性内部工具**，打开目标数据库（`creativestudio.NewStore(db)`，先 `Migrate()`）并调用 `BootstrapAdmin`，密码至少 12 位；登录验证后立即删除该工具，**不要**把初始化能力暴露为公网路由。全新 PostgreSQL 模式同样需要这一步。

管理员创建后，登录入口为站点根路径 `/`（未登录时显示内置的登录/注册页）；登录成功且已挂载前端时自动跳转 `/canvas`。管理员侧栏会出现「运营后台」，或直接访问 `/admin`（默认进入 `/admin/analytics`），在「企业与邀请码」中签发邀请码、创建用户/企业并配置模型与定价。

### 5. 启动本机预览（SQLite）

```bash
"<BUILD_ROOT>/creative-preview" \
  -root "<DATA_ROOT>" \
  -host creative.localhost -port 8894 \
  -origin "http://creative.localhost:8894" \
  -canvas-dist "<REPO_ROOT>/web/dist" \
  -tos-env-file "<PRIVATE_CONFIG_DIR>/tos.env" \
  -oneclick
```

- 非生产模式 `-host` 只能是 `localhost`、回环 IP 或单标签小写 `.localhost` 主机名（如 `creative.localhost`）；默认监听 `127.0.0.1`。
- 示例**没有**加 `-oneclick-worker`，因此只挂载一键任务 API/页面、不自动消费队列；确认模型阶段已验证、价格已配置、待执行任务清单无异常后再单独开启 worker（或用 `cmd/media-worker` 队列模式）。
- 浏览器访问 `http://creative.localhost:8894/` 登录，登录后进入工作区；运营后台 `http://creative.localhost:8894/admin`。
- 启动前先备份数据目录和 `.settings-key`；启动会执行数据库自动迁移（`AutoMigrate`）。

### 6. 首次运行验证清单

- [ ] `GET /` 返回登录页；登录后 `GET /api/workspace/bootstrap` 返回当前账户与 `profile=web`。
- [ ] 管理员可进入 `/admin/analytics`、`/admin/users`、`/admin/orgs`、`/admin/pricing`、`/admin/tasks`、`/admin/models`、`/admin/audits`，非管理员访问 `/admin` 返回 403。
- [ ] `/api/web/model-config` 返回平台托管模型（单渠道 `creative-managed`），浏览器本地不保存上游密钥；普通用户无法写模型配置。
- [ ] 在 `/admin/models` 配置并验证至少文本/图像/视频等阶段模型（按业务需要），完成「上游渠道池 → 平台模型池 → 业务阶段路由 → 业务阶段验证」。
- [ ] 用管理员签发邀请码，验证注册、登录、积分记录与用户禁用/启用。
- [ ] 上传一个素材并读回；如启用带货/工具箱/一键制作，验证 TOS 配置、FFmpeg 能力与对应接口。
- [ ] 运行 `./scripts/audit-public-docs.sh`、`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs` 全部通过。

## 上线前必须由离线渠道交付的材料

Git 仓库不包含任何运行数据或凭据。正式交接/上线前，请通过加密介质或受控密钥库离线交付：

| 材料 | 说明 |
| --- | --- |
| 生产/预览数据库备份 | PostgreSQL `pg_dump --format=custom` 归档或一致停机后的 SQLite 备份（`accounts.sqlite`、`media-import.sqlite`、`canvas/open_ai_canvas.db`、`canvas-tasks.sqlite`），附 `PRAGMA quick_check` / 恢复校验记录 |
| 工作区密钥 | `.settings-key`（32 字节原始二进制；`creative-preview` 为 `<DATA_ROOT>/model-keys/.settings-key`），必须与对应数据库成对保管 |
| TOS 配置与凭据 | 私有 TOS 配置文件/environment：bucket、region、endpoint、AccessKey ID、SecretAccessKey，以及对象存储桶内已有对象/清单 |
| 模型上游 API Key | 各上游渠道密钥、平台模型与阶段路由的导出说明；数据库里的渠道密文必须配合原 `.settings-key` 才能解密 |
| 抖音选品 Token | TikHub Token 与 JustOneAPI Token（可在运营后台「模型配置 → 外部数据接口」加密保存，或作为 `TIKHUB_TOKEN` / `JUSTONE_TOKEN` 环境变量回退） |
| 语音转写配置 | 已验证的 `voice_transcribe` 阶段模型（推荐），或可选的回退环境变量 `CREATIVE_ASR_ENDPOINT` / `CREATIVE_ASR_API_KEY` / `CREATIVE_ASR_MODEL` |
| 域名与 HTTPS 证书 | 正式域名、DNS 解析、Caddy 自动签发所需 80/443 可达性证明，或自定义证书 |
| 运维账号与权限 | 服务器、数据库、对象存储、域名/DNS、监控告警、飞书应用（若使用文档导入）等最小权限账号清单与应急联系人 |
| 初始管理员与邀请码 | 管理员用户名、强密码交付方式，以及首批企业/个人邀请码签发策略 |

**不要**把上述材料写入 Git、工单正文或聊天记录。详细部署参数与安全边界见 [`deploy/README.md`](../../deploy/README.md)；文档之间有冲突时，以当前源码、运行结果和最新配置为准。
