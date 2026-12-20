# 历史数据导入与 SQLite → PostgreSQL 迁移

本文分两部分：① 旧 MarketStudio / 旧 BeefTV 快照的只读导入原则与历史演练记录；② 当前本地多 SQLite 部署迁移到 `-database-url` 统一 PostgreSQL 的实际步骤与注意事项。迁移前先阅读 [operations.md](operations.md) 的备份与恢复说明，并在隔离副本演练。

## 1. 历史快照导入原则与演练记录

### 1.1 原则

- 旧 MarketStudio 与旧 BeefTV 各自先创建一致、不可变的只读快照（含 `manifest.json` 与源数据库/媒体文件），不能直接拿旧运行库或快照目录当新服务数据库启动，也不能在原库上试导入。
- 归属依据来源身份、所有者、画布映射和资源摘要指纹，不因同名用户或同名作品推断归属。迁移程序中的回滚、幂等、重放拒绝与拒绝条件均先在新隔离副本演练。
- 历史归档只做只读导入与展示，不是可执行队列；不得因为导入历史任务而重跑上游或产生费用。
- 源快照中的原始错误、日志和敏感载荷使用 AES-GCM 加密保存，并绑定目标账号、任务与源指纹；界面与接口只返回过滤后的错误和日志文本（遮盖长标识，疑似敏感内容可整段隐藏）。无匹配归属的记录保留在只读源快照中，不向任意用户展示。
- 模型配置、资源目录和 TOS 对象权限不可跨账号简单复制；导入后仍需按实际账号权限核对。

### 1.2 历史演练记录（时点结果，非持续性同步）

- MarketStudio 快照的 19 条作品、34 条素材及 2 个工作区项目作为 55 条记录归档；两份旧画布为空，按受支持格式转换。BeefTV 快照中另有 2 个包含节点的画布、1 个文件夹、16 条画布历史及 5 项素材与版本关联被迁入后续副本。
- 旧快照中 34 + 5 项素材的文件大小和 SHA-256 有过核对；这些数据量是一次演练的时点结果，不代表之后自动增量同步，也不等于每个归档字段都与源库逐字段比对。
- 画布历史任务归档 10 条（7 成功、3 失败；8 条关联画布、2 条原本未关联）；已匹配的原始错误 3 条及日志 38 条使用 AES-GCM 加密，认证数据绑定目标账号、任务和源指纹；另有 1 条归属不同或无法匹配的日志保留在只读源快照，不向任意用户展示。历史归档不是可执行队列，不应触发上游任务重跑。
- 更早的内部改动与归属记录保存在受限交接材料/历史快照中；当前代码与提交记录见 [changes.md](changes.md)。

### 1.3 导入命令职责（均为 SQLite 隔离副本工具）

| 命令目录 | 职责与重要边界 |
| --- | --- |
| `backend/cmd/creative-account-import/` | 从一致、不可变的旧 SQLite 快照导入新账号库（`-source-snapshot`、`-target`，目标必须是新普通文件，源存在未合并 WAL 时拒绝）。只处理账号与旧账务/审计，不迁移媒体，也不写入 PostgreSQL。 |
| `backend/cmd/creative-media-import/` | 在带标记的隔离根目录导入旧归档与媒体（`-root`、`-snapshot`、`-tos-env-file`、`-archive-only`、`-import-empty-canvases`）。读取 `<root>/accounts.sqlite` 并写入 `<root>/media-import.sqlite`，对象操作需 TOS 配置；`-archive-only` 不产生对象操作。 |
| `backend/cmd/beeftv-migration-rehearsal/` | 在独立私有目录演练 BeefTV 快照与对象关联（`-root`、`-snapshot`、`-tos-env-file`），不直接操作生产库。 |
| `backend/cmd/creative-history-import/` | 导入已核实归属的只读历史摘要（`-snapshot`、`-canvas-db`、`-accounts-db`，可选 `-details` 与 `-key-dir`）。启用详情时必须指定已有密钥目录（含既有密钥），不自动生成替代密钥。 |
| `backend/cmd/creative-model-import/` | 从旧加密 BeefTV 配置目录（`-beeftv-config`）向隔离根目录（`-root`）暂存旧渠道模型映射；依赖既有管理员与旧渠道结构，新增阶段在验证前不能当作可用。 |
| `backend/cmd/creative-model-repair/` | 在隔离根目录（`-root`）按预期旧端点（`-expected-old-endpoint`）修复指定旧模型配置；操作前检查参数、备份与审计。 |
| `backend/cmd/creative-stage-model/` | 在隔离根目录（`-root`）按 `-stage`、`-model`、`-endpoint`、`-key-env`（从环境变量读取密钥，不写命令行）保存并默认验证（`-verify`）单个阶段模型；仅写 SQLite `accounts.sqlite`。 |

这些命令**不是**可直接用于任意生产数据的自动脚本，也不支持直接把数据写入 PostgreSQL。参数以对应 `main.go` 为准；先备份、确认无旧任务会自动执行，在全新目标隔离目录演练；不要把源文件或 TOS 对象删掉作为“清理”。

## 2. 本地多 SQLite → 生产统一 PostgreSQL（`-database-url`）

### 2.1 迁移前必须了解的事实

1. **切换的是业务库，不是全部数据**：`creative-preview -database-url postgres://...` 把账号、组织、成员、邀请码、系统设置、审计、积分账本、模型渠道/目录/阶段/场景价格、外部接口配置、一键任务/步骤/报价/预算、带货项目/商品缓存、画布任务（TaskDB）以及 TOS 旧归档映射（PostgreSQL 模式下 `legacyimport` 表）放入同一个 PostgreSQL 库，启动时通过各 `Migrate()`/`AutoMigrate` 建表。
2. **仍留在本地的文件**：BeefTV 画布文档库 `<DATA_ROOT>/canvas/open_ai_canvas.db`（以及 `<DATA_ROOT>/canvas/` 资源）、模型加密密钥 `<DATA_ROOT>/model-keys/.settings-key`、内置助手 `agent-host-data/`（Durable SQLite）与运行临时目录。PostgreSQL 模式不会把画布文档库迁移到 PG，服务也不是无状态多实例部署。
3. **没有仓库内置的 SQLite → PostgreSQL 数据搬运命令**：`-database-url` 只负责连接并在空库上自动建表/迁移结构；现有 `creative-*-import` 命令均为 SQLite 目标。已有 SQLite 数据若需保留，必须在目标环境用一次性迁移工具/脚本把对应表行导入 PG，覆盖范围与一致性由操作者负责；或者以全新 PG 库上线，通过管理员重新初始化账号、邀请码、模型与定价（会丢失旧账号/账本/任务历史，需业务确认）。
4. **PG 模式下的文件/密钥约定**：`-root` 仍必填且需隔离标记；PostgreSQL 模式不再要求 `accounts.sqlite`，`media-import.sqlite`、`canvas-tasks.sqlite` 也不再使用（PG 下会通过同一库自动迁移旧归档相关表）；`creative-preview` 的 `-tos-env-file` 若提供必须是私有文件，未提供则不加载 TOS 素材服务，且 `-oneclick` 在 `creative-preview` 侧只接受该文件、不能以 `TOS_*` 环境变量替代（`backend/cmd/creative-preview/main.go`）；媒体加密密钥位置仍是 `<DATA_ROOT>/model-keys/.settings-key`（不是 `cmd/server` 的 `/data/.settings-key`）。独立 `media-worker` 的 TOS/keyDir 解析规则见 2.3，不要与 `creative-preview` 混用“必须项”。
5. **不存在双写/在线同步**：切换是停写切换。迁移窗口内产生的数据必须在停写后重新导出/导入或明确舍弃。
6. **本地源码与目标部署可能不是同一时点**：阶段五与阶段六改动已于 2026-12-19 提交推送并部署到目标环境，随后合并发布 `20261219-hit-edit-merge`（见 [validation.md](validation.md) 1.3/1.6/1.7），后续源码演进或运维调整仍可能造成差异；目标环境实际代码版本、阶段配置（含 `video_protocol`/`task_type_constraints` 与生产 `vision` 阶段验证状态）、新增表（`creative_enterprise_applications`、`creative_promotion_assignments`、`creative_edit_hit_plans`）及 `commerce_projects.share_token` 列与本地工作区可能有差异，切换/搬运前按目标环境核对；本文不记录具体主机、账号或环境细节。

### 2.2 推荐步骤（停机切换）

**步骤 1：冻结并备份旧本地部署**

1. 等待一键任务与画布任务终态（无 `queued`/`running` 的付费步骤），按 [operations.md](operations.md) 优雅停止 `creative-preview` 与任何独立 `media-worker`，确认无写入者。
2. 对旧数据目录的中断后一致备份：`accounts.sqlite`、`media-import.sqlite`、`canvas/open_ai_canvas.db`、`canvas-tasks.sqlite`、`canvas/` 目录、`model-keys/.settings-key`、`agent-host-data/`（若使用），以及 TOS 对象清单与 `tos.env` 副本；每个 SQLite 做 `PRAGMA quick_check;` 并记录结果。
3. 保留旧部署现场与备份，不覆盖、不删除；记录旧二进制版本/commit。

**步骤 2：准备 PostgreSQL 与目标数据目录**

1. 准备独立 PostgreSQL 16 实例/库与最小权限账号；仅允许内网访问并启用 TLS（连接串按实际环境选择 `sslmode=require` 等）；密码放受控环境变量或密钥管理，不写入命令历史、文档或仓库。
2. 新建 `<DATA_ROOT_PG>`（非符号链接、带 `.creative-preview-only` 内容 `creative-preview-v1\n`）。将旧部署的 `model-keys/.settings-key` 原样复制到 `<DATA_ROOT_PG>/model-keys/.settings-key`（权限 `0600`），将旧 `<DATA_ROOT>/canvas/`（含 `open_ai_canvas.db` 与资源）复制到 `<DATA_ROOT_PG>/canvas/`；若需保留内置助手会话，复制 `agent-host-data/`。
3. 如需保留旧加密模型/外部接口配置，**必须使用原 `.settings-key`**；更换密钥会使已有密文全部不可解密。复制后用只读方式核对密钥长度（32 字节）与权限，但不要打印密钥内容。

**步骤 3：建表与一次性数据搬运（在隔离目标演练）**

1. 先用 `creative-preview -database-url ... -root <DATA_ROOT_PG> -canvas-dist <...>` 在隔离目标启动一次（先不加 `-oneclick-worker`），让账号、组织、模型/定价、带货、画布任务等结构自动迁移完成；若加载 `-tos-env-file`，旧归档映射表也会在 PG 中建出。确认无错误日志后停止。
2. 若需搬运旧 SQLite 数据，编写**一次性内部 ETL 工具**（不入主代码库长期保留，使用现有 GORM 模型/包结构或等价 SQL）把以下表按原 ID/外键完整导入空 PG 库，并保持语义一致：
   - 账号、会话（可不迁会话，强制重新登录）、组织/成员、企业入驻申请、推广归属分配、邀请码、系统设置、审计、积分账本、生成预留（`creative_accounts`、`creative_sessions`、`creative_organizations`、`creative_org_members`、`creative_enterprise_applications`、`creative_promotion_assignments`、`creative_invite_codes`、`creative_system_settings`、`creative_audits`、`creative_ledger`、`creative_generation_reservations` 等；密码哈希字段原样复制即可保留登录口令）。账号 `role` 需保留 `user|admin|promoter`，否则推广员登录后会被拒绝访问 `/promoter` 且侧栏不显示推广工作台。
   - 模型渠道/平台模型/阶段路由/场景价格/外部接口配置（`creative_model_channels`、`creative_model_catalog`、`creative_stage_models`、`creative_stage_prices`、`creative_scenario_prices`、`creative_external_configs`；加密字段原样复制，依赖同一 `.settings-key`）。其中 `creative_stage_models` 必须保留 `task_type_constraints`（bool，默认 `false`）与 `video_protocol`（默认空；仅 `video_generate`/`video_edit` 可存 `sub2api`），并连同 `version`、`verified`、`endpoint`、`encrypted_key`、`updated_by` 原样复制；不能按旧表列重建或遗漏这两列，否则已声明的 Sub2API 阶段会退化为普通协议或失去任务类型约束（`backend/internal/creativestudio/model_stages.go`）。若目标库已有同阶段行，先核对版本冲突，不要静默覆盖较新配置。
   - 一键任务/步骤/报价与预算明细：`creative_oneclick_jobs`（`id/owner/key/kind/input/input_hash/status/stage/external_id/output/error/lease_token/lease_until/created_at/updated_at`）、`creative_oneclick_steps`（`job_id/name/owner/status/model/model_version/amount/reservation_id/external_id/resource_id/text_output/timestamps`）、`creative_oneclick_budget_quotes`（`id/owner/kind/input/total/status/job_id/expires_at`）与 `creative_oneclick_budget_lines`（`quote_id/name/stage/price/price_version/model/status`）、`creative_oneclick_events`（`id/job_id/owner/stage/status/external_id/message/created_at`）、`creative_oneclick_history_records`、`creative_oneclick_openai_results`、`creative_oneclick_hidden_jobs`。必须原样保留所有 `owner` 归属、`lease_token`/`lease_until`、状态（含 `inflight`/`reserved`/`settled`/`refunded`）、外部任务 ID、`reservation_id` 及与账号余额/积分账本的对应关系；不要清空或改写租约、归属字段来“修复”导入，也不要丢失步骤/事件/历史/隐藏记录（`backend/internal/oneclick/queue.go`、`executor.go`、`budget.go`、`hidden_jobs.go`）。**先让所有任务落终态再搬运**，不要搬入仍为 queued/running 的付费任务；若无法确认是否存在活跃租约，禁止启动 worker 消费导入记录，先人工核对上游与账本。
   - 带货项目与商品缓存（`commerce_projects`、`commerce_goods_cache`），如需要保留（保留 `owner_id` 与 `version`）。
   - 画布任务（`creative_canvas_tasks`）如需保留历史/可恢复任务：可搬运已终态记录，必须保留 `user_id`/`project_id`/`node_id` 归属、`type`/`operation`/`model`、`input_json`/`outputs_json`/`result_json`/`result_state`/`outcome_json`/`error`/`error_code`/`client_context_json`（带货任务归属依据）、`attempts`、时间戳，以及 `external_task_id` 与 `upstream_stage`。`upstream_stage` 可空/默认空，仅 Sub2API 视频编辑提交后写 `video_edit`，恢复/取回按它选择阶段，历史空值按 `video_generate` 兼容；遗漏 `upstream_stage` 会使失败编辑任务用错阶段/密钥轮询，遗漏 `user_id` 等会破坏归属（`backend/internal/creativepreview/canvas_tasks.go`、`canvas_tasks_media.go`）。不要搬入 queued/running 作为活跃任务（首次启动的孤儿对账会将其改为 failed/retrievable，并可能触发状态干扰）。
   - 若已导入只读历史任务，需同步 `creative_beeftv_history_tasks` 与 `creative_beeftv_history_details`，保留 `owner`、`source_fingerprint` 与 `ciphertext`；详情密文认证绑定 owner/任务/源指纹且依赖原 `.settings-key`，不能改 owner 或重建密文（`backend/internal/creativehistory/`）。
   - 若旧库有 `media-import.sqlite` 的旧归档/对象映射且仍需展示旧作品，需把 `legacyimport.ArchivedRow`、`legacyimport.MediaMapping` 对应表同步到 PG，并核对 TOS 对象键；否则旧作品接口会为空，但新 TOS 素材可正常使用。
3. 搬运后逐表核对行数与关键校验和（账号数、积分余额总和、账本净额、审计数、任务状态分布、报价/明细关联、模型配置数等）；在隔离目标实际验证：管理员登录、模型密文可解密并列出（但未重新验证前不要调用付费阶段）、画布可打开保存、素材可读、`/admin/*` 列表与统计一致。
4. 若选择“全新 PG 上线”而非搬运旧账号：按 [README.md](README.md) 第 4 节准备首个管理员（一次性内部 `BootstrapAdmin` 工具或从 PG 备份恢复），再在 `/admin/orgs`、`/admin/models`、`/admin/pricing` 重建策略、模型与价格；旧业务数据不保留，需业务明确确认。

**步骤 4：目标环境验收与切换**

1. 在隔离 PG 目标上按 [validation.md](validation.md) 与 [operations.md](operations.md) 完成冒烟：`/` 登录/注册策略与企业入驻、`/api/workspace/bootstrap`、`/api/web/model-config`、`/admin/*` 八个页面、`/promoter` 与 `/credits`、画布读写、任务创建/取消/重试/取回、素材上传/读回、`/api/operations/metrics`（管理员 + workspace 头）。
2. 使用 `-prod`（非回环 HTTPS `-origin`、拒绝 `CREATIVE_ALLOW_LOOPBACK_MODELS`/`CANVAS_STRICT_FAKE_IP_DOH`）验证生产入口；API 进程仅监听内网，由 Caddy HTTPS 反代；`.settings-key` 保持只读、私有。
3. 如使用独立 `media-worker` 队列模式连接 PG，按 2.3 核对数据库、TOS 与 keyDir 解析：推荐显式传 `-key-dir <DATA_ROOT_PG>/model-keys`（或设置 `MEDIA_WORKER_KEY_DIR`）指向含 `.settings-key` 的目录，并验证能解密同一批模型密文；TOS 可用 `-tos-env-file`/`CREATIVE_TOS_ENV_FILE` 私有文件或完整 5 个 `TOS_*` 环境变量。独立 HTTP 模式需 `MEDIA_WORKER_TOKEN`，不要求数据库或 TOS 配置，注意当前 API 尚未调用其 `/v1/*`。
4. 切换窗口：停止旧 SQLite 服务 → 冻结旧库 → 在旧库上执行最终增量（若无法增量，需停写后做最后一次全量搬运/校验）→ 启动新 PG 实例并摘除旧入口，禁止新旧两套同时写同一业务数据。切换后保留旧数据目录与旧密钥至少一个完整观察周期。

**步骤 5：回退**

若新 PG 部署验证失败：停止新服务，恢复旧版本二进制 + 旧 `<DATA_ROOT>`（含旧 SQLite 与 `.settings-key`）启动即可，旧现场未被覆盖；不要将旧二进制直接指向已升级的 PG 结构。若已在新 PG 产生数据，先停写并 `pg_dump` 保留现场，再决定修复或回滚。

### 2.3 独立 `media-worker` 配置解析（源码核对）

- **启动模式与默认值**：`-media-http` 或 `MEDIA_WORKER_MODE=http|media-http|api` 进入 HTTP 模式；未显式指定时，若只配置了 `MEDIA_WORKER_TOKEN` 且没有队列数据库/TOS 环境或额外参数，也会进入 HTTP 模式。HTTP 模式强制要求 `MEDIA_WORKER_TOKEN`（缺失拒绝启动），默认监听 `127.0.0.1:8090`，仅 `/healthz` 免鉴权，其余 `/v1/*` 使用 Bearer Token；该模式不要求数据库或 TOS 配置，`MEDIA_WORKER_ASR_*` 仅用于 `/v1/transcribe`（`backend/cmd/media-worker/media_http.go`）。当前 `creative-preview` 不消费 `MEDIA_WORKER_API_URL`，HTTP 模式与 API 的模型密钥解密不是同一条运行链路。
- **队列模式数据库**：`-db-driver` 默认取 `CANVAS_DATABASE_DRIVER`；未设置且存在 `DATABASE_URL` 时为 `postgres`，否则为 `sqlite`。PostgreSQL 使用 `-dsn` 或 `DATABASE_URL`（无默认连接串）；SQLite 必须用 `-root`（或 `MEDIA_WORKER_ROOT`）指向含 `.creative-preview-only`（精确内容 `creative-preview-v1\n`）与既有 `accounts.sqlite` 的隔离目录。`-origin` 队列模式默认 `http://127.0.0.1:8080`（`backend/cmd/media-worker/main.go` 的 `parseOptions`/`resolveDatabase`/`validateOrigin`）。
- **TOS 配置（不是必须使用文件）**：优先 `-tos-env-file`，空时读 `CREATIVE_TOS_ENV_FILE`；提供路径时必须是绝对路径的普通文件、非符号链接且组/其他无任何权限位（`LoadPrivateConfig` 检查 `Perm()&0077==0`），内容读取 `TOS_BUCKET`、`TOS_REGION`、`TOS_ENDPOINT`、`TOS_ACCESS_KEY_ID`、`TOS_SECRET_ACCESS_KEY`。未提供路径时直接读取同名 5 个 `TOS_*` 环境变量，**五项缺一即报错，没有任何默认值/默认端点**；HTTP 模式除外（不加载 TOS）。`creative-preview` 的 `-oneclick` 只接受 `-tos-env-file` 文件，不能以 `TOS_*` 环境变量替代，不要把这套“必须文件”的限制套到 `media-worker`（`backend/cmd/media-worker/main.go` 的 `resolveTOSConfig`、`backend/internal/tosassets/config.go`）。
- **密钥目录 keyDir（没有“必须 `-key-dir`”的硬性要求，但必须指向同一份密钥）**：优先级为 `-key-dir`/`MEDIA_WORKER_KEY_DIR`（必须绝对路径，原样作为含 `.settings-key` 的目录）→ SQLite 模式 `<root>/model-keys`（忽略 `CANVAS_BACKEND_DATA_DIR`）→ PostgreSQL 模式若设置 `CANVAS_BACKEND_DATA_DIR` 则原样使用该目录（**不会追加 `model-keys`**）→ 否则 `<MEDIA_WORKER_WORK_DIR 或系统临时目录>/data`（`resolveWorkDir`/`resolveKeyDir`）。`localcrypto` 读取 `<目录>/.settings-key`（32 字节原始密钥），解密失败不会自动生成替代密钥覆盖现有密文。`creative-preview` 使用 `<DATA_ROOT>/model-keys/.settings-key`，所以 PG 队列 worker 共享同一库时应显式传 `-key-dir <DATA_ROOT>/model-keys` 或设置 `MEDIA_WORKER_KEY_DIR`；若用 `CANVAS_BACKEND_DATA_DIR`，它本身必须直接指向含 `.settings-key` 的目录（不要指向 `<DATA_ROOT>` 再期望拼接），默认临时目录通常不等同于应用密钥目录，不能依赖。
- **错误/必须项小结**：`media-worker` 队列模式必须有可用数据库配置和完整 TOS 配置；TOS 可用私有文件或完整 `TOS_*` 环境变量；keyDir 可按上述默认解析，但共享既有加密数据时必须与写入方同目录；`check-runtime` 仅检查 FFmpeg 运行环境（可配 `-require-subtitles`）后退出，不连接数据库/TOS。

### 2.4 关键风险与检查清单

- [ ] PG 连接串只通过受控环境/参数注入，未出现在日志、URL 或文档。
- [ ] 旧 `model-keys/.settings-key` 与新 `<DATA_ROOT>/model-keys/.settings-key` 完全一致，已有模型/外部接口密文可解密；没有用新密钥覆盖旧密钥。
- [ ] 已复制 `<DATA_ROOT>/canvas/`（画布文档 SQLite 仍为本地文件），验证画布可打开并保存；未假设它已被 PG 接管。
- [ ] 搬运前所有付费队列已空/终态；没有把 queued/running 一键任务或画布任务当作已完成带入。
- [ ] `creative_stage_models` 的 `task_type_constraints`/`video_protocol`（连同 `version`/`verified`/`endpoint`/`encrypted_key`）已原样搬运并核对；`creative_canvas_tasks` 的 `upstream_stage` 与 `external_task_id`、归属字段随历史任务保留。
- [ ] 一键任务 `owner`、`lease_token`/`lease_until`、步骤 `reservation_id` 与预算行状态、事件/历史/隐藏记录均原样保留；未把活跃或不明租约直接交给新 worker；只读历史详情未改 owner/密文。
- [ ] 已按 2.3 核对 `media-worker` 的数据库/TOS/keyDir 解析；PG 队列 worker 指向同一 `.settings-key`，未依赖临时目录或遗漏 `TOS_*` 完整变量。
- [ ] 账号/账本/审计/任务/报价与预算/模型/定价/带货数据逐表核对，幂等与唯一键无冲突；管理员可登录。
- [ ] 旧部署已完整备份并保留；新部署在 `-prod` 与备份恢复上验证通过。
- [ ] 知道仓库内 `deploy/Dockerfile.api`、`deploy/creative-preview-entrypoint.sh` 与 `deploy/docker-compose.prod.yml` 模板已切换为构建/启动 `cmd/creative-preview`（含 `/api/health/live|ready` 探针），但 `MEDIA_WORKER_API_URL` 尚未被 API 消费；模板尚未在 Docker daemon 可用环境完成镜像构建与线上部署验证。若目标环境已有另行维护的 `cmd/creative-preview` 部署（含已启用的 Sub2API 视频协议等），按实际入口/版本/参数核对并完成入口与媒体链路验收，不能仅凭仓库模板或本地工作区判断目标是否部署（见 [operations.md](operations.md) 与 [`deploy/README.md`](../../deploy/README.md)）。

## 3. 两服务器接入与应用的通用拓扑（占位说明，不含真实环境）

以下为通用参考，不描述任何具体主机/域名/账号，也不代表仓库已提供自动化的两机编排；正式部署仍以目标环境核对结果和 [`deploy/README.md`](../../deploy/README.md) 为准。

```text
公网用户
  │ HTTPS 443（DNS/证书解析到接入服务器）
  ▼
接入服务器（公网边界）
  ├─ TLS 终止与反向代理（仅开放 80/443；转发到应用服务器内网地址）
  ├─ 可选：固定公网出口的模型上游 HTTPS 转发/来源白名单（仅放行必要目标）
  └─ 仅通过私有网络 / VPN / 安全组白名单访问应用服务器，不直接暴露应用端口
                                   │
                                   ▼
应用服务器（业务与数据面，私有网络）
  ├─ creative-preview（账号/运营后台/画布/一键/带货/工具箱/素材 API）
  ├─ media-worker（按需：队列模式或仅内网 HTTP :8090；当前 API 未消费其 /v1/*）
  ├─ PostgreSQL 16（同机或仅私有网络可达的数据库实例；仅内网 5432）
  └─ 持久化 <DATA_ROOT>：canvas/（含 open_ai_canvas.db 与资源）、model-keys/.settings-key、agent-host-data/、临时目录
```

- **端口与网络**：公网只应暴露接入服务器的 HTTPS（及证书签发所需端口）；`creative-preview` 的 `-listen` 端口、PostgreSQL、`media-worker` HTTP 端口只在私有网络/应用服务器内监听，不发布到公网。反代需正确透传 `Host`/来源头，仅对明确的 SSE 路径关闭缓冲并设置合理的上传上限与超时。
- **单写入与状态性**：`creative-preview` 的 `-database-url` 虽然把业务表放入 PostgreSQL，但 `<DATA_ROOT>/canvas/open_ai_canvas.db`、`.settings-key`、`agent-host-data/` 仍是应用服务器本地文件（`creative-preview` 应以单实例写入为主）；如需迁移/故障转移，必须把 PostgreSQL 归档、`<DATA_ROOT>` 与 TOS 对象按同一时间点成对处理，不能简单多副本共享。
- **可选接入层转发**：若模型供应商要求固定来源 IP，可在接入服务器提供仅允许目标域名的 HTTPS 出站转发，并让应用的模型端点指向该转发地址；转发层只做必要网络出口与来源限制，不保存模型明文密钥，也不代替应用的出站 URL 安全校验。没有此需求时，应用服务器可直接经受控出口访问公网 HTTPS 上游。

## 4. 私有配置保管原则

- **不入库、不入工单、不入聊天**：数据库连接串与账号密码、`.settings-key`、TOS 密钥、模型上游 API Key、`MEDIA_WORKER_TOKEN`、TikHub/JustOneAPI Token 等只能通过部署平台的受控环境变量、密钥管理服务或私有文件注入；不写入 Git、前端、日志、命令历史、截图或公开文档，统一使用占位符描述。
- **密钥成对保管**：`.settings-key`（32 字节）必须与对应 PostgreSQL/`accounts.sqlite` 备份成对保存和恢复，权限 `0600`、属主为服务运行账号；`creative-preview` 与共享同一数据库的 `media-worker` 必须指向同一份 `.settings-key`（见 2.3）。不要用新密钥覆盖旧密钥或让程序在旧目录自动生成替代密钥。
- **最小暴露与只读挂载**：接入服务器不保存数据库与模型密钥（除非其本身是受控密钥管理端）；应用服务器上私有配置文件使用绝对路径普通文件、非符号链接、组/其他无权限（如 `0600`）；`.settings-key` 只读挂载；TOS 凭据优先使用私有文件或环境变量注入，避免放在命令行参数。
- **TOS/第三方 Token**：运营后台「模型配置 → 外部数据接口」保存的 TikHub/JustOneAPI Token 使用 AES-GCM 加密落库并依赖同一 `.settings-key`；环境变量 `TIKHUB_TOKEN`/`JUSTONE_TOKEN` 只作为未落库时的回退。TOS 对象存储凭据只在服务端使用，不通过浏览器或签名 URL 泄露。
- **备份、轮换与交接**：离线交接使用加密介质或受控密钥库，记录材料清单与对应版本/环境但不写真实值；备份同时覆盖 PostgreSQL 归档、`<DATA_ROOT>`、`.settings-key`、TOS 对象清单与网关配置，恢复前在隔离目录验证可解密旧密文；轮换密钥/凭据后同步更新所有使用方并保留回退窗口，不删除唯一故障现场。
- **环境隔离与最小权限**：接入/应用/数据库/对象存储使用各自最小权限账号与网络白名单，测试与生产配置分开；文档、工单、截图与代码中不得出现真实 IP、域名、密码、机器路径、客户姓名、具体费用/预算数字或内部环境标识。
