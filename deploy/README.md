# BeefTV 创意工作台生产部署与工具箱（`deploy/`）

本目录提供生产级编排模板：HTTPS 入口、`cmd/creative-preview` 创意 SaaS API、独立 Media Worker、PostgreSQL 16，以及可选的开源媒体侧车。模板不含真实域名、IP、密码、Token、对象存储凭据或机器路径；所有私密值均在部署时通过环境变量或 `.env` 注入。

> **许可口径**：本项目已获商业合规授权。第三方开源侧车与依赖的许可边界详见本文「可选开源侧车与许可边界」与仓库根目录 `THIRD_PARTY_NOTICES.md`；封装代码/基础设施许可不等于模型权重或数据集的许可，上线前仍应固定镜像版本/摘要并核对各模型卡。

## 生产入口

- `deploy/Dockerfile.api` 与 `deploy/docker-compose.prod.yml` 构建并启动 **`cmd/creative-preview`**（运营后台、多账号、达人带货、创作工具箱、一键创作、画布任务与 PostgreSQL 驱动），并打包 Vite 构建产物与 Node 24 `agent-host` 运行时。
- `cmd/creative-preview` 以 `-prod` 启动，要求非回环 HTTPS `-origin`；启动时拒绝 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 与 `CANVAS_STRICT_FAKE_IP_DOH=1`。
- 容器入口脚本把环境变量中的 `TOS_BUCKET` / `TOS_REGION` / `TOS_ENDPOINT` / `TOS_ACCESS_KEY_ID` / `TOS_SECRET_ACCESS_KEY` 写入容器内临时 0600 私有文件供 `-tos-env-file` 使用，不落持久卷。
- 容器镜像预置数据根标记 `/data/.creative-preview-only`（`creative-preview-v1\n`）与 `/data/canvas`、`/data/model-keys`、`/data/agent-host-data` 等目录；Docker 首次创建命名卷时会复制这些初始化内容。复用已有命名卷或外部数据目录时，必须确认其已含该标记并完成备份。
- 首个管理员没有公开 CLI/HTTP 初始化入口：通过离线账号库恢复或一次性内部工具执行 `BootstrapAdmin`（验证登录后立即移除工具），不得向公网暴露初始化路径。
- `MEDIA_WORKER_API_URL` 目前尚未被 `creative-preview` 消费：工具箱/带货渲染在 API 进程内直接调用 `internal/mediatools`（本地 FFmpeg/ffprobe）；独立 `media-worker` HTTP 模式提供内网 `/v1/*` 接口但当前 API 未接入，不要把「容器已运行」当成媒体隔离已生效。一键制作队列默认由 API 进程内的 `-oneclick-worker` 消费。
- `deploy/creative-saas/` 是历史部署模板归档（以 `backend/Dockerfile` 与占位 media-worker 为主），正式部署以本目录模板为准。
- 更多备份与故障恢复说明见 [`docs/handoff/operations.md`](../docs/handoff/operations.md) 与 [`docs/handoff/validation.md`](../docs/handoff/validation.md)。

## 文件说明

| 文件 | 职责 |
| --- | --- |
| `Dockerfile.api` | 多阶段构建 Vite 前端、Go 1.26 `cmd/creative-preview`（含 PostgreSQL 驱动）与 Node 24 `agent-host`，非 root 运行，使用 `/api/health/ready` 健康检查。 |
| `creative-preview-entrypoint.sh` | 组装 `-prod` / `-origin` / `-database-url` / `-canvas-dist` / `-agent-host-dir` / `-tos-env-file` / `-oneclick` 参数并启动 API。 |
| `Dockerfile.media-worker` | 多阶段构建 Go 1.26 Media Worker；运行镜像为 Debian Bookworm，含带 `libass` 的 FFmpeg/ffprobe 与 `fonts-noto-cjk` 中文字体；构建期校验 `subtitles` 滤镜与中文字体，非 root（uid 10001）运行，暴露内网 8090。 |
| `Caddyfile.prod` | Caddy 2 公网 HTTPS/TLS 入口：安全响应头、`/static/*` 与 `/assets/*` 不可变缓存；仅对 `/api/tasks/*/text-events`、`/api/assistant/turns/*/stream` 及系统模型事件流关闭响应缓冲。 |
| `docker-compose.prod.yml` | 生产编排：`caddy` + `api` + `media-worker` + `postgres`；仅 Caddy 发布 80/443，其余服务只在 Docker 内网通信。 |
| `docker-compose.postgres.yml` | 本地/CI 用 PostgreSQL 16 服务（`postgres:16-alpine`），用于验证 PG 迁移、队列与驱动行为。 |
| `docker-compose.tools.yml` | 可选开源侧车（`speaches`、`audio-separator`、`iopaint`、`moneyprinter-turbo`），仅绑定 `127.0.0.1`，附许可边界说明。 |
| `creative-saas/` | 历史生产模板归档目录（`docker-compose.saas.yml`、占位 `Dockerfile.media-worker`、`Caddyfile.example` 与旧 README），不作为当前基线。 |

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
- `creative-preview` 的 `/api/health/live` 与 `/api/health/ready` 无需登录且只返回就绪状态与数据库 ping 结果，供容器健康检查使用。

## 必填与可选环境变量

在 `deploy/.env`（建议权限 `0600`，禁止提交到 Git）或部署平台环境变量中提供以下占位名对应的真实值，表中不写任何真实值。

### 必填

| 变量 | 用途 |
| --- | --- |
| `SAAS_DOMAIN` | 公网域名（仅域名，不含 `https://` 与路径）；DNS 需解析到本机且 80/443 可达。入口脚本据此生成 `CREATIVE_ORIGIN=https://<域名>`，并与 `-origin` 完全一致。 |
| `POSTGRES_PASSWORD` | PostgreSQL 强随机密码；会拼入 `CREATIVE_DATABASE_URL`，建议使用 URL 安全字符（如十六进制随机串）。`POSTGRES_DB` / `POSTGRES_USER` 默认 `beeftv`。 |
| `BEEFTV_SETTINGS_KEY_HOST_PATH` | 宿主机上 32 字节原始模型/配置加密密钥文件路径，只读挂载到容器 `/data/model-keys/.settings-key`；文件权限建议 `0600`，属主需允许容器用户读取。 |
| `TOS_BUCKET` / `TOS_REGION` / `TOS_ENDPOINT` | 对象存储桶、区域与端点。 |
| `TOS_ACCESS_KEY_ID` / `TOS_SECRET_ACCESS_KEY` | 对象存储凭据（仅服务端使用，禁止写入前端、日志或仓库）。 |
| `MEDIA_WORKER_TOKEN` | Media Worker 内部 HTTP API 凭据；通过 `Authorization: Bearer <token>` 校验，未配置时 Worker 拒绝启动。 |

### 可选（有默认值，可按机器调整）

| 变量 | 默认值 / 说明 |
| --- | --- |
| `CREATIVE_ONECLICK` | 默认 `true`，挂载一键制作路由；需要 TOS 配置。设为 `false` 时不挂载 `/studio/*` 一键制作接口。 |
| `CREATIVE_ONECLICK_WORKER` | 默认 `true`，由 API 进程内 worker 消费一键制作持久队列。首次上线或恢复旧数据卷前先确认队列、阶段模型验证与价格；不希望 API 内消费队列时设为 `false`（此时需自行安排队列消费进程，否则任务不会被处理）。 |
| `CREATIVE_CANVAS_AGENT` | 默认 `true`，启动容器内 `agent-host` 子进程；设为 `false` 时关闭内置画布助手宿主。 |
| `CREATIVE_MAX_ACTIVE_ONECLICK_JOBS` | 默认 `5`（1–100），每个账号同时处于 `queued`/`running` 的一键制作任务上限；超限的确认报价或补跑请求返回 `429` 与 `Retry-After: 30`。 |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` | 默认空；如确需私网上游，在此精确放行主机（需同时按环境策略评估）。 |
| `CANVAS_SHUTDOWN_TIMEOUT` | 默认 `10m`，同时作为 `api` 的优雅停止宽限期。 |
| `MEDIA_WORKER_CONCURRENCY` | 默认 `2`，范围 1–8；超过 8 会钳制到 8。 |
| `MEDIA_WORKER_MEM_LIMIT` | 默认 `4g`，Media Worker 内存上限。 |
| `MEDIA_WORKER_CPUS` | 默认 `2.0`，Media Worker CPU 上限。 |
| `BEEFTV_IMAGE_TAG` | 镜像标签，默认 `latest`；生产建议固定到明确版本并纳入回滚记录。 |
| `GOPROXY` | 默认 `https://proxy.golang.org,direct`；大陆构建可改为 `https://goproxy.cn,direct`。 |
| `TZ` | 默认 `Asia/Shanghai`。 |
| `BUILD_VERSION` | 可选构建版本号；留空时后端从仓库 `VERSION` 读取。 |

### 生产网络与凭据红线

- 本编排**明确不设置 `CANVAS_STRICT_FAKE_IP_DOH`**，也不设置 `CREATIVE_ALLOW_LOOPBACK_MODELS`。二者仅用于本机 Fake-IP/回环兼容环境，生产云网络禁止沿用。
- 不要把 `.env`、`.settings-key`、TOS 凭据、备份文件提交到 Git 或粘贴到工单/聊天。部署机上限制文件权限，仅允许运维账号读取。
- `.settings-key` 只读挂载到 `<DATA_ROOT>/model-keys/.settings-key`；丢失或替换该密钥会导致历史加密配置、任务密文与新密钥不匹配，备份与恢复必须成对保管。
- 公网只开放 80/443；数据库 5432、API 8080、Worker 8090 均不得在安全组或宿主机上对外开放。

## 运营后台、带货与语音能力配置

- **启动自动迁移**：`creative-preview` 启动时自动迁移其主数据库结构，包括账号/组织/成员/邀请码/系统设置/审计/积分账本/生成预留、模型渠道/平台模型/阶段模型与价格/20 个场景价格/外部接口配置，以及带货表 `commerce_projects`、`commerce_goods_cache`、`creative_enterprise_applications`、`creative_promotion_assignments`；同时迁移画布任务表 `creative_canvas_tasks` 和画布/素材相关表。SQLite 模式下 `accounts.sqlite` 必须预先存在（服务不创建空账号库）；PostgreSQL 模式下自动在目标 PG 库建表/更新结构。启动前仍必须先备份，自动迁移不等于可回滚。
- **画布文档库**：即使使用 PostgreSQL，画布文档库仍是 `<DATA_ROOT>/canvas/open_ai_canvas.db`（本地文件，位于 `api-data` 卷），必须与 PG 归档、密钥、TOS 对象同成对备份。
- **语音转写（`voice_transcribe`）**：工具箱与带货口播分析优先解析管理员在 `/admin/models` 配置且已**验证**的 `voice_transcribe` 阶段模型（来源显示 `stage_model`）。未配置或未验证时，才回退到可选环境变量：`CREATIVE_ASR_ENDPOINT`（设置后启用）、`CREATIVE_ASR_API_KEY`、`CREATIVE_ASR_MODEL`（默认 `whisper-1`），来源显示 `env`。两者都没有时返回 503 `asr_not_configured`，提示在「模型配置」配置并验证「语音转写」模型。
- **TikHub / JustOneAPI Token**：优先在 `/admin/models` 的「外部数据接口」中加密保存端点与 Token（落库 `creative_external_configs`，密文使用 `.settings-key`，接口仅返回掩码/`hasKey`，不返回明文）。未在数据库配置时回退到环境变量 `TIKHUB_TOKEN` / `JUSTONE_TOKEN`；对应默认端点分别为 `https://api.tikhub.io`、`https://api.justoneapi.com`，数据库配置优先于环境变量。两者都未配置时，抖音选品解析会返回明确的未配置错误，不能完成选品解析。
- 需在目标网络验证：模型端点与阶段验证、TOS 签名读取、抖音两步解析链路与费用、飞书公开文档（遇到登录/权限墙会返回 422，需用户放开文档或粘贴正文）、ASR 与字幕成片。上述凭据只能通过部署环境变量/受控密钥管理或后台加密配置注入，禁止提交到 Git、写入前端或日志。

## 启动与验证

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

`/api/health/live` 返回 `{"code":0,"data":{"status":"ok"},"msg":"ok"}`；`/api/health/ready` 在数据库可 ping 时返回 200，否则返回 503 与 `checks.database=false`，不返回任何账号或模型信息。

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
| `POST /v1/transcribe` | 内部可选 ASR 转发：multipart 上传音频与转写参数；读取 `MEDIA_WORKER_ASR_ENDPOINT` / `MEDIA_WORKER_ASR_API_KEY` / `MEDIA_WORKER_ASR_MODEL`（未配置返回明确错误）；公网端点强制 HTTPS，回环地址仅在 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 时放行（生产禁止设置）。 |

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

- 备份前先停止写入者（`caddy`/入口、`api`/`creative-preview`、`media-worker`），等待任务终态并确认进程退出；不要在付费任务执行中直接杀进程。PostgreSQL 使用 `pg_dump --format=custom` 并校验归档可读；恢复时使用同一时间点的数据，禁止用旧二进制直接指向已经升级的库结构。
- 同时备份 `BEEFTV_SETTINGS_KEY_HOST_PATH` 指向的密钥、`api-data` 卷与对象存储清单；`api-data` 内含 `<DATA_ROOT>/canvas`（`open_ai_canvas.db` 与画布资源）、`model-keys/.settings-key`、`agent-host-data/` 等，丢失或替换密钥会导致历史密文无法解密。Media Worker 工作卷按需备份。
- 回滚按「匹配版本的代码镜像 + 对应时间点的数据/密钥/对象存储」成对执行；不要删除或覆盖唯一故障现场数据。
- 常见问题：
  - Caddy 证书失败：检查 DNS 与 80/443 可达性。
  - API 启动失败：检查 `/data` 是否含 `.creative-preview-only` 标记、目录权限、`/data/model-keys/.settings-key` 是否为 32 字节原始密钥、`-prod` 的 HTTPS `-origin` 是否与域名一致，以及是否误设 `CREATIVE_ALLOW_LOOPBACK_MODELS` 或 `CANVAS_STRICT_FAKE_IP_DOH`。
  - 上传 413：检查 Caddy `request_body` 与业务上限。
  - SSE 不实时：检查请求路径是否精确命中对应 `flush_interval -1` 规则。
  - Media Worker 资源占满：优先检查并发与 `mem_limit`/`cpus`，不要通过开放内部端口分流；当前 API 尚未消费 `MEDIA_WORKER_API_URL`，实际媒体处理发生在 API 进程内。
  - 语音转写或抖音选品报未配置：在 `/admin/models` 配置并验证 `voice_transcribe` 阶段模型/外部数据接口 Token，或按上文使用环境变量回退。
