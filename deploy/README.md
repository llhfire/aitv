# BeefTV 生产部署与工具箱（`deploy/`）

本目录提供生产级编排模板：HTTPS 入口、Go API、独立 Media Worker、PostgreSQL 16，以及可选的开源媒体侧车。模板不含真实域名、IP、密码、Token、对象存储凭据或机器路径；所有私密值均在部署时通过环境变量或 `.env` 注入。

## 文件说明

| 文件 | 职责 |
| --- | --- |
| `Dockerfile.api` | 多阶段构建 Go 1.26 API 服务（`cmd/server`，已编译 PostgreSQL 驱动）与 Node 24 `agent-host`，非 root 运行，含 `/api/health/ready` 健康检查。 |
| `Dockerfile.media-worker` | 多阶段构建 Go 1.26 Media Worker，运行镜像为 Debian Bookworm，含带 `libass` 的 FFmpeg/ffprobe 与 `fonts-noto-cjk` 中文字体；构建期校验 `subtitles` 滤镜与中文字体，非 root 运行。 |
| `Caddyfile.prod` | Caddy 2 公网 HTTPS/TLS 入口：安全响应头、`/static/*` 与 `/assets/*` 不可变缓存；仅对 `/api/tasks/*/text-events`、`/api/assistant/turns/*/stream` 及系统模型事件流关闭响应缓冲。 |
| `docker-compose.prod.yml` | 完整生产编排：`caddy` + `api` + `media-worker` + `postgres`；仅 Caddy 发布 80/443，其余服务只在 Docker 内网通信。 |
| `docker-compose.postgres.yml` | 本地/CI 用 PostgreSQL 16 服务（`postgres:16-alpine`），用于验证 PG 迁移、队列与驱动行为。 |
| `docker-compose.tools.yml` | 可选 Batch 2/3 开源侧车（`speaches`、`audio-separator`、`iopaint`、`moneyprinter-turbo`），仅绑定 `127.0.0.1`，附商业许可边界说明。 |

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

## 必填环境变量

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

可选变量（有默认值）：`BEEFTV_IMAGE_TAG`、`MEDIA_WORKER_CONCURRENCY`（默认 `2`，范围 1–8）、`MEDIA_WORKER_MEM_LIMIT`（默认 `4g`）、`MEDIA_WORKER_CPUS`（默认 `2.0`）、`CANVAS_SHUTDOWN_TIMEOUT`（默认 `10m`）、`CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`、`GOPROXY`、`BUILD_VERSION`、`TZ`、`POSTGRES_PORT`（本地 PG 模板默认 `5432`）。

密钥文件可在部署机本地生成，不要打印或粘贴内容：

```bash
umask 077
head -c 32 /dev/urandom > deploy/secrets/.settings-key
chmod 600 deploy/secrets/.settings-key
```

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

验证 Media Worker 镜像中的字幕滤镜与中文字体：

```bash
docker compose -f deploy/docker-compose.prod.yml run --rm --no-deps --entrypoint ffmpeg media-worker \
  -hide_banner -filters | grep -w subtitles
docker compose -f deploy/docker-compose.prod.yml run --rm --no-deps --entrypoint sh media-worker \
  -c 'fc-list :lang=zh | grep -i Noto'
```

`/healthz` 无需鉴权，返回 `{"ok":true,"ffmpeg":<bool>,"libass":<bool>}`；其余 `/v1/*` 接口必须携带 `Authorization: Bearer $MEDIA_WORKER_TOKEN`。

## Media Worker 内部接口

Media Worker 仅用于内网隔离执行 FFmpeg 任务，限制单请求 multipart 上传至 50MB，并发上限由 `MEDIA_WORKER_CONCURRENCY` 控制（默认 2，范围 1–8），`SIGINT`/`SIGTERM` 触发优雅停止。

| 接口 | 说明 |
| --- | --- |
| `GET /healthz` | 免鉴权健康检查，返回 FFmpeg 与 libass `subtitles` 滤镜可用性。 |
| `POST /v1/probe` | multipart 上传视频（字段 `video` 或 `file`），返回视频/音频流元数据 JSON。 |
| `POST /v1/keyframes` | multipart 上传视频与 `mode`（`scene`/`interval`）、`maxFrames`（1–24）、`threshold`（0.05–0.95）、`interval`（0.5–60 秒）；`scene` 无镜头切换时自动回退均匀抽帧；返回带 base64 JPEG 的 JSON。 |
| `POST /v1/reframe` | multipart 上传视频与 `ratio`、`fit`（`crop`/`pad_blur`/`pad_black`）、可选 `width`/`height`（240–1920 偶数钳制）；返回 `video/mp4` 流。 |
| `POST /v1/transcribe` | 内部可选 ASR 转发：multipart 上传音频与转写参数；公网端点强制 HTTPS，回环地址仅在 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 时放行。 |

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

- 仅包含商业友好的开源侧车：`speaches`（MIT，ASR）、`audio-separator`（MIT）、`iopaint`（Apache-2.0，使用 LaMa）与 `moneyprinter-turbo`（MIT）。
- **明确排除**：`RMBG-2.0`（CC BY-NC，非商业）与 `ProPainter`（非商业许可），不得加入任何商业部署栈。
- 封装代码许可不等于模型权重/数据集许可；上线前核对每个模型卡与上游 LICENSE，固定镜像标签/摘要并记录许可。
- 侧车端口只绑定 `127.0.0.1`；不要对公网暴露或直接拼进生产 Compose 的公开入口。

## 备份、停写与回滚要点

- 备份 PostgreSQL 前先停止写入者（`caddy`、`api`、`media-worker`），使用 `pg_dump --format=custom` 并校验归档可读；恢复时使用同一时间点的数据，禁止用旧二进制直接指向已升级的库结构。
- 同时备份 `BEEFTV_SETTINGS_KEY_HOST_PATH` 指向的密钥、`api-data` 卷、Media Worker 工作卷与对象存储清单；丢失或替换密钥会导致历史密文无法解密。
- 回滚按「匹配版本的代码镜像 + 对应时间点的数据/密钥/对象存储」成对执行；不要删除或覆盖唯一故障现场数据。
- 常见问题：Caddy 证书失败检查 DNS 与 80/443；API 启动失败检查 `.settings-key` 是否为 32 字节及只读挂载权限；上传 413 检查 Caddy `request_body` 与业务上限；SSE 不实时检查请求路径是否精确命中对应规则；Media Worker 资源占满优先检查并发与 `mem_limit`/`cpus`，不要通过开放内部端口分流。
