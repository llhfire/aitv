# BeefTV 生产部署与工具箱（`deploy/`）

本目录提供生产级编排模板：HTTPS 入口、Go API、独立 Media Worker、PostgreSQL 16，以及可选的开源媒体侧车。模板不含真实域名、IP、密码、Token、对象存储凭据或机器路径；所有私密值均在部署时通过环境变量或 `.env` 注入。

> **许可口径**：本项目已获商业合规授权。第三方开源侧车与依赖的许可边界详见本文「可选开源侧车与许可边界」与仓库根目录 `THIRD_PARTY_NOTICES.md`；封装代码/基础设施许可不等于模型权重或数据集的许可，上线前仍应固定镜像版本/摘要并核对各模型卡。

## 生产入口现状（部署前必读）

- `deploy/Dockerfile.api` 与 `deploy/docker-compose.prod.yml` 当前构建并启动的是 **`cmd/server`**（BeefTV 通用服务端 + Node 24 `agent-host`），不是创意 SaaS 组合入口 **`cmd/creative-preview`**。`cmd/server` **不挂载** `/admin/*`、`/api/admin/*`、`/api/commerce/*`、`/api/creative-tools/*`、双轨账号注册与创意工具箱等路由。
- 因此本目录当前编排可直接部署的是**原有 BeefTV 画布工作台**（`/api/health/*` 等 `cmd/server` 能力）；若要把运营后台、双轨账号、达人带货、创作工具箱与一键制作全部上线到生产，必须把 API 入口切换到 `cmd/creative-preview` 并补齐以下内容（仓库当前尚未提供改好入口的 Dockerfile/Compose，需接手团队完成并验证）：
  1. 构建 `./cmd/creative-preview` 镜像，并把 `web/dist`（固定构建目录）挂载/打包进容器作为 `-canvas-dist`。
  2. 提供持久化数据根目录 `<DATA_ROOT>`：须含 `.creative-preview-only`（内容 `creative-preview-v1\n`）、持久化 `<DATA_ROOT>/canvas/`（画布文档 SQLite 与资源）、`<DATA_ROOT>/model-keys/.settings-key`、内置助手 `agent-host-data/`（若使用）和 `node` 可访问的 `agent-host/` 目录。
  3. 以 `-prod` 启动并配置非回环 HTTPS `-origin`（`CREATIVE_ORIGIN` 或 `CANVAS_WEB_PUBLIC_ORIGIN`）、`-database-url`（或 `CREATIVE_DATABASE_URL`，指向 PostgreSQL）、`-tos-env-file`（私有 TOS 配置）、`-oneclick` 及可选 worker；禁止设置 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 与 `CANVAS_STRICT_FAKE_IP_DOH=1`。
  4. 调整健康检查：`creative-preview` 不提供 `cmd/server` 的 `/api/health/ready`，且 `/` 会校验配置的主机名与登录态；请根据实际部署设计带正确 Host 的内部探测或进程/端口探测，不要直接照搬现有 `wget /api/health/ready`。
  5. 配置模型加密密钥挂载路径：`creative-preview` 期望 `<DATA_ROOT>/model-keys/.settings-key`（目录 `<DATA_ROOT>/model-keys`，其中文件名固定 `.settings-key`），与 `cmd/server` 示例挂载到 `/data/.settings-key` 不同；切换前必须验证既有数据库密文能用同一密钥解密。
- `deploy/creative-saas/` 是更早的部署模板（以 `backend/Dockerfile` 与占位 media-worker 为主），与本文当前文件不是同一基线；正式部署以本目录文件为准，使用前逐项核对入口与健康检查。
- `MEDIA_WORKER_API_URL` 目前仅在编排中预留：`creative-preview` 的工具箱/带货渲染在 API 进程内直接调用 `internal/mediatools`（本地 FFmpeg/ffprobe），Go 代码尚未消费该地址。独立 `media-worker` 的队列模式可消费一键制作队列，HTTP 模式提供内网 `/v1/*` 接口但当前 API 未接入；不要把「容器已运行」当成媒体隔离已生效。
- 更多入口切换、备份与故障恢复说明见 [`docs/handoff/operations.md`](../docs/handoff/operations.md) 与 [`docs/handoff/validation.md`](../docs/handoff/validation.md)。

## 文件说明

| 文件 | 职责 |
| --- | --- |
| `Dockerfile.api` | 多阶段构建 Go 1.26 API 服务（当前为 `cmd/server`，已编译 PostgreSQL 驱动）与 Node 24 `agent-host`，非 root 运行，含 `/api/health/ready` 健康检查。 |
| `Dockerfile.media-worker` | 多阶段构建 Go 1.26 Media Worker；运行镜像为 Debian Bookworm，含带 `libass` 的 FFmpeg/ffprobe 与 `fonts-noto-cjk` 中文字体；构建期校验 `subtitles` 滤镜与中文字体，非 root（uid 10001）运行，暴露内网 8090。 |
| `Caddyfile.prod` | Caddy 2 公网 HTTPS/TLS 入口：安全响应头、`/static/*` 与 `/assets/*` 不可变缓存；仅对 `/api/tasks/*/text-events`、`/api/assistant/turns/*/stream` 及系统模型事件流关闭响应缓冲。 |
| `docker-compose.prod.yml` | 生产编排：`caddy` + `api` + `media-worker` + `postgres`；仅 Caddy 发布 80/443，其余服务只在 Docker 内网通信。 |
| `docker-compose.postgres.yml` | 本地/CI 用 PostgreSQL 16 服务（`postgres:16-alpine`），用于验证 PG 迁移、队列与驱动行为。 |
| `docker-compose.tools.yml` | 可选开源侧车（`speaches`、`audio-separator`、`iopaint`、`moneyprinter-turbo`），仅绑定 `127.0.0.1`，附许可边界说明。 |
| `creative-saas/` | 更早的生产模板归档目录（`docker-compose.saas.yml`、占位 `Dockerfile.media-worker`、`Caddyfile.example` 与旧 README），使用前按当前代码核对。 |

## 生产架构与端口边界

```text
公网 80/443
  └─ caddy（edge 网络）───────────────┐
       └─ api:8080（edge + backend）───┼─ postgres:5432（仅 backend 内网）
            └─ media-worker:8090（仅 backend 内网）
```

- 只有 `caddy` 发布宿主机 `80/443`；`api`、`media-worker`、`postgres` 均不发布 `ports`，不得在安全组或云防火墙开放 8080/8090/5432。
- `backend` 网络为 `internal: true`；`api` 同时加入 `edge` 以保留访问模型/TOS 的外网出口。
- 生产编排明确不设置 `CANVAS_STRICT_FAKE_IP_DOH`；公网部署默认 `CANVAS_ALLOW_PRIVATE_UPSTREAMS=false`。如确需访问特定私网上游，通过 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 精确放行主机。
- Caddy 仅对明确的 SSE 路径设置 `flush_interval -1`，不全局关闭压缩或修改其他接口超时。

## 必填环境变量（当前 `cmd/server` 编排）

在 `deploy/.env`（建议权限 `0600`，禁止提交到 Git）或部署平台环境变量中提供以下占位名对应的真实值，表中不写任何真实值。

| 变量 | 用途 |
| --- | --- |
| `SAAS_DOMAIN` | 公网域名（仅域名，不含 `https://` 与路径）；DNS 需解析到本机且 80/443 可达。 |
| `POSTGRES_DB` / `POSTGRES_USER` | PostgreSQL 数据库名与用户名（可选默认 `beeftv`）。 |
| `POSTGRES_PASSWORD` | PostgreSQL 强随机密码；会拼入 `DATABASE_URL`，建议使用 URL 安全字符（如十六进制随机串）。 |
| `BEEFTV_SETTINGS_KEY_HOST_PATH` | 宿主机上 32 字节原始工作区密钥文件路径，只读挂载到容器 `/data/.settings-key`；文件权限建议 `0600`。 |
| `CANVAS_WEB_SESSION_KEY` | 网页版会话加密密钥（32 字节 raw / 64 位 hex / base64 均可）。 |
| `BEEFTV_WEB_CLIENT_SECRET` | 网页版 OAuth 客户端密钥（至少 16 位字符）。 |
| `BEEFTV_AGENT_HOST_URL` | API 可访问的内置助手宿主地址。 |
| `BEEFTV_AGENT_HOST_TOKEN` | 助手宿主通信密钥（至少 16 位字符）。 |
| `TOS_BUCKET` / `TOS_REGION` / `TOS_ENDPOINT` | 对象存储桶、区域与端点。 |
| `TOS_ACCESS_KEY_ID` / `TOS_SECRET_ACCESS_KEY` | 对象存储凭据（仅服务端使用，禁止写入前端、日志或仓库）。 |
| `MEDIA_WORKER_TOKEN` | Media Worker 内部 HTTP API 凭据；通过 `Authorization: Bearer <token>` 校验，未配置时 Worker 拒绝启动。 |

可选变量（有默认值）：`BEEFTV_IMAGE_TAG`、`MEDIA_WORKER_CONCURRENCY`（默认 `2`，范围 1–8；超过 8 会钳制到 8）、`MEDIA_WORKER_MEM_LIMIT`（默认 `4g`）、`MEDIA_WORKER_CPUS`（默认 `2.0`）、`CANVAS_SHUTDOWN_TIMEOUT`（默认 `10m`）、`CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`、`GOPROXY`、`BUILD_VERSION`、`TZ`、`POSTGRES_PORT`（本地 PG 模板默认 `5432`）。

### 改用 `cmd/creative-preview` 时的额外配置

除上文对应的数据库/TOS/域名/密钥外，`creative-preview` 使用自己的参数与环境变量（不从 `CANVAS_DATABASE_DRIVER`、`DATABASE_URL` 读取；需 `-database-url` 或 `CREATIVE_DATABASE_URL`）：

| 配置 | 说明 |
| --- | --- |
| `-prod` 或 `CREATIVE_PROD_MODE=1\|true` | 生产模式；要求非回环 HTTPS `-origin`（无路径、查询、片段、userinfo），HTTPS 下 Cookie 带 `Secure`；启动时拒绝 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 与 `CANVAS_STRICT_FAKE_IP_DOH=1`。 |
| `-origin <https://域名>` 或 `CREATIVE_ORIGIN` | 公网浏览器来源；也可由 `CANVAS_WEB_PUBLIC_ORIGIN` 回退得到。需与用户访问的域名完全一致。 |
| `-database-url postgres://...` 或 `CREATIVE_DATABASE_URL` | PostgreSQL 连接串（仅接受 `postgres://`/`postgresql://` 开头）；连接同一库用于账号/运营/任务/带货/TOS 元数据。画布文档库 `<DATA_ROOT>/canvas/open_ai_canvas.db` 与 `.settings-key` 仍为本地文件，须持久化并备份。 |
| `-listen 0.0.0.0 -port 8894`（或 `CREATIVE_LISTEN_HOST`） | 容器内监听地址；仅通过内网暴露给 Caddy/反代，不直接发布到公网。 |
| `-root <DATA_ROOT>` | 必须已存在且非符号链接，含 `.creative-preview-only`（`creative-preview-v1\n`）；PostgreSQL 模式下不要求 `accounts.sqlite`，但仍需该根目录承载画布/密钥/临时目录。 |
| `-canvas-dist <LIVE_DIST>` | 构建后的前端目录（`index.html` 中 module 脚本与 stylesheet 须位于 `static/` 且文件存在）。升级时保留旧 `static/` 哈希文件并重启进程。 |
| `-tos-env-file <私有文件>` | 私有普通文件、非符号链接、权限不对组/其他开放（如 `0600`）；字段 `TOS_BUCKET`、`TOS_REGION`、`TOS_ENDPOINT`、`TOS_ACCESS_KEY_ID`、`TOS_SECRET_ACCESS_KEY`。`-oneclick` 依赖该配置。 |
| `-oneclick` / `-oneclick-worker` | 挂载一键制作；worker 会消费持久队列并可能调用付费模型。生产确认队列、模型阶段验证与价格后再单独开启，或由 `media-worker` 队列模式独立消费。 |
| `-canvas-agent` / `-agent-host-dir` | 默认启动本机 `agent-host`（需 `node`、`server.mjs`、`node_modules`）；找不到时降级为纯画布模式。 |
| `<DATA_ROOT>/model-keys/.settings-key` | 32 字节原始密钥文件（`0600`，只读挂载）；与数据库配对备份。不要用新密钥覆盖已有密文所依赖的旧密钥。 |

## 运营后台、带货与语音能力配置

- **启动自动迁移**：`creative-preview` 启动时自动迁移其主数据库结构，包括账号/组织/成员/邀请码/系统设置/审计/积分账本/生成预留、模型渠道/平台模型/阶段模型与价格/20 个场景价格/外部接口配置，以及带货表 `commerce_projects`、`commerce_goods_cache`；同时迁移画布任务表 `creative_canvas_tasks` 和画布/素材相关表。SQLite 模式下 `accounts.sqlite` 必须预先存在（服务不创建空账号库）；PostgreSQL 模式下自动在目标 PG 库建表/更新结构。启动前仍必须先备份，自动迁移不等于可回滚。
- **语音转写（`voice_transcribe`）**：工具箱与带货口播分析优先解析管理员在 `/admin/models` 配置且已**验证**的 `voice_transcribe` 阶段模型（来源显示 `stage_model`）。未配置或未验证时，才回退到可选环境变量：`CREATIVE_ASR_ENDPOINT`（设置后启用）、`CREATIVE_ASR_API_KEY`、`CREATIVE_ASR_MODEL`（默认 `whisper-1`），来源显示 `env`。两者都没有时返回 503 `asr_not_configured`，提示在「模型配置」配置并验证「语音转写」模型。生产推荐使用阶段模型统一托管密钥与路由；环境变量回退仅供过渡或第三方兼容端点。`media-worker` HTTP 模式的 `/v1/transcribe` 使用独立变量 `MEDIA_WORKER_ASR_ENDPOINT` / `MEDIA_WORKER_ASR_API_KEY` / `MEDIA_WORKER_ASR_MODEL`，与 API 端不是同一份配置。
- **TikHub / JustOneAPI Token**：优先在 `/admin/models` 的「外部数据接口」中加密保存端点与 Token（落库 `creative_external_configs`，密文使用 `.settings-key`，接口仅返回掩码/`hasKey`，不返回明文）。未在数据库配置时回退到环境变量 `TIKHUB_TOKEN` / `JUSTONE_TOKEN`；对应默认端点分别为 `https://api.tikhub.io`、`https://api.justoneapi.com`，数据库配置优先于环境变量。两者都未配置时，抖音选品解析会返回明确的未配置错误，不能完成选品解析。此配置入口仅存在于 `cmd/creative-preview` 挂载的运营后台；`cmd/server` 模板没有 `/admin/models` 路由。
- 需在目标网络验证：模型端点与阶段验证、TOS 签名读取、抖音两步解析链路与费用、飞书公开文档（遇到登录/权限墙会返回 422，需用户放开文档或粘贴正文）、ASR 与字幕成片。上述凭据只能通过部署环境变量/受控密钥管理或后台加密配置注入，禁止提交到 Git、写入前端或日志。

## 启动与验证（当前 `cmd/server` 编排）

以下命令在仓库根目录执行：

```bash
# 1. 准备 deploy/.env（权限 0600）与只读 .settings-key 后构建并启动
docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env up -d --build

# 2. 查看服务状态（postgres / api / media-worker 应为 healthy）
docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env ps

# 3. 内网健康检查（不发布到宿主机）
docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env exec api \
  wget -qO- http://127.0.0.1:8080/api/health/ready
docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env exec media-worker \
  curl -fsS http://127.0.0.1:8090/healthz
docker compose -f deploy/docker-compose.prod.yml --env-file deploy/.env exec postgres \
  sh -c 'pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"'

# 4. 公网 HTTPS 健康检查
curl -fsS "https://${SAAS_DOMAIN}/api/health/live"
curl -fsS "https://${SAAS_DOMAIN}/api/health/ready"
```

验证 Media Worker 镜像中的字幕滤镜与中文字体：

```bash
docker compose -f deploy/docker-compose.prod.yml run --rm --no-deps --entrypoint ffmpeg media-worker \
  -hide_banner -filters | grep -w subtitles
docker compose -f deploy/docker-compose.prod.yml run --rm --no-deps --entrypoint sh media-worker \
  -c 'fc-list :lang=zh | grep -i Noto'
```

`/healthz` 无需鉴权，返回 `{"ok":true,"ffmpeg":<bool>,"libass":<bool>}`；其余 `/v1/*` 接口必须携带 `Authorization: Bearer $MEDIA_WORKER_TOKEN`。

## Media Worker 内部接口

Media Worker 仅用于内网隔离执行媒体任务：队列模式消费一键制作持久队列、不开放 HTTP；HTTP 模式（`MEDIA_WORKER_MODE=http`、`media-http`、`api` 或 `-media-http`）由 `MEDIA_WORKER_TOKEN` 鉴权，默认监听 `127.0.0.1:8090`（容器内 `:8090`），限制单请求 multipart 上传至 50MB，并发上限由 `MEDIA_WORKER_CONCURRENCY` 控制（默认 2，范围 1–8，超过 8 会钳制），`SIGINT`/`SIGTERM` 触发 15 秒优雅停止。

队列模式参数（`cmd/media-worker`）：`-check-runtime`（可配 `-require-subtitles` 校验 FFmpeg `subtitles` 滤镜）、`-db-driver sqlite|postgres`、`-dsn`（默认 `DATABASE_URL`）、`-root`（SQLite 隔离目录，须含标记与 `accounts.sqlite`）、`-tos-env-file`（或 `CREATIVE_TOS_ENV_FILE`）、`-origin`、`-key-dir`（默认 SQLite 使用 `<root>/model-keys`；PostgreSQL 使用 `MEDIA_WORKER_KEY_DIR`、`CANVAS_BACKEND_DATA_DIR` 或 `<workDir>/data`，多节点部署务必显式指向同一含 `.settings-key` 的目录）。

| 接口 | 说明 |
| --- | --- |
| `GET /healthz` | 免鉴权健康检查，返回 FFmpeg 与 libass `subtitles` 滤镜可用性。 |
| `POST /v1/probe` | multipart 上传视频（字段 `video` 或 `file`），返回视频/音频流元数据 JSON。 |
| `POST /v1/keyframes` | multipart 上传视频与 `mode`（`scene`/`interval`）、`maxFrames`（1–24）、`threshold`（0.05–0.95）、`interval`（0.5–60 秒）；`scene` 无镜头切换时自动回退均匀抽帧；返回带 base64 JPEG 的 JSON。 |
| `POST /v1/reframe` | multipart 上传视频与 `ratio`、`fit`（`crop`/`pad_blur`/`pad_black`）、可选 `width`/`height`（240–1920 偶数钳制）；返回 `video/mp4` 流。 |
| `POST /v1/transcribe` | 内部可选 ASR 转发：multipart 上传音频与转写参数；读取 `MEDIA_WORKER_ASR_ENDPOINT` / `MEDIA_WORKER_ASR_API_KEY` / `MEDIA_WORKER_ASR_MODEL`（未配置返回明确错误）；公网端点强制 HTTPS，回环地址仅在 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 时放行（生产 `-prod`/生产部署应保持未设置）。 |

## 本地/CI PostgreSQL

```bash
# 设置临时测试密码后启动（仅绑定 127.0.0.1）
POSTGRES_PASSWORD=<本地测试密码> docker compose -f deploy/docker-compose.postgres.yml up -d
# 确认健康
POSTGRES_PASSWORD=<本地测试密码> docker compose -f deploy/docker-compose.postgres.yml ps
# 使用 PostgreSQL 驱动运行测试（示例）
# DATABASE_URL=postgres://beeftv:<本地测试密码>@127.0.0.1:5432/beeftv?sslmode=disable
# 停止并删除本地测试数据（会清空该本地卷，仅用于测试库）
POSTGRES_PASSWORD=<本地测试密码> docker compose -f deploy/docker-compose.postgres.yml down -v
```

## 可选开源侧车与许可边界

```bash
docker compose -f deploy/docker-compose.tools.yml --profile tools up -d
```

- 仅包含商业友好的开源侧车：`speaches`（MIT，OpenAI 兼容本地 ASR）、`audio-separator`（MIT，人声/伴奏分离）、`iopaint`（Apache-2.0，使用 LaMa 模型权重）与 `moneyprinter-turbo`（MIT）。
- **明确排除**：`RMBG-2.0`（CC BY-NC，非商业）与 `ProPainter`（非商业许可），不得加入任何商业部署栈。
- 封装代码许可不等于模型权重/数据集许可；上线前核对每个模型卡与上游 LICENSE，固定镜像标签/摘要并记录许可。
- 侧车端口只绑定 `127.0.0.1`；不要对公网暴露或直接拼进生产 Compose 的公开入口。
- 以上仅说明第三方侧车许可边界；本项目整体已获商业合规授权，完整声明见 `THIRD_PARTY_NOTICES.md` 与仓库根目录许可文件。

## 备份、停写与回滚要点

- 备份前先停止写入者（`caddy`/入口、`api`/`creative-preview`、`media-worker`），等待任务终态并确认进程退出；不要在付费任务执行中直接杀进程。PostgreSQL 使用 `pg_dump --format=custom` 并校验归档可读；恢复时使用同一时间点的数据，禁止用旧二进制直接指向已升级的库结构。
- 同时备份 `BEEFTV_SETTINGS_KEY_HOST_PATH` 指向的密钥、`api-data` 卷、Media Worker 工作卷与对象存储清单；丢失或替换密钥会导致历史密文无法解密。
- **改用 `creative-preview` 时**：除 PG 归档外，还必须一并备份持久化 `<DATA_ROOT>` 中的 `canvas/`（含本地 `open_ai_canvas.db` 与画布资源）、`model-keys/.settings-key`、`agent-host-data/`（若使用）及 TOS 对象清单；SQLite 模式还要备份 `accounts.sqlite`、`media-import.sqlite`、`canvas-tasks.sqlite`，并做 `PRAGMA quick_check`。离线迁移步骤与注意事项见 [`docs/handoff/migration.md`](../docs/handoff/migration.md)。
- 回滚按「匹配版本的代码镜像 + 对应时间点的数据/密钥/对象存储」成对执行；不要删除或覆盖唯一故障现场数据。
- 常见问题：
  - Caddy 证书失败：检查 DNS 与 80/443 可达性。
  - API 启动失败（`cmd/server`）：检查 `.settings-key` 是否为 32 字节原始密钥及只读挂载权限；`creative-preview` 则检查 `<DATA_ROOT>` 标记、目录权限、`model-keys/.settings-key` 位置、`-prod` 的 HTTPS `-origin` 与禁止的回环/Fake-IP 环境变量。
  - 上传 413：检查 Caddy `request_body` 与业务上限。
  - SSE 不实时：检查请求路径是否精确命中对应 `flush_interval -1` 规则。
  - Media Worker 资源占满：优先检查并发与 `mem_limit`/`cpus`，不要通过开放内部端口分流；当前 API 尚未消费 `MEDIA_WORKER_API_URL`，请确认实际负载是否在 API 进程内执行。
  - `creative-preview` 启动报 `accounts.sqlite`/`media-import.sqlite` 缺失：SQLite 模式要求预置文件；PostgreSQL 模式请确认已传 `-database-url`/`CREATIVE_DATABASE_URL`，且仍保留 `<DATA_ROOT>` 标记与画布目录。
  - 语音转写或抖音选品报未配置：在 `/admin/models` 配置并验证 `voice_transcribe` 阶段模型/外部数据接口 Token，或按上文使用环境变量回退。
