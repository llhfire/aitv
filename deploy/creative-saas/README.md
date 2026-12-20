# BeefTV 创意工作台：生产部署模板（Caddy + PostgreSQL + Media Worker）

> **历史模板归档**：本目录保留早期编排示例（引用旧 `backend/Dockerfile` 与占位 media-worker），不作为当前部署基线；正式部署请使用上级目录的 `deploy/Dockerfile.api`、`deploy/creative-preview-entrypoint.sh` 与 `deploy/docker-compose.prod.yml`（见 [`deploy/README.md`](../README.md)）。

本目录提供面向大陆云服务器的生产级部署模板。模板只包含编排与配置，不包含任何真实域名、IP、密码、Token、对象存储凭据或机器路径；所有私密值通过 `.env` 环境变量占位或只读卷在部署时注入。

## 文件说明

| 文件 | 职责 |
| --- | --- |
| `Dockerfile.media-worker` | 构建带 FFmpeg/ffprobe（libass `subtitles` 滤镜）与 `fonts-noto-cjk` 中文字体的非 root Media Worker 镜像；构建期强制校验 `ffmpeg -filters` 包含 `subtitles`。预留 `/app/media-worker` 作为后续 `backend/cmd/media-worker` 的编译与挂载入口。 |
| `Caddyfile.example` | Caddy 2 公网入口：基于 `SAAS_DOMAIN` 自动 HTTPS/TLS、安全响应头、`/static/*` 哈希资源一年强缓存、仅对 SSE 路径关闭响应缓冲，并反代到内网 `api:8080`。 |
| `docker-compose.saas.yml` | 编排 `caddy`、`api`、`media-worker`、`postgres` 四个服务；只有 `caddy` 发布 80/443，其余服务仅在 Docker 内网通信。 |
| `README.md` | 本文档：组件职责、环境变量清单、启动、健康检查、停写备份与回滚步骤。 |

## 组件职责

- **caddy**：唯一公网入口，占用宿主机 80/443（自动 HTTPS 证书与续期），设置 `X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy`、HSTS 等响应头；`/static/*` 设置 `Cache-Control: public, max-age=31536000, immutable`；只对 `/api/tasks/*/text-events` 及系统模型事件流路径设置 `flush_interval -1`，不全局关闭压缩或修改其他接口超时；所有业务请求反向代理到 `api:8080`。
- **api**：Go 主服务（仓库根目录 `backend/Dockerfile` 构建），容器内监听 `:8080` 但不发布到宿主机；连接内网 `postgres:5432`，使用持久化 `/data` 卷保存媒体/缓存等派生产物，并以只读方式挂载工作区密钥 `/data/.settings-key`。负责鉴权、权限、任务编排、素材校验与报错脱敏。
- **media-worker**：基于 `Dockerfile.media-worker` 的媒体处理 Worker，以非 root 用户运行，具备带 libass 的 FFmpeg/ffprobe 与 Noto CJK 中文字体；通过 `mem_limit` 与 `cpus` 限制独立资源上限，防止转码/字幕烧录拖垮 API 与数据库。通过 `http://api:8080` 与主服务通信。
- **postgres**：`postgres:16-alpine`，带 `pg_isready` 健康检查与持久化数据卷 `postgres-data`；仅在 Docker 内网可达，**没有发布任何宿主机端口**。

网络与端口边界：`caddy` 只发布 `80:80`、`443:443`；`api` 仅在网络内 `expose 8080`；`postgres` 与 `media-worker` 不发布宿主机端口。不要为 `postgres`、`api`、`media-worker` 添加 `ports`，也不要在 Caddyfile 中代理数据库或内部端口。

## 必填与可选环境变量

在 `deploy/creative-saas/.env`（权限建议 `0600`，不要提交到版本库）中提供以下变量。表中只写占位名，不含任何真实值。

### 必填

| 变量 | 用途 |
| --- | --- |
| `SAAS_DOMAIN` | 公网域名，仅域名本身（不含 `https://` 与路径）。DNS 需解析到本机，且 80/443 公网可达，Caddy 才能自动签发证书。 |
| `POSTGRES_DB` | PostgreSQL 数据库名（可用默认 `beeftv`）。 |
| `POSTGRES_USER` | PostgreSQL 用户名（可用默认 `beeftv`）。 |
| `POSTGRES_PASSWORD` | PostgreSQL 强随机密码；会拼入 `DATABASE_URL`，建议使用 URL 安全字符（或自行做 URL 编码）。 |
| `BEEFTV_SETTINGS_KEY_HOST_PATH` | 宿主机上 `.settings-key` 文件的路径（默认占位 `./secrets/.settings-key`，相对于本编排目录）。该文件必须是恰好 32 字节的原始二进制密钥，权限 `0600`，属主需与 `api` 容器运行用户一致；容器内以只读方式挂载到 `/data/.settings-key`。生成示例：`umask 077; head -c 32 /dev/urandom > deploy/creative-saas/secrets/.settings-key`（不要打印或提交内容）。 |
| `TOS_BUCKET` | 对象存储 Bucket 名称。 |
| `TOS_REGION` | 对象存储 Region。 |
| `TOS_ENDPOINT` | 对象存储 Endpoint。 |
| `TOS_ACCESS_KEY_ID` | 对象存储 Access Key ID（仅服务端使用，遵循最小权限）。 |
| `TOS_SECRET_ACCESS_KEY` | 对象存储 Secret Access Key（仅服务端使用，禁止写入前端、日志或文档）。 |
| `CANVAS_WEB_SESSION_KEY` | 网页版会话加密密钥（32 字节 raw / 64 位 hex / base64 均可）；可用 `openssl rand -hex 32` 在服务器本地生成，不要回显。 |
| `BEEFTV_WEB_CLIENT_SECRET` | 网页版 OAuth 客户端密钥（至少 16 位字符）。 |
| `BEEFTV_AGENT_HOST_URL` | 内置助手宿主通信地址，`api` 容器可访问。 |
| `BEEFTV_AGENT_HOST_TOKEN` | 助手宿主通信密钥（至少 16 位字符）。 |

### 可选（有默认值，可按机器调整）

| 变量 | 默认值 / 说明 |
| --- | --- |
| `CANVAS_PROFILE` | 默认 `web`（PostgreSQL 网页版模式）；如后端改为其他受支持 profile，显式覆盖。 |
| `CANVAS_DATABASE_DRIVER` | 默认 `postgres`。 |
| `CANVAS_AUTO_MIGRATE` | 默认 `true`。 |
| `CANVAS_SHUTDOWN_TIMEOUT` | 默认 `10m`，同时作为 `api` 的优雅停止宽限期。 |
| `CANVAS_ALLOW_PRIVATE_UPSTREAMS` | 默认 `false`（公网部署默认拒绝私网/回环上游）。 |
| `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` | 默认空；如确需私网上游，在此精确放行主机。 |
| `MEDIA_WORKER_TOKEN` | Worker 访问 API 的凭据（如 `cmd/media-worker` 需要）。 |
| `MEDIA_WORKER_CONCURRENCY` | 默认 `1`，Worker 并发上限。 |
| `MEDIA_WORKER_MEM_LIMIT` | 默认 `4g`，Media Worker 内存上限。 |
| `MEDIA_WORKER_CPUS` | 默认 `2.0`，Media Worker CPU 上限。 |
| `BEEFTV_IMAGE_TAG` | 镜像标签，默认 `latest`；生产建议固定到明确版本并纳入回滚记录。 |
| `GOPROXY` | 默认 `https://goproxy.cn,direct`（大陆构建镜像源）。 |
| `TZ` | 默认 `Asia/Shanghai`。 |
| `BUILD_VERSION` | 可选构建版本号；留空时后端从仓库 `VERSION` 读取。 |

### 生产网络红线

- 本编排**明确不设置 `CANVAS_STRICT_FAKE_IP_DOH`**。该变量仅用于本机 Fake-IP 兼容环境，生产云网络禁止沿用；不要在 `.env`、Compose 或云平台注入该变量。
- 不要把 `.env`、`.settings-key`、TOS 凭据、备份文件提交到 Git 或粘贴到工单/聊天。部署机上限制文件权限，仅允许运维账号读取。
- `api` 以只读挂载 `.settings-key`；丢失或替换该密钥会导致历史加密配置、任务密文与新密钥不匹配，备份与恢复必须成对保管。
- 公网只开放 80/443；数据库 5432、API 8080、Worker 管理端口均不得在安全组或宿主机上对外开放。

## 启动与验证

以下命令在仓库根目录执行（可按实际环境替换 `COMPOSE` 与 `.env` 路径）：

```bash
COMPOSE="docker compose -f deploy/creative-saas/docker-compose.saas.yml --env-file deploy/creative-saas/.env"

# 1. 准备 .env 与只读密钥文件（权限 0600），然后构建并启动
$COMPOSE up -d --build

# 2. 查看容器状态（postgres / api 应显示 healthy）
$COMPOSE ps

# 3. 内网健康检查
$COMPOSE exec api wget -qO- http://127.0.0.1:8080/api/health/ready
$COMPOSE exec postgres sh -c 'pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"'

# 4. 公网 HTTPS 健康检查（首次证书签发可能需要数秒，可查看 caddy 日志）
curl -fsS "https://${SAAS_DOMAIN}/api/health/live"
curl -fsS "https://${SAAS_DOMAIN}/api/health/ready"
$COMPOSE logs --tail=100 caddy
```

验证 Media Worker 镜像中的字幕滤镜与字体（不依赖 T4-B 二进制是否已合入）：

```bash
$COMPOSE run --rm --no-deps --entrypoint ffmpeg media-worker -hide_banner -filters | grep -w subtitles
$COMPOSE run --rm --no-deps --entrypoint sh media-worker -c 'fc-list :lang=zh | grep -i Noto'
```

关于 `/app/media-worker`：`backend/cmd/media-worker`（T4-B）合入后，重新执行 `$COMPOSE build media-worker` 会自动编译并安装到 `/app/media-worker`。在 T4-B 尚未合入时，构建阶段会生成明确报错的占位入口（退出码 78），镜像仍包含完整 FFmpeg/字体环境；也可以在部署时把已编译好的二进制以只读卷挂载到 `/app/media-worker`。`/static/*` 哈希静态资源由 `api` 在 8080 提供，Caddy 负责强缓存头与 TLS 终止。

## 停写备份 PostgreSQL

备份前先停止所有写入者，不要在转码或付费任务执行中直接杀进程。保留上游任务编号与账务/对账状态，确认终态后再停服。

```bash
# 1. 停止入口、API 与 Worker（保留 postgres 运行以便导出）
$COMPOSE stop caddy api media-worker

# 2. 确认没有业务写入连接（结果应只剩当前查询会话）
$COMPOSE exec postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT pid, state FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid();"'

# 3. 导出 PostgreSQL 自定义格式备份（写入备份目录，随后校验）
mkdir -p backups
$COMPOSE exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom --no-owner --no-privileges' \
  > "backups/postgres-$(date +%Y%m%d-%H%M%S).dump"
$COMPOSE exec -T postgres sh -c 'pg_restore --list' < "$(ls -1t backups/postgres-*.dump | head -n 1)" >/dev/null

# 4. 可选：确认无待处理任务后再恢复入口与 Worker
$COMPOSE up -d caddy api media-worker
```

同时必须备份以下内容，并确保与数据库备份属于同一时间点：

1. `BEEFTV_SETTINGS_KEY_HOST_PATH` 指向的 `.settings-key`（与数据库、`api-data` 卷成对保管，丢失后无法解密历史密文）。
2. `api-data` 命名卷（`docker volume ls` 确认实际卷名后，用临时容器只读打包；其中包含媒体/缓存等派生产物）。
3. TOS 对象存储与映射关系（数据库不是 TOS 对象的备份）；对 TOS 使用一致性快照或受控拷贝，并记录对象清单。
4. 本次部署使用的镜像标签/版本、`.env` 的加密备份与备份校验哈希。备份介质需加密并限制访问。

## 回滚步骤

回滚是「匹配版本的代码 + 对应时间点完整数据」的回滚，禁止把旧版本二进制直接指向已经升级的数据库结构，或只恢复数据库而忽略 `.settings-key` / `api-data` / TOS。

1. **冻结现场**：停止入口与写入者 `$COMPOSE stop caddy api media-worker`，记录当前镜像版本与数据库卷；不要删除或覆盖唯一一份故障现场数据，必要时先保留新的数据库卷快照/转储。
2. **恢复数据库**：保持 `postgres` 运行，确认没有任何业务连接后，使用备份转储恢复到干净的数据库（以下为示例，按实际备份路径替换；不要对生产库执行未经确认的删除）：
   ```bash
   $COMPOSE up -d postgres
   $COMPOSE exec -T postgres sh -c 'dropdb -U "$POSTGRES_USER" --if-exists "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" -O "$POSTGRES_USER" "$POSTGRES_DB"'
   $COMPOSE exec -T postgres sh -c 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --no-owner --no-privileges' < backups/<backup-file>.dump
   ```
   若需要保留升级后新数据，先把当前数据库卷另存为独立卷/备份，再在新卷上恢复旧备份，不要直接覆盖唯一副本。
3. **恢复密钥与数据卷**：将同一时间点的 `.settings-key` 放回 `BEEFTV_SETTINGS_KEY_HOST_PATH`（权限 `0600`、属主与 `api` 容器用户一致），并把对应的 `api-data` 卷恢复到旧版本匹配的状态。
4. **切回旧版本镜像**：将 `BEEFTV_IMAGE_TAG` 或代码/构建产物切换到备份记录中的上一稳定版本，重新执行 `$COMPOSE up -d --build`（至少重建 `api` 与 `media-worker`；如镜像内容已变化，使用 `--no-cache` 或固定镜像 ID）。
5. **验证**：重复「启动与验证」中的 `$COMPOSE ps`、`/api/health/live`、`/api/health/ready`、PostgreSQL 就绪检查，并核对登录、旧画布、素材读取、任务历史与 TOS 资源访问；保留升级后数据与备份文件，等待人工确认后再决定后续迁移。

## 常见问题

- **Caddy 无法签发证书**：检查 `SAAS_DOMAIN` 是否只写域名、DNS 是否已生效、云安全组与宿主机防火墙是否放行 80/443，并查看 `$COMPOSE logs caddy`；不要改用关闭 TLS 的方式绕过。
- **API 启动失败或无法解密**：检查 `.settings-key` 长度必须为 32 字节、只读挂载路径与宿主机属主/权限，以及 `DATABASE_URL` 中密码的 URL 编码；不要删除 `.settings-key` 让程序自动生成新密钥。
- **上传返回 413**：确认 Caddyfile 中 `request_body` 上限与实际业务配置一致，并检查外层云负载均衡/WAF 的大小限制。
- **SSE 不实时**：确认请求路径精确命中 `/api/tasks/*/text-events`（或系统模型事件流）的 SSE 规则，且没有在全局范围内关闭压缩或强加超时。
- **Media Worker 资源占满**：检查 `MEDIA_WORKER_MEM_LIMIT` / `MEDIA_WORKER_CPUS` / `MEDIA_WORKER_CONCURRENCY`，并查看 `$COMPOSE logs media-worker`；不要通过放宽数据库或 API 的公开端口来分流。
