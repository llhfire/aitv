# BeefTV 创意 SaaS 工作台交接入口

**本次交接以本地 `main` 为准。** 三份开发工作区的代码已经合并，业务代码基线为 `fd82ec0d`，交接文档随后提交。此版本未推送、未发布。远端旧版、历史线上验收、当前源码和隔离实验分别记录。接手时请使用本次交付的 Git 包或本地 `main`，不要仅克隆旧远端。

本项目面向创意制作、达人带货和运营管理。SaaS 服务从 `backend/cmd/creative-preview` 启动，画布、助手、素材库和多轨时间线共用 BeefTV 能力。根目录快速开始主要面向通用工作台。接管本项目请先读本目录。

## 接手顺序

1. **负责人**先读[接管清单](takeover.md)，确定代码、数据、账号、授权和运维的移交人，逐项留存证据。线上账务未决项须另行保密交接。
2. **研发**按[合并验收记录](integration.md)复跑无付费检查，再读[一键复刻与视频处理](production-flow.md)和[架构图](architecture.md)。本机先关闭队列消费。
3. **测试与产品**对照[功能清单](feature-inventory.md)和[未验收能力](acceptance.md)。逐项记录版本、素材、费用、预期、实测和结论。
4. **运维**先确认实际部署拓扑，再核对[备份与恢复](operations.md)、[迁移](migration.md)和[部署模板](../../deploy/README.md)。恢复到隔离环境后才评估切换。

> 重点风险是视觉复核收到响应但尚未保存时进程退出。已生成的片段可能存在，任务历史却不完整。此时禁止批量重排或以超时为由重提。先查原回执和账务，详见[异常处理](production-flow.md)。

- 运行数据（数据库备份、`.settings-key`、TOS 凭据、模型上游密钥、第三方 Token 等）不在 Git 中，须通过离线安全渠道交接（见下文清单）。
- 商业授权与素材使用范围须由移交双方核对书面凭据。第三方开源侧车说明见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。
- 本文档不记录任何本机私有路径、真实密钥、个人姓名、内部账号或机器专属信息；统一使用 `<DATA_ROOT>`、`<REPO_ROOT>`、`creative.localhost`、`example.com` 等占位。

## 文档地图

| 文档 | 内容 |
| --- | --- |
| [README.md](README.md) | 定位、文档索引、Day-1 启动、离线交接材料清单（本文） |
| [architecture.md](architecture.md) | 总体架构图、技术栈、目录与依赖方向、功能入口、安全架构 |
| [operations.md](operations.md) | 本机开发/预览参数、数据文件与备份、升级与静态资源热替换、生产速查、故障恢复 |
| [admin-and-accounts.md](admin-and-accounts.md) | 个人/企业双轨账号、平台角色（user/admin/promoter）、积分池与配额、注册模式与邀请码、企业入驻申请、`/admin/*` 八个页面、推广归属分配、前后台模型隔离 |
| [commerce-and-toolbox.md](commerce-and-toolbox.md) | 达人带货四阶段流程、抖音商城商品、视频挂车解析与缓存、飞书文档权限降级、创作工具箱四项能力与 ASR、FFmpeg 字幕差异 |
| [validation.md](validation.md) | 可重复验证命令、上一版登录态验收（1.7）、带货修复版部署与公网验证（1.8）、商城商品与视频挂车分流（1.9）、待复验事项 |
| [changes.md](changes.md) | 分阶段里程碑（含真实能力边界与已知限制） |
| [migration.md](migration.md) | 历史导入原则与演练记录，以及本地多 SQLite 到生产统一 PostgreSQL 的迁移步骤与注意事项 |
| [`deploy/README.md`](../../deploy/README.md) | 生产部署：Caddy HTTPS、PostgreSQL 16、Media Worker（libass + Noto CJK）、可选开源侧车、环境变量与备份回滚 |

公开专题文档（细节合同以源码与这些专题为准）：

- 功能与代码地图：[功能概览](../content/docs/overview/features.mdx)、[代码地图](../content/docs/backend/code-map.mdx)、[功能与许可范围](../content/docs/overview/licensing.mdx)
- 后端与数据：[HTTP API](../content/docs/backend/http-api.mdx)、[后端数据库](../content/docs/backend/backend-database.mdx)、[本地开发](../content/docs/backend/local-development.mdx)、[任务运行时稳定性](../content/docs/backend/task-runtime-stability.mdx)、[生成失败归类](../content/docs/backend/generation-errors.mdx)、[视频模型合同](../content/docs/backend/video-model-contracts.mdx)
- 插件与第三方协议：[第三方 API 总览](../content/docs/plugins/third-party-api.mdx)
- 仓库根说明：[README](../../README.md)、[快速开始](../../QUICKSTART.md)、[第三方声明](../../THIRD_PARTY_NOTICES.md)、[LICENSE](../../LICENSE)

## 历史发布记录

以下小节保留早期里程碑。当时的发布结论只适用于当时运行的版本。

### 阶段六改动速览（已提交并部署）

以下为阶段六已提交改动；行为结论以当前源码与对应测试用例为准。该批改动已推送到远端并在 2026-12-19 更新至目标环境，后续合并发布与生产验收见 [validation.md](validation.md) 1.3/1.6/1.7。完整规则与边界见 [architecture.md](architecture.md) 对应小节与 [changes.md](changes.md) 阶段六。

- **移动端 H5 壳与响应式流程**：`≤767px` 展示底部五栏导航（`WorkspaceMobileBottomNav`），平台登录/注册页和带货四阶段支持窄屏（阶段 4 在移动端隐藏并提示「请在电脑端打开进行剪辑」）；提词器与素材按钮适配触控尺寸，成片/分享支持复制分享链接与长按保存提示（`web/src/components/layout/workspace-mobile-bottom-nav.tsx`、`web/src/hooks/use-media-query.ts`、`web/src/pages/creative/creative-commerce.tsx`）。
- **登录/注册页企业入驻与登录方式诚实占位**：服务端渲染登录/注册页新增「企业入驻」标签与申请表单（公司/联系人/电话/邮箱/说明），提交后进入 `/admin/orgs` 的「企业入驻申请」待审核；登录方式标签读取 `/api/auth/config` 的 `loginMethods`，当前仅开启账号password，手机短信验证码与微信扫码明确标注「暂未开通」而不伪造流程（`backend/internal/creativestudio/enterprise_applications.go`、`backend/internal/creativepreview/enterprise_api.go`、`backend/internal/creativepreview/ui/`）。
- **企业入驻审核**：管理员在 `/admin/orgs → 企业入驻申请` 查看、搜索、通过或驳回；通过时在事务内创建活跃企业组织与指定企业成员邀请码（`org_member`，席位上限即邀请码次数），驳回写审核备注与审计。
- **推广员角色与数据隔离**：平台角色扩展为 `admin | user | promoter`，管理员可在用户管理调整平台角色；`/promoter` 工作台只读取当前登录推广员自己的推广商品与关联视频数量，接口固定从会话取账号、拒绝任何客户端传入的推广员 ID；`/admin/promotions` 提供推广归属分配（增删查与按推广员筛选）。线索/成交/GMV 在电商回调接入前明确返回 `pending_integration` 占位（`backend/internal/creativestudio/promotions.go`、`backend/internal/creativepreview/promoter_api.go`）。
- **积分流水**：`GET /api/credits/ledger` 与 `/credits` 页面展示当前账号自己的积分变动流水（余额、增减、原因、时间、分页），不接受目标账号参数。
- **带货脚本与移动 H5**：脚本方案新增 `summary`、`oral_script`（单段口播稿）、`publish_copies`（恰好 5 条发布文案）、`topics.required/optional` 与逐镜 `certificate_note`；默认按商品类别自适应生成 3 个差异方向（美妆默认机制/养肤/遮瑕等），支持复制与导出 TXT/Markdown。
- **任务异常提醒**：工作区顶部壳新增 `TaskAlertToast`，定时汇总 `needs_attention` 与 `failed` 任务数量并给出直达 `/tasks` 的入口，按会话可关闭（`web/src/components/creative/task-alert-toast.tsx`）。
- **组合路径与部署模板现状**：`backend/cmd/creative-preview` 是唯一组合 `internal/creativepreview` 的 SaaS 路径；`deploy/Dockerfile.api`、`deploy/creative-preview-entrypoint.sh` 与 `deploy/docker-compose.prod.yml` 已切换为 `cmd/creative-preview` 生产模板（见 [`deploy/README.md`](../../deploy/README.md)），但仓库 Docker 模板尚未完成本地镜像构建与容器联调；目标环境线上以独立发布包运行 `cmd/creative-preview`（`-prod`），不是通过该 Compose 模板部署；`cmd/server` 仍可独立构建部署。

### 历史合并与生产验证速览（2026-12-19）

- **合并发布 `20261219-hit-edit-merge`**：合并 `llhfire/fix-timeline-export-404`（时间线成片导出 404 修复、素材包归档与渲染）、`llhfire/fix-douyin-share-link`（带货分享链接识别、方案内联编辑/预览/TXT·MD 导出、只读分享页）与本分支的参考广告按镜头命中片段异步编辑/3 套自适应带货方案；详见 [changes.md](changes.md) 对应小节与 [validation.md](validation.md) 1.6。
- **生产全链路测试**：6 个 Pi + WebMCP 子代理并行完成自动化回归、API 烟测、登录态工作区/管理员页面路由渲染、时间线导出/归档/持久化与带货方案生成/编辑/导出/分享/撤销；自动化与核心链路通过，详情、测试残留及待处理项见 [validation.md](validation.md) 1.7 与 [operations.md](operations.md) 3.1/5。
- **该次发布的生产问题**：生产商品解析 502 `goods_fetch_failed`；仅手动 Brief 无商品时 `generate-plan` 返回 `goods_required` 且无手工商品入口；任务提醒横幅遮挡阶段二底部主按钮；`certificateNote` 未在预览/分享展示；登录页面 `GET /api/assets` 等组合层路由 404；生产 `vision` 阶段 `verified=0` 但 `visionConfigured` 因 `general_text` 回退为 true；反向代理暴露 nginx 版本头；`/studio/reference` 首次导航偏慢；表单字段缺少 `id`/`name`。
- **仍未验证**：真实付费参考广告命中片段编辑、带货 `generate-slot`/`render` 付费链路、移动端 H5 真机视觉、企业入驻/邀请码/推广员/积分流水写入操作、短信/微信/电商回调与画布图文音视频付费生成。

### 带货修复版（已部署，手填流程通过线上验收）

带货支持手填 Brief、商品名称或核心卖点后生成脚本。商品解析补充脱敏诊断和失败分类，此前生产测试中的视频分享短链返回 502，实测应用机连接 TikHub 超时。工作区任务提醒改用页面内横幅。视觉阶段验证与工具箱剧本拆解的可用模型分开显示。详见 [带货与工具箱](commerce-and-toolbox.md) 和 [运维排查](operations.md)。

上一版 `20261219-commerce-efe2f2ced930` 已完成带货流程验收。服务、数据库、静态资源和未登录页面已验证。生产已验证手填 Brief、生成脚本、选择版本、进入镜头编排和刷新恢复。验证范围见 [验证记录](validation.md) 1.8。

### 商城商品查询（当时已部署）

商品查询版 `20261219-product-ba0438ec4a46`。抖音商城商品短链、商品链接和商品 ID 只需 JustOneAPI。视频或笔记中的挂车商品还需 TikHub。无法识别的短链会提示重新分享或输入商品 ID。商品解析成功后会保存到当前项目，重新打开可查看原分享文案、商品名称和已导入图片。真实查询和浏览器测试范围见 [验证记录](validation.md) 1.9、1.10。

### 参考广告视觉阶段

生产「图片识别」已绑定 `qwen4-max`，已通过模型目录验证和合成视频抽帧识别。当前版本 `20261219-prompt-011d496de0be` 已上线编辑提示词优化与报价片段预览。29 秒真实广告制作完成，主体包装有替换，部分镜头与字幕仍有改动。详见 [验证记录](validation.md) 1.11、1.12。

## 首日构建与隔离启动

### 1. 环境前置

| 依赖 | 要求 | 说明 |
| --- | --- | --- |
| Go | 1.26（以 `backend/go.mod` 为准） | `creative-preview`、`media-worker`、`server` 统一使用 |
| Bun | 建议 1.4.2，与部署镜像一致 | 前端与助手安装、测试、构建。Bun 1.3.14 无法读取助手锁文件，勿重写锁文件 |
| Node.js | 22+（生产镜像用 Node 24） | 内置 `agent-host/` 的 pi SDK 运行时 |
| FFmpeg / ffprobe | 建议完整版；字幕烧录需 `subtitles` 或 `ass` 滤镜与中文字体 | macOS 本地缺少 libass 时带货字幕自动降级为不烧录（`BurnedSubs=false`）；生产由 `Dockerfile.media-worker` 提供 libass9 + `fonts-noto-cjk` |
| PostgreSQL 16 | 可选，仅生产/验收 `-database-url` 时使用 | 本地单机预览默认 SQLite |
| Docker Compose | 可选，仅生产部署/侧车 | 见 [`deploy/README.md`](../../deploy/README.md) |

### 2. 克隆与构建

```bash
# 仅在收到离线 Git 包时执行。已有完整本地 main 可从仓库根目录开始。
git clone -b main ./BeefTV-main.bundle aitv
cd aitv
git merge-base --is-ancestor fd82ec0d HEAD
(cd agent-host && bun install --frozen-lockfile)

# 前端构建
cd web
bun install --frozen-lockfile
bun run build

# 后端构建（产物放在仓库外或按需指定构建目录）
cd ../backend
mkdir -p ../.local/bin ../.local/cache/go-build
export GOCACHE="$PWD/../.local/cache/go-build"
export BUILD_ROOT="$PWD/../.local/bin"
go build -o "$BUILD_ROOT/creative-preview" ./cmd/creative-preview
go build -o "$BUILD_ROOT/media-worker" ./cmd/media-worker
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

1. **推荐**：从单独受控移交的备份恢复既有账号库（SQLite 的 `accounts.sqlite` 或 PostgreSQL 备份），先在隔离环境核验原管理员权限。源码交接包不含该备份。
2. **全新环境**：由接手开发者在模块内写一个**一次性内部工具**，打开目标数据库（`creativestudio.NewStore(db)`，先 `Migrate()`）并调用 `BootstrapAdmin`，密码至少 6 位；登录验证后立即删除该工具，**不要**把初始化能力暴露为公网路由。全新 PostgreSQL 模式同样需要这一步。

管理员创建后，登录入口为站点根路径 `/`（未登录时显示内置的登录/注册页）；登录成功且已挂载前端时自动跳转 `/canvas`。管理员侧栏会出现「运营后台」，或直接访问 `/admin`（默认进入 `/admin/analytics`），在「企业与邀请码」中签发邀请码、创建用户/企业并配置模型与定价。

### 5. 启动本机预览（SQLite）

```bash
"$BUILD_ROOT/creative-preview" \
  -root "<DATA_ROOT>" \
  -host creative.localhost -port 8894 \
  -origin "http://creative.localhost:8894" \
  -canvas-dist "<REPO_ROOT>/web/dist" \
  -agent-host-dir "<REPO_ROOT>/agent-host" \
  -tos-env-file "<PRIVATE_CONFIG_DIR>/tos.env" \
  -oneclick
```

- 非生产模式 `-host` 只能是 `localhost`、回环 IP 或单标签小写 `.localhost` 主机名（如 `creative.localhost`）；默认监听 `127.0.0.1`。
- 示例**没有**加 `-oneclick-worker`，因此只挂载一键任务 API/页面、不自动消费队列；确认模型阶段已验证、价格已配置、待执行任务清单无异常后再单独开启 worker（或用 `cmd/media-worker` 队列模式）。
- 浏览器访问 `http://creative.localhost:8894/` 登录，登录后进入工作区；运营后台 `http://creative.localhost:8894/admin`。
- 启动前先备份数据目录和 `.settings-key`；启动会执行数据库自动迁移（`AutoMigrate`）。

### 6. 首次运行验证清单

- [ ] `GET /` 返回登录页；登录后 `GET /api/workspace/bootstrap` 返回当前账户与 `profile=web`。
- [ ] 管理员可进入 `/admin/analytics`、`/admin/users`、`/admin/orgs`（含「企业入驻申请」页签）、`/admin/pricing`、`/admin/promotions`、`/admin/tasks`、`/admin/models`、`/admin/audits`，非管理员访问 `/admin` 返回 403。
- [ ] 普通用户可访问 `/credits` 查看自己的积分流水；推广员可访问 `/promoter` 查看自己的推广商品与数据，普通账号访问 `/promoter` 返回 403。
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
| 抖音选品 Token | 商城商品详情需要 JustOneAPI，视频或笔记挂车解析另需 TikHub（可在运营后台「模型配置 → 外部数据接口」加密保存，或作为 `TIKHUB_TOKEN` / `JUSTONE_TOKEN` 环境变量回退） |
| 语音转写配置 | 已验证的 `voice_transcribe` 阶段模型（推荐），或可选的回退环境变量 `CREATIVE_ASR_ENDPOINT` / `CREATIVE_ASR_API_KEY` / `CREATIVE_ASR_MODEL` |
| 域名与 HTTPS 证书 | 正式域名、DNS 解析、Caddy 自动签发所需 80/443 可达性证明，或自定义证书 |
| 运维账号与权限 | 服务器、数据库、对象存储、域名/DNS、监控告警、飞书应用（若使用文档导入）等最小权限账号清单与应急联系人 |
| 初始管理员与邀请码 | 管理员用户名、强密码交付方式，以及首批企业/个人邀请码签发策略 |

**不要**把上述材料写入 Git、工单正文或聊天记录。详细部署参数与安全边界见 [`deploy/README.md`](../../deploy/README.md)；文档之间有冲突时，以当前源码、运行结果和最新配置为准。
