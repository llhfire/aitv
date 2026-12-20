# 运行、数据备份与故障恢复

## 接管前的运行边界

- 先确认实际部署采用独立发布目录与 systemd，还是 `deploy/docker-compose.prod.yml`。两套方式的进程、挂载和回滚步骤不同。历史运行记录不能替代现场清点。
- 直接运行创意预览时 `-oneclick-worker` 默认关闭。正式 Compose 入口默认打开一键队列消费。演练必须显式关闭并隔离其他进程与外部模型出口。仅停一个实例不足以阻止其他实例取单。
- [发布目录清理](../../deploy/maintenance/retention.md)只适用于对应的单机部署。按最新五个完整版本加受保护版本保留，实际可能多于五个。定时器每小时检查，部署和清理共用发布锁。先预演，核对当前服务、回滚指针及磁盘余量。对象存储、数据库、上传素材和备份另有生命周期。代码存在不代表目标机启用了定时器。
- 已知生成任务的上游 ID 只用于原任务查询。复核中断可能没有请求回执，先按[故障分流表](production-flow.md)处理。下文“零重复提交”仅适用于满足取回条件的生成步骤。

本文以 `backend/cmd/creative-preview/main.go`、`backend/cmd/media-worker/` 与 `backend/internal/creativepreview/` 当前实现为准。部署速查与生产编排见 [`deploy/README.md`](../../deploy/README.md)；上线前未完成项见 [validation.md](validation.md)。

## 1. 本机开发与预览

### 1.1 前置条件

- 已按 [README.md](README.md) 完成构建：`web/dist`（或任意固定构建目录）与 `creative-preview` 二进制。
- 数据根目录 `<DATA_ROOT>` 必须已存在、为绝对路径的非符号链接目录，并包含标记文件 `.creative-preview-only`（内容精确为一行 `creative-preview-v1`）。不要复用未带标记的原系统目录，也不要把标记直接补到生产数据目录。
- SQLite 模式下 `<DATA_ROOT>/accounts.sqlite` 必须已存在且是普通文件（非符号链接），服务不会创建空账号库；启用 `-tos-env-file` 时还会要求 `<DATA_ROOT>/media-import.sqlite` 存在。
- 私有 TOS 配置文件必须是绝对路径的普通文件（非符号链接），权限不得允许组或其他用户访问（如 `0600`）；字段为 `TOS_BUCKET`、`TOS_REGION`、`TOS_ENDPOINT`、`TOS_ACCESS_KEY_ID`、`TOS_SECRET_ACCESS_KEY`。
- Node.js 22+ 供内置 `agent-host/` 使用；`agent-host/` 需已有 `node_modules` 与 `server.mjs`。FFmpeg/ffprobe 需在 `PATH`（或通过 `CANVAS_FFMPEG_PATH` / `CANVAS_FFPROBE_PATH` 指定，见 `internal/mediatools`）；字幕烧录需要 `subtitles` 或 `ass` 滤镜及中文字体。
- 官方模型协议插件目录由 `CANVAS_OFFICIAL_PLUGIN_DIR` 显式指定或按可执行文件位置回退探测（`plugin-packages/`、macOS `../Resources/plugin-packages/`、`/app/plugin-packages`）。目录中须有已构建的 `*.beeftv-plugin` 归档（由 `sh plugin-packages/build-packages.sh <PLUGIN_DIR>` 生成；仅含源码子目录不算已安装）。使用随包应用插件时还需按发布布局保留 `agent-host/bundled-plugins/`；目录缺失或缺少归档会导致协议插件不可用，启动前应核对文件存在。
- 首次启动会执行数据库自动迁移（账号/组织/模型/定价/外部配置/商务表、画布任务表、画布文档库与带货表），**先备份再启动**。

### 1.2 `creative-preview` 参数与环境变量

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-root` | — | 空（必填） | 绝对路径隔离数据根目录；须含合法标记；SQLite 模式须有既有 `accounts.sqlite`。 |
| `-host` | — | `127.0.0.1` | 浏览器公开主机名。非 `-prod` 时只能是回环地址、`localhost` 或单标签小写 `.localhost`（如 `creative.localhost`）；`-prod` 时不限制回环但 `-origin` 必须是非回环 HTTPS。 |
| `-port` | — | `8894` | HTTP 监听端口（1–65535）。 |
| `-origin` | `CREATIVE_ORIGIN`，回退 `CANVAS_WEB_PUBLIC_ORIGIN` | 非生产为空时按 `http://<host>:<port>` 生成 | 公网浏览器来源（scheme + host，可含端口）。决定 Cookie/Origin 校验和助手宿主来源；`-prod` 下必须是无 userinfo、无路径/查询/片段、非回环的 `https://` 地址。 |
| `-listen` | `CREATIVE_LISTEN_HOST` | `127.0.0.1` | 实际监听地址；按 IP 自动选择 `tcp4`/`tcp6`。非生产请保持回环；生产可设为 `0.0.0.0` 并由反向代理接入。 |
| `-canvas-dist` | — | 空（不挂载前端） | 已构建前端的绝对路径目录；见 1.4 约束与升级流程。 |
| `-tos-env-file` | — | 空 | 私有 TOS 配置文件；启用后加载旧归档/素材 TOS 存储，生产或预览均建议使用。 |
| `-oneclick` | — | `false` | 挂载一键制作路由与页面；必须同时配置 TOS（`-tos-env-file`），否则启动报错「后台任务需要已配置的 TOS 素材存储」。 |
| `-oneclick-worker` | — | `false` | 在同一进程中运行一键制作持久队列 worker；必须同时开启 `-oneclick`。开启后可能恢复既有队列并调用付费模型，启动前先检查待执行任务、阶段模型验证与价格。 |
| `-canvas-agent` | — | `true` | 启动内置画布助手宿主（本机 `node agent-host/server.mjs`，使用随机回环端口与随机 token）。找不到 `agent-host` 或启动失败时仅记录日志并降级为纯画布模式。 |
| `-agent-host-dir` | `CREATIVE_AGENT_HOST_DIR`（参数优先） | 探测 `./agent-host`、`../agent-host` 等以及可执行文件上级目录 | 显式指定 `agent-host` 目录（须含 `server.mjs` 与 `node_modules`）。 |
| `-database-url` | `CREATIVE_DATABASE_URL` | 空（SQLite） | 以 `postgres://` 或 `postgresql://` 开头的 PostgreSQL 连接串；设置后账号/运营、一键任务与预算、带货、TOS 元数据与旧归档映射、画布任务共用该库。其他协议直接拒绝启动。 |
| `-prod` | `CREATIVE_PROD_MODE=1` 或 `true` | `false` | 生产模式；启用安全 Cookie（HTTPS 下 `Secure`）、禁止回环模型/HTTP 助手等宽松开关，并执行更严格的来源校验。仍要求 `-root` 标记；PostgreSQL 模式下不再要求 `accounts.sqlite`。 |
| — | `CREATIVE_ALLOW_LOOPBACK_MODELS=1` | 未设置 | 仅本机联调放行回环 HTTP 模型端点；`-prod` 启动时明确拒绝。 |
| — | `CANVAS_STRICT_FAKE_IP_DOH=1` | 未设置 | 本机 Fake-IP 兼容开关；`-prod` 启动时明确拒绝，生产网络不得沿用。 |
| — | `CANVAS_OFFICIAL_PLUGIN_DIR` | 按可执行文件位置探测 | 官方模型协议插件目录，须为含已构建 `*.beeftv-plugin` 归档的可读目录（由 `sh plugin-packages/build-packages.sh <PLUGIN_DIR>` 生成）；仅含源码子目录或目录不存在会使相关协议插件不可用。 |
| — | `CREATIVE_MAX_CONCURRENT_UPLOADS` | 代码默认值 | 上传并发闸门（参见 `internal/creativepreview/media_api.go`）。 |
| — | `CREATIVE_MAX_ACTIVE_ONECLICK_JOBS` | `5` | 每账号同时处于 `queued`/`running` 的一键制作任务上限（1–100；非法或越界回退默认）；超限确认报价/补跑返回 `429` 与 `Retry-After: 30`。 |

以下需要区分：`deploy/docker-compose.prod.yml` 中的 `CANVAS_ALLOW_PRIVATE_UPSTREAMS`、`CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`、`CANVAS_FFMPEG_PATH`、`CANVAS_FFPROBE_PATH`、`CREATIVE_MAX_ACTIVE_ONECLICK_JOBS` 会被 `creative-preview` 读取；`MEDIA_WORKER_API_URL` 仍是预留变量，当前不会被 `creative-preview` 消费；遗留的 `BEEFTV_AGENT_HOST_*` 不由 `creative-preview` 读取。

启动示例（主机、端口、来源和根目录均为运行时可变占位符；不要把真实服务器地址、端口或私有路径写进公开文档）：

```bash
CANVAS_OFFICIAL_PLUGIN_DIR="<PLUGIN_DIR>" \
"<BUILD_ROOT>/creative-preview" \
  -root "<DATA_ROOT>" \
  -host "<HOST>" -port "<PORT>" \
  -origin "<ORIGIN>" \
  -listen "${CREATIVE_LISTEN_HOST:-127.0.0.1}" \
  -canvas-dist "<LIVE_DIST>" \
  -tos-env-file "<PRIVATE_TOS_ENV>" \
  -oneclick
```

### 1.2.1 可复用启动流程（先备份、默认不启 worker）

1. **确认没有遗留写入者并核对真实队列状态**。先看进程/工作区锁与既有任务；不要只看 `/api/oneclick/jobs/capabilities`（它只表示 worker/配置是否可用，不证明队列为空）。通过管理员 `GET /api/admin/tasks?status=active&source=all` 或对目标库只读查询核对真实队列状态：
   ```bash
   sqlite3 -readonly "$DATA_ROOT/accounts.sqlite" \
     "SELECT status, COUNT(*) FROM creative_oneclick_jobs GROUP BY status;
      SELECT status, COUNT(*) FROM creative_oneclick_budget_quotes GROUP BY status;
      SELECT status, COUNT(*) FROM creative_oneclick_budget_lines GROUP BY status;"
   sqlite3 -readonly "$DATA_ROOT/canvas-tasks.sqlite" \
     "SELECT status, COUNT(*) FROM creative_canvas_tasks GROUP BY status;"
   ```
   PostgreSQL 模式在共享库执行同表查询。重点关注 `creative_oneclick_jobs`/`creative_canvas_tasks` 的 `queued`/`running`/`needs_attention`、`creative_oneclick_budget_quotes` 的 `reserved` 与 `creative_oneclick_budget_lines` 的 `inflight`；有付费任务执行或结果待核对时先停在原进程/先核对，不要带未知任务重启。
2. **启动前备份所有 SQLite**（服务已停止或无写入者时执行；备份目录必须新建，不覆盖旧备份）。在自动迁移/启动之前，对每份 SQLite 使用 `.backup` 生成快照并校验 `PRAGMA quick_check;` 返回 `ok`；同时复制 `.settings-key`、`canvas/` 与 `agent-host-data/`（若存在）。完整命令与恢复核对见 2.2/2.3 与 3.3；PostgreSQL 模式另做 `pg_dump --format=custom` 与 `<DATA_ROOT>` 文件备份。
   ```bash
   BACKUP_DIR="<NEW_BACKUP_DIR>"
   mkdir -p "$BACKUP_DIR"
   for rel in accounts.sqlite media-import.sqlite canvas/open_ai_canvas.db canvas-tasks.sqlite; do
     src="$DATA_ROOT/$rel"
     [ -f "$src" ] || continue
     mkdir -p "$BACKUP_DIR/$(dirname "$rel")"
     sqlite3 "$src" ".backup '$BACKUP_DIR/$rel'"
     sqlite3 "$BACKUP_DIR/$rel" 'PRAGMA quick_check;'
   done
   ```
   任何备份或校验失败都应中止启动并保留现场；不能只复制 `.db` 主文件而遗漏 `-wal`/`-shm`，也不能用未备份的数据目录直接触发迁移。
3. **核对运行前提与插件目录**：`<DATA_ROOT>` 绝对路径非符号链接且含 `creative-preview-v1` 标记；SQLite 模式 `accounts.sqlite`（及启用 TOS 时的 `media-import.sqlite`）存在；私有 TOS 文件权限不向组/其他开放；`<PLUGIN_DIR>` 存在且含已构建 `*.beeftv-plugin`（除非使用自动探测布局）；`<LIVE_DIST>` 为有效前端构建；`agent-host` 与 FFmpeg 能力按 1.1 核对。`<HOST>`、`<PORT>`、`<ORIGIN>` 按实际运行环境替换，且 `-origin` 必须与浏览器访问的协议、主机和端口一致；生产环境见 3.1 的 `-prod` 要求。
4. **默认关闭 worker 启动**：示例不带 `-oneclick-worker`（或显式设为 `false`）。`-oneclick` 只挂载页面/API，不自动消费持久队列；需要消费时先用管理员接口/只读查询确认真实队列无意外任务、所有使用的阶段模型已验证且价格已配置，再单独开启 `-oneclick-worker`，或用 `cmd/media-worker` 队列模式独立消费。开启 worker 可能恢复既有队列并调用付费模型。单个一键制作 worker 最多同时执行两条已确认的独立任务，空位释放后按队列顺序领取下一条。每条任务分别续租和结算。每个账号的排队与运行合计上限由 `CREATIVE_MAX_ACTIVE_ONECLICK_JOBS` 控制，默认 5 条。部署多个 worker 时需合并评估模型渠道并发量。
5. **启动后复核**：确认进程监听与来源，`GET /api/health/live` 返回 200 且 `GET /api/health/ready` 返回 200 与 `checks.database = true`（数据库异常时返回 503）；再确认管理员会话和工作区绑定正常，检查 `/api/oneclick/jobs/capabilities`、`/api/admin/tasks` 摘要与队列状态是否仍符合预期；不要以健康检查或页面可打开替代付费模型、SSE、素材与任务链路的真实验收。

本机预览实例使用隔离工作区数据，启用 TOS、`-oneclick` 与 `-oneclick-worker`；若本机代理使用 Fake-IP/TUN DNS，须在非生产启动时显式设置 `CANVAS_STRICT_FAKE_IP_DOH=1`，否则严格公网链接校验会把 TOS 签名域名解析到的 Fake-IP 判定为保留地址并拒绝参考素材链接。主机、端口、来源与根目录均按上面的运行时占位符处理，不在公开文档固化。切换数据目录或升级前仍必须先核对队列并备份。

### 1.3 本机数据文件与主要目录

`<DATA_ROOT>` 下与本服务相关的持久数据（SQLite 模式）：

| 路径 | 内容 | 备注 |
| --- | --- | --- |
| `.creative-preview-only` | 隔离标记 | 内容必须为 `creative-preview-v1\n`；缺失/不符拒绝启动。 |
| `accounts.sqlite` | 账号、会话、组织/成员、企业入驻申请、推广归属分配、邀请码、系统设置、审计、积分账本、模型渠道/目录/阶段/场景价格、外部接口加密配置、一键任务/步骤/报价/预算、带货项目与商品缓存 | SQLite 模式必需且须预先存在；PostgreSQL 模式下该文件不再使用（对应表在 PG 库）；启动自动迁移新增 `creative_enterprise_applications` 与 `creative_promotion_assignments`。 |
| `media-import.sqlite` | 旧素材归档元数据与对象映射（`legacyimport`） | 指定 `-tos-env-file` 且非 PostgreSQL 模式时必需；PostgreSQL 模式下 `legacyimport` 表迁入 PG 库。 |
| `canvas/open_ai_canvas.db` | BeefTV 画布文档数据库（画布、节点、文件夹、项目、画布历史）与 `canvas/` 下的画布工作区资源 | **即使使用 `-database-url` 仍为本地 SQLite**（`bootstrap.Open(ProfileServer, DataDir=<root>/canvas)` 未接入 PG）。 |
| `canvas-tasks.sqlite` | 画布/带货生成任务（`canvasTaskRow`、SSE 文本草稿、输出、outcome、上游任务 ID） | SQLite 模式位于 `<DATA_ROOT>` 根；PostgreSQL 模式通过共享连接写入 PG 库（`opts.TaskDB = db`）。 |
| `model-keys/.settings-key` | 32 字节原始 AES-GCM 工作区密钥 | 渠道/阶段/外部接口密文依赖此密钥；缺失或替换会导致既有密文无法解密。全新目录首次加密写入时才生成。 |
| `agent-host-data/` | 内置助手 `agent-host` 的 Durable SQLite 会话数据 | 需要保留助手历史时纳入备份。 |
| `media-import-temp/`、`compose-temp/` | 一次性下载/合成临时目录 | 属运行临时状态，不应当作唯一数据副本；避免在任务进行中删除。 |

PostgreSQL 模式下仍必须持久化并备份 `<DATA_ROOT>` 中的标记文件、`canvas/`（含 `open_ai_canvas.db` 与资源）、`model-keys/.settings-key`、`agent-host-data/`（若使用）以及 `agent-host` 目录；`accounts.sqlite`、`media-import.sqlite`、`canvas-tasks.sqlite` 不再使用。

### 1.4 前端静态资源挂载与热升级（保留旧 `static/` 哈希分块）

`MountCanvasUI` 在启动时读取 `-canvas-dist` 下的 `index.html`：

- 入口 HTML ≤ 1MB；首个 `type="module"` 脚本与所有 `rel="stylesheet"` 链接必须指向 `static/` 下的 `fs.ValidPath` 路径，且对应文件必须作为普通文件存在，否则启动失败（`画布界面入口或样式缺失` / `画布界面资源缺失`）。路径不得包含 `?`、`#`、反斜杠。
- 服务端只为 `/static/`、`/fonts/`、`/icons/`、`/images/`、`/canvas/models/` 提供静态文件（GET/HEAD，单文件 ≤ 64MB），其余路径走受保护页面路由；页面 HTML 由服务端模板生成并下发随机 nonce 的 CSP（`script-src 'nonce-...' 'strict-dynamic' 'self'`、`connect-src 'self'`、`frame-ancestors 'none'`）。
- 已认证的 SPA 页面路由包括 `/canvas`、`/canvas/:id`、`/studio/*`、`/tasks`、`/library`、`/credits`、`/promoter`、`/archive`、`/assets`、`/admin/*` 等；未认证访问页面会 303 重定向到 `/`（登录/注册页）；非管理员访问 `/admin*`、`/operations` 返回 403，非推广员访问 `/promoter` 返回 403。

安全升级步骤（服务运行时不要清空或直接替换正在使用的 `-canvas-dist` 目录）：

1. 在独立目录执行 `cd web && bun install --frozen-lockfile && bun run build`，生成新构建（`index.html` + 哈希化 `static/` 资源）。
2. 校验新 `index.html` 的 module 脚本与 stylesheet 均位于 `static/`，且相应文件存在。
3. 将新构建产物**覆盖复制**进 `-canvas-dist`，但**不删除**旧的 `static/` 哈希文件（用增量复制/不启用删除的同步方式）。旧页面标签页仍会请求旧 chunk、字体、图片与样式。
4. 优雅重启 `creative-preview`（SIGINT/SIGTERM）；进程在启动时读取新的 `index.html` 并捕获新的入口/样式路径，刷新后使用新版本。运行中覆盖 `index.html` 不会让已启动进程切换入口。
5. 至少保留旧静态文件跨过当前在线页面可能请求的周期；确认长期无旧版本访问后再人工清理旧哈希文件。回退时恢复上一版 `index.html`（旧静态文件仍在）并重启，或把 `-canvas-dist` 指回保留的上一版目录。

## 2. 备份与恢复（本地多 SQLite）

### 2.1 一致停机

1. 先确认一键任务与画布任务没有 queued/running 的付费执行；记录已知 `external_task_id` 与待核对状态。不要在有付费任务执行时直接杀进程。
2. 向 `creative-preview` 发送一次 SIGINT/SIGTERM：HTTP 服务器最多等待 10 秒优雅关闭；若开启 `-oneclick-worker`，同时通知 worker 取消并最多等待 10 秒收尾（超时会记录「后台任务未能在限定时间内停止」）。`media-worker` 队列/HTTP 模式等待 15 秒收尾。
3. 等待进程退出并确认没有遗留写入者（包括独立的 `media-worker` 队列进程）；确认工作区锁已释放。
4. 默认停机后做文件级备份；如需在线备份，必须对所有 SQLite 使用 SQLite 在线备份 API（`.backup`）并在同一写入窗口协调 TOS 对象，不能只复制 `.db` 主文件而遗漏 `-wal`/`-shm`。

### 2.2 停机后备份命令

以下命令在确认无写入者后运行，输出目录必须为新目录；任何步骤失败应中止并保留现场：

```bash
mkdir -p "$BACKUP_DIR"
for rel in accounts.sqlite media-import.sqlite canvas/open_ai_canvas.db canvas-tasks.sqlite; do
  src="$DATA_ROOT/$rel"
  [ -f "$src" ] || continue
  dst="$BACKUP_DIR/$(printf '%s' "$rel" | tr '/' '_')"
  sqlite3 "$src" ".backup '$dst'"
  sqlite3 "$dst" 'PRAGMA quick_check;'   # 必须返回 ok
done

# 密钥与画布工作区资源（权限保持私有，不打印内容）
install -d -m 700 "$BACKUP_DIR/model-keys"
install -m 600 "$DATA_ROOT/model-keys/.settings-key" "$BACKUP_DIR/model-keys/.settings-key"
cp -a "$DATA_ROOT/canvas" "$BACKUP_DIR/canvas"
[ -d "$DATA_ROOT/agent-host-data" ] && cp -a "$DATA_ROOT/agent-host-data" "$BACKUP_DIR/agent-host-data"
```

除上述内容外还必须成对备份：TOS 桶内对象及对象清单/生命周期配置、私有 TOS 配置文件或环境变量注入值、PostgreSQL 部署的 `pg_dump --format=custom` 归档（见 3.2）、网关/域名证书配置。备份完成后在独立目录试恢复并用匹配版本启动核对；`quick_check` 只能证明 SQLite 文件结构完整，不能替代跨库/TOS 一致性核对。

### 2.3 恢复顺序

1. 使用匹配版本的二进制与对应时间点的数据/密钥/对象；回退是「代码 + 数据 + 密钥 + 对象」整体回退，不能只替换二进制。
2. 在隔离目录恢复 `accounts.sqlite`、`media-import.sqlite`、`canvas/`（含 `open_ai_canvas.db`）、`canvas-tasks.sqlite` 与 `model-keys/.settings-key`，核对目录标记与文件权限。
3. 对每个恢复后的 SQLite 执行 `PRAGMA quick_check;`；检查账号、组织、任务与账本记录可读，管理员可登录，`/api/web/model-config` 可返回托管模型，旧素材/对象可读。
4. 恢复 PostgreSQL 时先用同一时间点归档，再启动服务让自动迁移补齐结构；禁止用旧二进制直接指向已升级的库结构。

## 3. 生产部署速查（详细见 `deploy/README.md`）

### 3.1 `-prod` 模式要求

```bash
"<BUILD_ROOT>/creative-preview" \
  -prod \
  -root "<DATA_ROOT>" \
  -listen 0.0.0.0 -port 8894 \
  -host example.com \
  -origin https://example.com \
  -database-url "postgres://<user>:<password>@<pg-host>:5432/<db>?sslmode=require" \
  -canvas-dist "<LIVE_DIST>" \
  -tos-env-file "<PRIVATE_CONFIG_DIR>/tos.env" \
  -oneclick
```

- `-prod`（或 `CREATIVE_PROD_MODE=1|true`）要求 `-origin`/`CREATIVE_ORIGIN` 为非回环 HTTPS，且不含路径、查询、片段或 userinfo；日志与错误中不会输出连接串密码。
- `-prod` 会拒绝 `CREATIVE_ALLOW_LOOPBACK_MODELS=1` 与 `CANVAS_STRICT_FAKE_IP_DOH=1`，并将 Cookie 设为 HTTPS `Secure`；非生产模式才允许回环 HTTP 浏览器源。
- 使用 `-database-url` 时账号/运营、一键队列与预算、带货、TOS 元数据、画布任务均在 PostgreSQL；画布文档库仍是本地 `<DATA_ROOT>/canvas/open_ai_canvas.db`，`.settings-key` 仍是 `<DATA_ROOT>/model-keys/.settings-key`。备份必须同时涵盖 PG 归档与 `<DATA_ROOT>`。
- 生产必须由 HTTPS 反向代理终结 TLS（Caddy 配置见 `deploy/Caddyfile.prod`），只对外暴露 443/80；`-listen` 端口不要直接暴露公网。`-prod` 仅校验来源与环境，不替代理做 TLS。
- **仓库部署模板入口**：`deploy/Dockerfile.api` 与 `deploy/docker-compose.prod.yml` 已切换为 `cmd/creative-preview`（`-prod`、非回环 HTTPS `-origin`、PostgreSQL、Vite 构建产物与 `agent-host` 打包、`/data` 持久卷与 `.creative-preview-only` 标记、只读挂载 `/data/model-keys/.settings-key`、入口脚本生成 0600 TOS 私有配置文件、`/api/health/live` 与 `/api/health/ready` 健康检查）；`deploy/creative-preview-entrypoint.sh` 负责参数组装。模板现状不等同于线上实际部署，也尚未在 Docker daemon 可用环境中完成镜像构建与容器联调；正式切换前须按 [`deploy/README.md`](../../deploy/README.md) 先备份、核对旧卷/旧密钥与队列状态，并在目标环境验证容器构建、健康检查、HTTPS/Caddy 转发、SSE 不缓冲与完整登录/任务流程。
- **当前部署**为 `20261219-prompt-011d496de0be`，使用 systemd 独立发布目录。回滚可用的上一版为 `20261219-frames-40dd51f579bf`。备份与本次公网验证见 [validation.md](validation.md) 1.12。
- **上一版发布记录（2026-12-19）**：阶段五与阶段六改动已提交推送并按 systemd 独立发布流程部署到目标环境；随后时间线导出修复、参考广告按镜头命中片段编辑与达人带货编辑/分享分支合并后再次部署为 `20261219-hit-edit-merge`（重启前核对无活跃一键/画布任务，备份 unit、旧二进制与四库 SQLite 快照且 `quick_check` 正常，离线 Go 缓存编译 `cmd/creative-preview`，服务以 `-prod` 运行且一键 worker 已启用；本地与公开入口 `/api/health/live`、`/api/health/ready` 返回 200，`creative_edit_hit_plans` 表已创建，分享页资源与 `/s/commerce/:token` 路由可达）。部署后已于 2026-12-19 通过 6 个 Pi + WebMCP 子代理并行完成生产登录态路由烟测、管理员页面渲染、时间线导出/归档/持久化与带货脚本编辑/导出/分享/撤销验收（见 [validation.md](validation.md) 1.7）。本轮发现待处理项：生产 `parse-goods` 返回 502 `goods_fetch_failed`（外部数据接口上游或配置待核对）；仅手动 Brief 无商品时 `generate-plan` 返回 `goods_required` 且无手工商品入口；任务提醒横幅遮挡阶段二底部主按钮；`certificateNote` 未在预览/分享展示；已登录页面 `GET /api/assets` 等路由 404；反向代理暴露 nginx 版本头；`/studio/reference` 首次导航偏慢。仍未完成真实付费上游验收（参考广告命中片段编辑、带货槽位生成/成片渲染）与生产 `vision` 阶段配置验证；参考广告命中片段编辑线上使用前需确认 `vision` 阶段已验证且报价接口反向代理读超时覆盖前端 180 秒视觉分析等待。仓库 `deploy/` Compose 模板仍未完成镜像构建与容器联调，当前线上不是通过该模板运行。

### 3.2 Media Worker 与许可证边界

- `media-worker` 有两种互斥模式：
  - **队列模式**：消费一键制作持久队列，不开放 HTTP。PostgreSQL 下通过 `-dsn` 或 `DATABASE_URL` 连接同一库（必要时 `-db-driver postgres`），必须用 `-key-dir <DATA_ROOT>/model-keys`（或 `MEDIA_WORKER_KEY_DIR`）指向含 `.settings-key` 的目录；SQLite 下 `-root` 指向隔离目录（自动使用 `<root>/model-keys`），也可用 `-tos-env-file`/`CREATIVE_TOS_ENV_FILE` 指定私有 TOS 文件。启动前检查待执行任务与上游配置。
  - **HTTP 模式**：`MEDIA_WORKER_MODE=http` 或 `-media-http`，强制要求 `MEDIA_WORKER_TOKEN`，监听 `MEDIA_WORKER_HTTP_ADDR`（默认 `127.0.0.1:8090`），提供 `/healthz`、`/v1/probe`、`/v1/keyframes`、`/v1/reframe`、`/v1/transcribe`。当前 `creative-preview` 的工具箱与带货渲染在 API 进程内直接调用 `internal/mediatools`/FFmpeg，Go 代码**尚未消费** `MEDIA_WORKER_API_URL`，编排中的该地址是预留项。
- 生产镜像 `deploy/Dockerfile.media-worker` 基于 Debian Bookworm，安装带 `libass9` 的 FFmpeg/ffprobe 与 `fonts-noto-cjk`，构建期校验 `subtitles` 滤镜与 Noto 中文字体；队列模式可用 `media-worker -check-runtime -require-subtitles` 自检。macOS 本机若 FFmpeg 缺少 `subtitles`/`ass` 滤镜，带货成片会自动降级为不烧录字幕（`BurnedSubs=false`），不会产生虚假字幕成功状态。
- 许可证口径：本项目已获商业合规授权，第三方开源侧车许可边界详见 [`deploy/README.md`](../../deploy/README.md) 与 [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)。

### 3.3 生产备份与恢复

- 先停写（`caddy`/入口、`creative-preview`、`media-worker`），再执行 `pg_dump --format=custom` 并校验归档可读；同时备份 `<DATA_ROOT>`（`canvas/open_ai_canvas.db`、画布资源、`model-keys/.settings-key`、`agent-host-data/`）与 TOS 对象清单。
- 恢复按「匹配版本代码镜像 + PG 归档 + 同一时间点 `<DATA_ROOT>` 密钥/文件 + TOS 对象」成对执行；不覆盖唯一故障现场。
- `creative-preview` 的模型加密密钥位于 `<DATA_ROOT>/model-keys/.settings-key`；`deploy/docker-compose.prod.yml` 通过 `BEEFTV_SETTINGS_KEY_HOST_PATH` 只读挂载到 `/data/model-keys/.settings-key`。切换或迁移数据卷后必须先验证既有密文可解密，不能直接把「加密失败」当成重配模型即可解决。

## 4. 任务故障处理与恢复

### 4.1 重启后的孤儿任务对账

每次 `creative-preview` 启动并打开画布任务库后执行 `reconcileOrphanedTasks()`，将数据库中仍为 `queued`/`running` 的历史任务改成终态（并累加 `canvasTasksOrphanReconciled` 指标）：

- **没有外部任务 ID**：`status=failed`、`stage=interrupted`、`error_code=server_restarted`、错误文案「服务已重启，任务未完成，请点击重试」、`outcome` 为 failed。因为从未获得上游任务 ID，可让用户重新发起（会重新扣费/提交，按业务确认）。
- **已有外部任务 ID**：`status=failed`、`stage=recovery_stopped`、`error_code=delivery_paused`、错误文案「服务已重启，原上游任务已保留，请点击「继续取回」查询结果（不会重复提交）」、`outcome` 为 `{"phase":"retrievable","regenerate":"blocked","reason":"provider_result_pending"}`。此时**不要重新生成或手工退费**，使用「继续取回」。

### 4.2 上游视频任务「零重复提交」取回

- 普通用户接口：`POST /api/tasks/:id/recover`；管理员接口：`POST /api/admin/tasks/:source/:id/action`（动作 `recover`，`source` 为 `canvas` 或 `commerce`）。
- 仅当任务类型为 `canvas_video`、状态为 `failed`、`external_task_id` 非空（用户接口还要求未 cancelled）时允许取回；管理员接口同样校验 `canvas_video`/`failed`/外部 ID。
- 取回只把状态改回 `running`/`stage=polling`，清空错误并调用 `resumeCanvasVideoTask` 对原上游任务轮询；**不会重新提交生成请求、不会再产生一次上游扣费**。成功时写回结果并累加 `canvasTasksRecovered`（用户路径计数；管理员路径当前未单独累加该指标）。若上游最终失败，任务落回 failed，可按原任务状态或管理员重试处理。
- 画布任务与一键任务的计费/取回策略不同：一键任务的阶段报价在确认预算时从任务所有者 `Account.credits` 扣减并写 `generation_budget` 账本，步骤结算/退款写 `generation_budget_refund`；不要用画布任务的取回流程替代一键任务队列恢复。
- `/api/tasks/:id/text-events` 是文本任务 SSE，续传使用递增事件 `id`（`Last-Event-ID` 或 `?after=`），不是任务 ID；反代只对明确 SSE 路径关闭缓冲。

### 4.3 视频模型协议、幂等续查与失败/计费口径

#### 两条独立的视频时长策略

- **`video_protocol=sub2api` 的异步生成协议**（仅允许绑定在 `video_generate` / `video_edit` 阶段；端点规格见 `internal/creativestudio/model_stages.go` 与 `internal/protocol/sub2api_video.go`）：仅参考图片时为 **5–30 秒整数**或 `-1`（自动），`0` 按默认 5 秒；带任意参考视频或音频时为 **4–30 秒整数**或 `-1`；支持分辨率 `720p`/`1080p`/`1k`/`2k`/`4k`；比例 `16:9`、`9:16`、`1:1`、`4:3`、`3:4`、`21:9`（及空/adaptive）；显式 `generate_audio=false` 被拒绝；协议层纯图片参考上限 10 张（一键 Seedance 路径全局参考总数另限 9 张，画布 Sub2API 路径按协议校验）。协议不支持的时长/比例/分辨率在发送前本地拒绝。画布编辑任务仍走既有异步 `/api/v3/contents/generations/tasks` 路径并固定 `duration=-1`、`ratio=adaptive`、`resolution=720p`、仅 1 段原视频。
- **一键参考广告「编辑原视频」命中片段异步协议**（`internal/oneclick/edit_hits.go`、`edit_plan.go`、`seedance.go`、`long_video.go`、`composer_long.go`、`executor_long.go`）：仅允许 `ad-reference` 的 `referenceMode=edit`（省略或 `edit`）使用 `video_protocol=sub2api` 的 `video_edit` 阶段，模型绑定与命名要求不变。服务端在报价阶段先调用已配置并验证的 `vision` 阶段视觉模型（OpenAI 兼容 `chat/completions`，需管理员配置验证；接口未配置时报价失败）按原片约每秒抽帧识别命中编辑目标的整秒片段，并在本地用 FFmpeg 检测镜头切换点，将命中区间与每秒 30 帧的镜头切点一同缓存到 `creative_edit_hit_plans`（`spans` + `shot_cuts`，按 owner、原片、指令、参考图、时长与提示词版本哈希复用）；无命中直接拒绝报价。命中片段不足 4 秒向相邻片段扩展，重叠或相邻合并；切分按真实镜头边界进行：命中区间内镜头切点作为分段边界，一镜到底的连续镜头最多 30 秒保持完整，单个连续镜头超过 30 秒均分为不超过 30 秒的整秒段，短镜头片段按切点合并为 4–30 秒有效段，无法合法分组时回退均衡整秒切分，最多 12 段（超过时回退为命中总范围均衡切分）；整片一段命中保持单个 `reference-edit`，否则为 `reference-edit-01..NN`（`video_edit`）+ `reference-merge`（`local_compose`）。切分使用原片任意整秒区间（`editsegrange:<job>:<start>:<end>` 确定性资源），整秒范围可重叠，实际送模前仅保留命中帧及声音，首尾定帧补齐，输出区间不重叠；合并 `ComposeEditedTimeline` 保留未命中区间原片画面、按原始时间槽对齐每段编辑结果，并恢复原片整段音轨，按 30 fps 对齐原片（偏差阈值 0.04 秒）。原片时长、画幅、参考图/音频约束沿用 4–180 秒合同（支持非整秒，末段补足上下文后按原始帧数回贴）。可选全长遮罩及校正视频，按段在合并前做视觉抽查，失败时查看任务历史的 reference-review 记录。编辑步骤改用同源异步任务协议：`POST /contents/generations/tasks`（`model`、`omni_reference_task_type=edit`、`content`：文本 + 唯一 `video_url` `reference_video` + 可选 `image_url`/`audio_url`；`duration=-1`、`ratio=adaptive`、`resolution=720p`、派生 `Idempotency-Key`），保存上游任务 ID 并轮询 `GET /contents/generations/tasks/{id}`；仅 `status=succeeded`、`errors` 为空且 `content.video_url` 非空才下载保存；`failed`/`expired`/`cancelled` 按上游失败记安全错误码并进入待核对，网络/5xx/响应异常为不确定结果并保留预算预留，HTTP 4xx（408/429 除外）为可退款明确失败并保留洗敏原因；恢复时按已存外部任务 ID 续查不重复提交，同一原视频最多成功编辑一次。旧同步 `/v1/videos/generations` 通道已退场，无需再为它配置额外反向代理路径与 22 分钟读超时。
- **非 `sub2api` 的既有 Seedance/画布视频路径**（`internal/oneclick/seedance.go`、`internal/creativepreview/canvas_tasks_media.go`）：普通生成要求 **4–15 秒**（画布旧协议本地取值也按 4–15 秒处理）；参考广告 `ad-reference` 的 `reference` 模式按该模型专用合同要求 1–5 段参考视频与最多 4 张图片、时长 `-1` 或 **4–30 秒**；一键的 `edit` 模式仅接受上述 `video_protocol=sub2api` 异步编辑命中片段合同。该路径与 `sub2api` 不互相自动回退或按模型名称猜协议；绑定/协议变更后需重新验证。

#### 幂等键与已知任务续查（零重复提交）

- 一键制作步骤的 `IdempotencyKey` 由任务/步骤身份派生（如 `jobId:step`），提交前检查租约、预算 `inflight` 明细与阶段模型版本（`send_fence.go`）；请求头 `Idempotency-Key` 使用该键的 SHA-256（非空且不超过 256 字符），不得更换键重发未知提交。
- 提交结果未知（网络中断、HTTP 非 2xx、响应无法解析、成片下载/保存异常等）时任务进入 `needs_attention`，保留已扣减的预算预留/`inflight` 明细与已持久化的上游任务 ID，不自动退款、不自动重新提交；错误文案仅显示服务端固定的安全原因分类或安全状态码。`POST /api/oneclick/jobs/:id/recover`（`RetryKnownResults`）只有在所有步骤均满足“已提交且有合法外部任务 ID 且预算明细一致”时才允许恢复查询；未知步骤返回不确定错误并拒绝，不会换键重提。重复恢复只查询原上游任务；对应测试覆盖重复恢复不新增 provider 调用、余额不重复扣减。
- 画布/带货视频任务：重启对账按 4.1 保留已有 `external_task_id`；`POST /api/tasks/:id/recover` 仅对失败的 `canvas_video` 且带外部 ID、未取消的任务恢复轮询原任务（`upstream_stage=video_edit` 时回到 `video_edit` 阶段并使用对应阶段模型/密钥续查），不会 POST 新生成；管理员 `recover` 同样只查原任务。`retry` 会重新入队并可能重新调用上游/扣费，操作前必须确认失败可重试且账务已核对。

#### `result failed`：真实原因、安全呈现与计费状态

- 上游状态为 `failed`/`cancelled`/`canceled` 时，本地将原始错误码/消息解析为失败原因，但**不保存或展示原始响应正文、URL、密钥、请求号或上游内部别名**。一键制作只保留符合安全白名单的错误码（小写字母/数字/下划线，长度受限且排除敏感词），任务落 `needs_attention` 并显示「上游任务返回失败，结果待核对（错误码：…）」或通用「上游任务返回失败，结果待核对」；历史记录写 `upstream_failed`。预算报价保持 `reserved`、对应明细保持 `inflight`，余额不自动退回，必须核对原上游任务/账务后再处理。
- 画布视频任务同样将上游失败原因经 `sanitizeCanvasUpstreamReason` 脱敏（剥离 URL、`sk-`、Bearer、请求号，合并空白并限制 240 字；限流/内容安全只给统一提示），任务落 `failed`、`error_code=task_failed`、`outcome.phase=failed`。画布/带货任务自身没有积分扣减/退款账本，因此 `failed` 不能推断为未计费；是否已在上游/渠道扣费需按原任务回执或渠道账单核对。
- 提交阶段未拿到结果（HTTP 非 2xx、连接失败、结果保存异常等）与上游明确返回 `status=failed` 是两类情况：前者只能记录安全的数字 HTTP 状态（如「结果待核对（模型服务 HTTP 429），请勿重复提交」）并保持不确定，不把上游正文当作原因；后者是上游终态失败但仍需核对计费状态。两者都不能仅凭 `failed` 自动重提或自动退款。
- **具体时点故障案例（通用抽象，非当前稳定合同/非普遍复现）**：参考广告任务曾观察到 31 秒请求在发送前被本地时长合同拒绝（无上游提交/无新扣费）；另一时点观察到 29 秒请求已提交并收到上游“工具/服务暂不可用”类错误，这类外部失败需保留原外部任务 ID、按原任务续查并核对计费，不能推论为所有 29 秒请求都失败或自动换键重提。案例已去除客户细节、预算数值和上游内部别名，不能替代当前代码中的时长与错误合同。

### 4.4 管理员取消、退积分与重试

管理后台 `/admin/tasks` 的每个任务可执行（POST 带 JSON `reason`，写 `admin_task_recover` / `admin_task_cancel` / `admin_task_retry` 审计）：

- **画布/带货任务**
  - `cancel`：仅 `queued`/`running`；将状态置为 `cancelled`、`stage=cancelled`、错误「任务已取消」，`outcome` 更新为 `{"phase":"failed","regenerate":"allowed","reason":"task_cancelled"}`（由 `canvasTaskOutcome("cancelled")` 生成，并非字符串 `cancelled`），并取消本地运行上下文。画布/带货任务自身没有积分扣减/退款账本，取消只影响任务状态。
  - `recover`：见 4.2，仅 `canvas_video` 且 failed 且有外部任务 ID。
  - `retry`：仅 `failed`/`cancelled`；清空外部 ID、结果、输出、错误与 outcome，`attempts+1`，重新入队并异步执行（会重新调用上游并可能产生新费用，操作前确认）。
- **一键任务**
  - `recover`：接口对一键任务固定返回 409 `invalid_task_state`（不支持管理员取回）；一键任务通过自身队列重试/取回。
  - `cancel`：仅 `queued`/`running`；检查该任务所有 `reserved` 预算报价及其明细行：若存在 `inflight` 行，返回 409 `budget_inflight`（「任务存在正在执行的上游步骤，暂无法取消，请稍后重试」），此时不要强行改库；否则对 `pending`/`refunded` 行汇总退款，更新报价为 `settled`，将退款加回 `Account.credits` 并写 `budget-refund:<quoteId>` 账本（`generation_budget_refund`）；最后把任务状态置为 `cancelled`。若退款金额为 0 则只置状态不写账本。
  - `retry`：仅 `failed`/`needs_attention`/`cancelled`（`needs_attention` 在任务列表接口归一显示为 `failed`）；清空错误/租约并重新入队，等待 worker 消费。

### 4.5 运维指标 `/api/operations/metrics`

- 仅管理员可读：需要有效 `creative_session` 会话、`role=admin`、请求头 `X-Creative-Workspace-Id` 等于当前账号 ID；拒绝 `Sec-Fetch-Site: cross-site`。返回 `Cache-Control: private, no-store`。
- 指标为**进程内原子计数器与运行时快照**，进程重启会归零（除 `activeCanvasTasks` / `goroutines` / `memAllocBytes` / `uptimeSeconds` 为实时值）：
  `canvasTasksCreated`、`canvasTasksSucceeded`、`canvasTasksFailed`、`canvasTasksRateLimited`、`canvasTasksOrphanReconciled`、`canvasTasksRecovered`、`httpRequestsTotal`、`httpErrors5xx`、`activeCanvasTasks`、`uptimeSeconds`、`goroutines`、`memAllocBytes`。
- 其中 `httpRequestsTotal` / `httpErrors5xx` 由顶层 `ServeHTTP` 统计（含流式响应包装）；`canvasTasksOrphanReconciled` 在启动对账时累加；`canvasTasksRecovered` 在用户成功取回时累加；`canvasTasksRateLimited` 在上游限流/任务限流分支累加。
- 指标反映当前实例运行窗口，不能替代外部集中监控或告警；结合任务中心、审计日志与数据库账本交叉核对。

## 5. 常见故障定位

| 现象 | 排查方向 |
| --- | --- |
| 启动报目录/标记错误 | `<DATA_ROOT>` 是否绝对路径、非符号链接、存在；`.creative-preview-only` 是否精确为 `creative-preview-v1\n`；SQLite 模式 `accounts.sqlite` 是否为普通文件；TOS 模式 `media-import.sqlite` 是否缺失。 |
| 启动报前端入口/资源缺失 | `-canvas-dist` 是否含 `index.html`；module 脚本与 stylesheet 是否位于 `static/` 且文件存在；覆盖升级是否遗漏旧哈希文件。 |
| 启动报监听/来源错误 | `-prod` 下 `-origin` 必须为非回环 HTTPS；非生产 `-host` 必须为回环或 `.localhost`；检查 `CREATIVE_ORIGIN` 是否被意外设置。 |
| 付费模型报未配置/验证失败 | 在 `/admin/models` 检查上游渠道、平台模型、阶段路由（15 个阶段）的验证状态与价格；检查 `.settings-key` 是否可解密既有密文；检查 `-prod` 是否拒绝回环模型。 |
| 启动后模型/协议不可用或缺少插件 | 核对 `CANVAS_OFFICIAL_PLUGIN_DIR` 是否指向含已构建 `*.beeftv-plugin` 的目录（或可执行文件同级/Resources 布局）；检查阶段绑定的 `video_protocol` 与实际接口一致；插件源码目录存在但无归档不算安装。 |
| 任务 `needs_attention`/上游 `result failed`/提示结果待核对 | 按 4.3：保留原任务与预算预留，不换幂等键重提、不手工改账本；用 `recover` 查原外部任务；`failed` 原因仅看脱敏后的安全文案，计费以渠道回执/账本核对。 |
| 上游任务中断/重启后卡片提示「继续取回」 | 使用 `POST /api/tasks/:id/recover` 或运营任务监控 `recover`；不要重新生成，避免重复上游提交/扣费。 |
| 管理员取消一键任务返回 `budget_inflight` | 该任务存在正在执行的上游步骤（`inflight` 明细）；等待该步骤落定后重试取消，或检查 worker 是否卡死；不要直接改账本。 |
| 带货渲染无字幕 | 检查 `ffmpeg -filters` 是否支持 `subtitles`/`ass`；macOS 常见为自动降级（`BurnedSubs=false`）；生产使用 `Dockerfile.media-worker` 镜像并验证 Noto CJK 字体。 |
| 语音转写报未配置 | 在 `/admin/models` 为 `voice_transcribe` 配置并验证阶段模型（优先），或配置回退环境变量 `CREATIVE_ASR_ENDPOINT` / `CREATIVE_ASR_API_KEY` / `CREATIVE_ASR_MODEL`；详见 [commerce-and-toolbox.md](commerce-and-toolbox.md)。 |
| 抖音选品返回 `503 external_config_missing` | 在 `/admin/models` 的「外部数据接口」配置 JustOneAPI（环境变量回退 `JUSTONE_TOKEN`）。只有视频或笔记挂车解析还需配置 TikHub（`TIKHUB_TOKEN`）。详见 [抖音选品](commerce-and-toolbox.md)。 |
| 抖音短链返回 `400 goods_resolve_failed` | 检查短链能否正常跳转到商品、视频或笔记。请从商品详情页重新分享，或直接输入商品 ID。未识别的跳转不会调用 TikHub。 |
| 抖音选品解析返回 502 `goods_fetch_failed` | 查看服务端 `commerce parse-goods` 脱敏日志，按失败阶段核查端点和出口连通性。商城商品先检查短链跳转和 JustOneAPI，视频或笔记另查 TikHub。2026-12-19 的历史验收中，视频分享样例请求 TikHub 时连接超时，无法据此判断商城商品详情接口的可用性。 |
| 抖音选品提示授权失败、额度不足或限流 | 按 `reason` 区分 `goods_auth_failed`、`goods_quota_exhausted` 和 `goods_rate_limited`。分别核对服务端授权、JustOneAPI 余额或调用频率。详情查询超时后先核对上游调用记录，避免重复计费。 |
| 带货只填 Brief 后 `generate-plan` 返回 `goods_required` | 旧发布要求先成功解析商品。当前源码允许手填，请确认已保存 Brief 正文、商品名称或核心卖点之一，仅填写阶段二补充要求无效。 |
| 登录后页面控制台出现 `/api/assets` 等 404 | `creative-preview` 当前未挂载 `GET /api/assets`、`/api/ops/external-writes`、`/api/skills/market/publish-plans`、`/api/web/media/quota` 等共享画布/扩展路由，属于路由覆盖缺口而非时间线导出回归；待统一补齐或前端按组合模式降级请求。 |
| 参考广告「编辑原视频」生产报价失败/无命中 | 先在 `/admin/models` 为 `vision` 阶段配置并验证模型（当前生产记录 `verified=0`），并确认反向代理读超时覆盖前端 180 秒首次视觉分析等待；未验证前不要提交真实付费编辑任务。 |
| 带货阶段二底部「选定该版本并进入镜头编排」点不到 | 顶部 `TaskAlertToast` 任务提醒横幅可能覆盖底部主按钮；旧发布可先关闭提醒。当前源码已将提醒移入工作区正常布局。 |
