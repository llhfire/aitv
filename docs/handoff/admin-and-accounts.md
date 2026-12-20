# 运营后台与双轨账号手册

适用代码：`backend/internal/creativestudio/`、`backend/internal/creativepreview/{admin_*,register_api,server}.go` 与 `web/src/pages/admin/`。所有权限判断均在服务端完成，前端隐藏菜单不构成权限控制。

## 1. 双轨账号模型

| 维度 | 个人账号 `accountType=personal` | 企业账号 `accountType=enterprise` |
| --- | --- | --- |
| 创建方式 | 自助注册（个人）、管理员后台创建 | 自助注册企业（填写 `companyName` 新建企业）、使用指定企业成员邀请码加入、管理员后台创建并新建/加入企业 |
| 归属关系 | 仅账号自身 | 通过 `creative_org_members` 归属一个企业；账号平台角色为 `user`/`admin`/`promoter`，企业内角色为 `org_owner` / `org_manager` / `org_member` |
| 积分 | 账号 `creative_accounts.credits` | 企业 `creative_organizations.credits` 共享池；成员还有 `monthlyQuota` / `monthlyUsed` |
| 注册初始积分 | 新人默认体验积分或邀请码积分进入账号 `credits` | 新建企业时赠送积分进入**企业** `credits`；`org_member` 邀请加入时账号按规则持有赠送积分并写注册赠送流水 |

账号约束：

- 用户名先做 NFKC、转小写、去首尾空白，长度 3–64，不允许空白或控制字符，全局唯一；显示名 `displayName` 最长 80 字符；密码至少 6 字符、最长 512 字节，使用 PBKDF2-SHA256（600,000 轮、随机 16 字节盐）保存。
- 注册来源 `registerSource`：`self`（开放注册）、`invite_code`、`org_invite`、`admin_created`。
- 账号状态：`disabled`（可带 `disabledReason` / `disabledAt`）。禁用、重置密码、踢下线会使现有会话立即失效；企业停用会吊销该企业全部成员及企业主的会话。
- 平台角色为 `admin`、`user`、`promoter`（推广员）。当前没有公开接口把普通用户提权为管理员；管理员在 `/admin/users` 的「调整平台角色」中调用 `POST /api/admin/users/:id/role` 修改其他账号角色（禁止修改自己的角色），写审计 `account_role_update`；首个管理员只能通过空库初始化或既有账号库恢复（见 [README.md](README.md)）。
- 企业角色语义（UI 标签）：`org_owner` 企业主账号、`org_manager` 企业管理员、`org_member` 企业成员；企业主唯一，管理员把其他成员设为 `org_owner` 时原企业主自动降为 `org_manager` 并同步 `OwnerUserID`，不允许非企业主把当前企业主降级。
- **企业入驻申请**（`creative_enterprise_applications`）：未登录用户可在登录/注册页「企业入驻」提交公司名称、联系人、联系电话、联系邮箱与说明；重复企业名称返回 409 `org_name_taken`，同公司已有待审核申请返回 409 `application_exists`；同 IP 受公开注册限流。管理员在 `/admin/orgs → 企业入驻申请` 查看列表、搜索与审核：通过时事务创建活跃企业（默认席位上限、联系人填写申请人）、生成 `org_member` 邀请码（`maxUses=seatLimit`）并写审计 `enterprise_application_review`；申请人再凭邀请码注册加入该企业。驳回只更新状态与审核备注，不创建组织或邀请码；重复审核返回 409。

### 企业去重与席位

- 企业名经 NFKC、合并空白、转小写后作为唯一键 `normalized_name`；长度 2–80 字符，重复返回 409 `org_name_taken`。
- 新建企业默认：`SeatLimit` 来自注册策略 `defaultOrgSeatLimit`（默认 10），`DiscountBps=10000`（100% 即无折扣），`ConcurrencyLimit=5`，`Credits` 为注册赠送积分，`OwnerUserID` 为注册人。
- 席位限制检查活跃成员数（`status=active`）是否达到 `seatLimit`；满员时注册/加成员返回 409 `org_seat_limit`。后台增减成员、修改角色/月度配额、禁用成员均写审计。
- 管理员在「用户管理 → 新建用户」可选择三种模式：个人账号、新建企业主账号（填公司名）、加入已有企业（选择活跃企业并校验席位）；企业账号必须且只能提供 `companyName` 或 `orgId` 二者之一。

## 2. 积分、预算与额度（现状边界）

- **积分账本**：`creative_ledger` 记录每次变动（`account_id`、`actor_id`、`delta`、`reason`、`created_at`）；个人扣费/充值与补发都写账本，企业池使用虚拟账本账号 `org:<orgId>`。管理员调整账号或企业积分必须携带非空原因与 8–64 位幂等 `operationId`，重复提交相同操作不会二次加扣，参数不一致返回冲突。
- **用户自助积分流水**：`GET /api/credits/ledger?page=&pageSize=` 只返回当前登录账号自己的分页流水与当前余额，不接受目标账号参数；前端入口 `/credits`（侧栏「积分流水」）。企业池流水不在个人视图展示。
- **注册赠送**：`register_bonus`（ID `register-bonus:<userId>`），优先使用邀请码上的 `bonusCredits`（当它大于 0），否则使用全局注册策略 `defaultBonusCredits`（默认 0）；企业主注册时赠送积分加在企业 `credits` 上。
- **一键制作报价/预算**：`POST /api/oneclick/jobs/quotes` 生成冻结报价，`POST .../quotes/:id/confirm` 时在事务内从任务所有者个人 `creative_accounts.credits` 扣除报价总额并写流水 `generation_budget`（ID `budget-debit:<quoteId>`）；worker 各阶段按明确结果结算，失败/确定未提交步骤退款（`generation_budget_refund`）。任务存在 `inflight` 上游步骤时管理员不能取消，返回 409 `budget_inflight`。
- **企业共享池与成员配额**：`creative_organizations.credits`、`discountBps`、`concurrencyLimit` 与 `creative_org_members.monthlyQuota` / `monthlyUsed` 目前由运营后台维护并在分析/用户详情中展示；**当前一键制作确认扣费仍扣任务所有者账号积分，组织池与成员月度配额尚未接入自动扣减**。画布单步任务与带货工作台请求当前也未实现逐次积分扣减。
- **场景定价**：`creative_scenario_prices` 保存 20 个运营场景的积分售价、预估上游成本（分）、计费单位与启用状态；毛利率统一由后端 `ScenarioGrossMarginPct` 计算：`营收(分) = 积分售价 × 100 / 积分汇率（1 元 = N 积分）`，`毛利率 = (营收 - 成本) / 营收 × 100`；积分为 0 且成本为 0 显示免费（0%），积分为 0 但有成本按 -100% 处理；低于 20% 在首页/定价页预警。修改带 `stageRef` 的场景时同步更新 `creative_stage_prices`，因此场景调价会影响一键制作阶段价格。

## 3. 注册策略与邀请码

注册策略保存在 `creative_system_settings` 的 `registration` 键，默认值：

| 设置 | 默认值 | 说明 |
| --- | --- | --- |
| `mode` | `invite_only` | `invite_only` 仅邀请码注册（推荐默认）；`open` 开放自助注册；`admin_only` 仅后台人工开户 |
| `defaultBonusCredits` | `0` | 新人默认体验积分，整数 ≥0 |
| `defaultOrgSeatLimit` | `10` | 新建企业默认席位上限 1–10000 |
| `creditYuanRate` | `10` | 积分汇率（1 元 = N 积分），1–100000，用于定价毛利率与分析 |

公开接口 `GET /api/auth/config` 返回 `registrationMode`、`defaultBonusCredits`、`enterpriseApplicationEnabled` 与 `loginMethods`（当前 `account` 为 true，`phoneSms` / `wechat` 为 false，表示外部供应商尚未接入的诚实占位）；`POST /api/auth/register` 接受 `accountType`（`personal`/`enterprise`）、`username`、`password`、`inviteCode`、`companyName`、`displayName`；`POST /api/auth/enterprise-applications`（及无 JS `/form/enterprise-application`）提交企业入驻申请。注册与入驻申请均按 IP 限流 30 次 / 10 分钟（最多跟踪 4096 个 IP，转发头仅在直连对端为回环/私网代理时采信）。注册错误映射：403 `registration_closed`、400 `invite_code_invalid`、409 `org_name_taken` / `username_taken` / `org_seat_limit`、400 `invalid_input`、409 `conflict`、429 `rate_limited`。`admin_only` 下即使携带邀请码也拒绝自助注册。

邀请码（`creative_invite_codes`）：

- 代码格式 `AITV-XXXX-XXXX`（去除易混淆字符的大写字母数字），一次可批量生成 1–50 个；`maxUses` 默认 1，范围 1–100000；每用一次 `usedCount++`。
- `kind`：`any` 通用、`personal` 仅个人账号、`enterprise` 仅企业主注册、`org_member` 指定企业成员（必须绑定一个 `active` 企业，注册时校验企业状态与席位，加入后角色 `org_member`、账号类型自动置为 `enterprise`）；`org_member` 邀请码注册来源记为 `org_invite`，其余为 `invite_code`。
- 可选 `bonusCredits`（>0 时覆盖全局新人积分）、`expiresAt`（创建时必须晚于当前时间；后台按 1–3650 天换算）、`note`（≤200 字符）；后台可停用/启用，但不会删除历史邀请码。
- 前台登录/注册页为服务端渲染 HTML（`backend/internal/creativepreview/ui/`）：登录/注册/企业入驻三个标签；`invite_only` 显示必填邀请码、`open` 显示可选邀请码、`admin_only` 隐藏；注册类型选企业时显示公司名。登录面板提供账号password、手机短信验证码、微信扫码三个方式标签，后两者目前禁用并显示「暂未开通」。React 端在 `web/src/services/api/creative-admin.ts` 提供 `getPublicAuthConfig` / `registerAccount` / `submitEnterpriseApplication`。

## 4. 运营管理后台 `/admin/*`

独立全屏控制台（不套工作区侧栏），固定 228px 左侧栏，八个页面：**数据分析、用户管理、企业与邀请码、定价管理、推广归属分配、任务监控、模型配置、审计日志**；底部「返回创作工作台」跳转 `/canvas`。`/operations` 重定向 `/admin`，`/admin` 默认重定向 `/admin/analytics`。

接口与页面共用服务端保护：`/api/admin/*` 必须已登录、`role=admin` 且非禁用；写请求校验同源 Origin；除 `/api/admin/analytics/export`（CSV 下载仅校验会话/管理员）外，还要求 `X-Creative-Workspace-Id == actor.ID`。非管理员返回 403 `forbidden`。页面端还会对 403 展示「无权限」提示，但不能替代服务端校验。

### 4.1 数据分析 `/admin/analytics`

- 时间范围：今日 / 近 7 天 / 近 30 天（`GET /api/admin/analytics?range=today|7d|30d`，默认 `7d`）。
- KPI 与展示：总用户/新增、活跃用户/活跃企业、任务总量/成功率/平均耗时、总充值 vs 总消耗积分、预估营收 vs 成本、综合毛利率（低于 20% 自动预警）；每日趋势、失败原因 Top、按四类场景拆分、按模型拆分、Top 消费者。
- 数据口径：任务聚合来自画布任务、一键任务与带货任务（带货任务按 `ProjectID` 指向 `commerce_projects` 或 `ClientContextJSON` 含 `commerceProjectId` 归类）；积分充值/消耗来自 `creative_ledger`（排除退款）；场景任务归属按任务类型/阶段/操作名规则映射到 20 个场景键；预估成本使用场景定价的 `costFen` 汇总。
- CSV 导出：`GET /api/admin/analytics/export?range=...`，文件名 `beeftv-analytics-<range>-<date>.csv`，包含 KPI、每日趋势等报表字段。

### 4.2 用户管理 `/admin/users`

- 列表：`GET /api/admin/users` 支持 `query`、`accountType`、`status`、`orgId`、`page`、`pageSize`（SQL 过滤 + 分页）；列展示账号/显示名、角色、类型、所属企业及企业角色、积分、注册来源、状态、最近登录时间/IP、创建时间。
- 新建：`POST /api/admin/users`（个人 / 新建企业主 / 加入既有企业），可设平台角色 `user|promoter|admin` 与初始积分（服务端生成幂等 `operationId`，写账本与审计 `admin_create_account`）。列表/查询支持 `role` 过滤。
- 详情：`GET /api/admin/users/:id` 返回账号信息、企业成员关系（含月度配额/已用）、当前活跃会话数、最近账本流水。
- 操作（均需填写原因或由弹窗确认并写审计）：
  - `POST /api/admin/users/:id/status` `{disabled, reason}` 禁用/启用（`account_disable`/`account_enable`）；
  - `POST /api/admin/users/:id/reset-password` `{password}` 重置密码并使旧会话失效（`account_password_reset`）；
  - `POST /api/admin/users/:id/kick` 踢下线全部会话（`account_sessions_revoke`）；
  - `POST /api/admin/users/:id/credits` `{delta, reason, operationId}` 调整个人积分（`adjust_credits`）；
  - `POST /api/admin/users/:id/role` `{role}` 调整平台角色为 `user|promoter|admin`（禁止修改自己，写审计 `account_role_update`）。

### 4.3 企业与邀请码 `/admin/orgs`

- 顶部「全站注册策略」：注册模式、积分汇率、新人默认体验积分、默认企业席位上限，保存后立即生效并写 `system_settings_update` 审计；展示说明与校验见上节。
- 页签「公司企业列表」：分页筛选企业，查看成员数/席位、共享积分、折扣、并发上限、联系人/企业主；操作包括编辑企业信息（名称、状态 `active|suspended`、席位、折扣 `discountBps` 1000–10000、并发上限 1–100、联系人；`org_update`）、调整企业积分（`org_credit_adjust`）、管理成员。
- 成员管理：`GET/POST /api/admin/orgs/:id/members`、`PUT /api/admin/orgs/:id/members/:userId`；可添加已有启用账号为成员并设企业角色与月度配额（`org_member_add`）、修改角色/配额/启用状态（`org_member_update`）；加入时账号类型更新为 `enterprise` 并检查活跃成员未超过席位。
- 页签「邀请码管理」：分页列表、过滤/查询、状态启停、批量生成弹窗（类型、指定企业、数量、每码可用次数、赠送积分、有效天数、备注；生成后支持一键复制全部，`invite_code_create` / `invite_code_update`）。
- 页签「企业入驻申请」：`GET /api/admin/enterprise-applications?status=&query=&page=&pageSize=` 分页查询；`POST /api/admin/enterprise-applications/:id/review` `{decision: "approve"|"reject", note}` 审核。通过后弹窗直接展示新企业邀请码与复制按钮，并提示申请人选择「企业团队」+ 邀请码注册；已处理申请不可重复审核（409）。

### 4.3.1 推广员工作台与推广归属分配

- 管理员 `/admin/promotions`：`GET/POST /api/admin/promotions/assignments`、`DELETE /api/admin/promotions/assignments/:id`。列表按推广员、关键词 SQL 过滤与分页；创建时校验目标账号为启用状态的 `promoter`，同一推广员与商品不可重复分配（409），记录 `promotion_assign` / `promotion_unassign` 审计。
- 推广员 `/promoter`：仅 `role=promoter` 可访问；页面调用 `GET /api/promoter/assignments`（我的推广商品、关联项目数、关联视频数）与 `GET /api/promoter/stats`。服务端固定使用会话账号 ID，忽略任何查询参数中的推广员身份；关联项目/视频仅统计 `commerce_projects.owner_id = 当前推广员` 且 `product_id` 属于已分配商品的项目（视频数为项目 `outputs` JSON 数组长度）。电商线索/订单/GMV 尚未接入回调，统计固定返回 `leadCount: 0`、`orderCount: 0`、`gmvFen: 0`、`attributionStatus: "pending_integration"`，不伪造成交数据。

### 4.4 定价管理 `/admin/pricing`

- `GET /api/admin/pricing` 返回全部 20 个场景（`scenarios` 与 `creditYuanRate`）；页面按分类分组展示：画布单步生成（7）、四大一键创作工坊（4）、创作工具箱（4）、达人带货项目（5）。每行显示场景名称/键、关联阶段、售价积分、预估上游成本、计费单位（按次/按秒/按分）、毛利率、启用状态、版本号；有场景低于 20% 或负毛利时顶部预警。
- 编辑弹窗可改 `credits`、`costFen`、`billingUnit`（`per_call|per_sec|per_min`）、`enabled`，实时预览毛利率；保存 `PUT /api/admin/pricing/scenario` 递增版本，写 `scenario_price_save`；若 `stageRef` 非空同步阶段价（`model_stage_price`）。
- 场景目录（键 / 默认积分 / 默认成本分 / 单位）：

  - 画布：`canvas.text_generate` 2/1 按次；`canvas.vision` 2/1；`canvas.image_generate` 10/30；`canvas.image_edit` 8/25；`canvas.video_generate` 20/80 按秒；`canvas.voice_generate` 5/15；`canvas.local_compose` 0/0。
  - 一键：`oneclick.marketing` 60/180；`oneclick.drama` 100/350；`oneclick.ad_skit` 50/150；`oneclick.ad_reference` 40/120。
  - 工具箱：`toolbox.keyframe` 0/0；`toolbox.reframe` 0/0；`toolbox.transcribe` 3/8 按分；`toolbox.script_breakdown` 5/12。
  - 带货：`commerce.selection_parse` 5/12；`commerce.script_plan` 8/20；`commerce.ai_hook` 30/90；`commerce.voice_align` 6/16 按秒；`commerce.final_render` 10/25。

### 4.5 任务监控 `/admin/tasks`

- 聚合三类来源（`canvas` 画布生成、`oneclick` 一键创作、`commerce` 达人带货）的任务列表与汇总卡：进行中（Running）、排队中（Queued）、超时预警（活跃超过 5 分钟）、今日失败。
- 筛选：状态（活跃 / 全部 / 已完成 / 失败 / 已取消）、来源、关键词；表格显示任务 ID、来源、阶段/模型、用户与企业、状态与进度、耗时、外部任务 ID、错误摘要、创建时间等；点击任务打开诊断抽屉查看安全处理过的错误、阶段与关联信息。
- 操作（写审计 `admin_task_recover` / `admin_task_cancel` / `admin_task_retry`）：
  - **续取（recover）**：仅支持 `canvas_video` 类型、已有上游 `externalTaskId` 且状态为 `failed` 的画布/带货任务；重置为运行中并调用原任务轮询取回，**不重新提交付费上游请求**。一键任务不支持后台续取。
  - **取消（cancel）**：活跃任务可取消。画布/带货任务直接置为已取消；一键任务取消 queued/running 任务，按预算步骤退款未执行/未提交步骤的冻结积分（`committed` 不退），若存在 `inflight` 步骤返回 409 `budget_inflight`，需稍后重试。
  - **重试（retry）**：仅失败或已取消任务可重试；清空旧外部任务 ID/结果与错误、`attempts+1` 并重新入队。对画布视频会视为新一次生成（可能产生新费用），需人工确认。

### 4.6 模型配置 `/admin/models`

页面顶部声明：「平台模型渠道、密钥与上下架均在此统一管理；前台用户端仅可从已上架模型中选择，无法查看或配置渠道与密钥。」共四个页签：

1. **上游渠道池**：管理渠道名称、协议（`openai-compatible`、火山引擎方舟 `volcengine-ark`、阿里百炼兼容 `bailian-compatible`）、Base URL（默认强制公网 HTTPS；本机联调需 `CREATIVE_ALLOW_LOOPBACK_MODELS=1`）、API Key（AES-GCM 加密，列表仅显示掩码/`keyPreview`，编辑时留空表示保持原值）、最大并发 1–100（默认 5）、超时 5–600 秒（默认 60）、启用状态；支持「探测模型」拉取渠道模型列表。接口：`GET /api/admin/models-center`、`POST /models-center/channels`、`DELETE /models-center/channels/:id`、`POST /models-center/channels/:id/probe`。
2. **平台模型池**：维护可售模型（绑定上游渠道），字段含模型名、能力类型（`text|vision|image|video|audio|asr`）、标签、预估成本分、价格倍率（bps）、积分提示、排序、启用/下架、是否已验证；接口：`POST /models-center/catalog`、`DELETE /models-center/catalog/:id`。
3. **业务阶段路由**：为 15 个系统阶段绑定模型并执行一键连通性验证。15 个阶段固定为：`drama_draft` 短剧初稿、`drama_review` 短剧审稿、`drama_rewrite` 短剧修订、`skit_draft` 小剧场创意、`skit_review` 小剧场复核、`general_text` 其他文字生成、`vision` 图片识别、`image_generate` 文生图、`image_edit` 参考图编辑、`video_generate` 视频生成（默认模型 `doubao-seedance-2-5-flash`）、`voice_generate` 语音生成、`voice_transcribe` 语音转写、`video_edit` 视频编辑、`lip_sync` 口型同步、`motion_transfer` 动作迁移。可从平台模型池绑定（自动复制渠道端点、加密密钥并继承目录项的验证状态），也可手工填写模型/端点/密钥（同一端点可复用密钥）；每次绑定递增版本，手工保存一律重置 `verified=false`，按目录模型绑定则继承目录项的 `verified`，最终需以成功验证状态才可被业务调用。

   **阶段协议/约束字段的真实存储与前端限制（源码核对，`backend/internal/creativestudio/model_stages.go`、`model_catalog_models.go`、`backend/internal/creativepreview/admin_models_api.go`、`web/src/pages/admin/admin-models-stages-tab.tsx`）**：

   - **数据库字段**：`creative_stage_models.task_type_constraints`（bool，默认 `false`）与 `creative_stage_models.video_protocol`（默认 `""`）。`video_protocol` 仅允许 `video_generate`/`video_edit` 阶段保存 `sub2api`（或空值），其余阶段或字符串拒绝。一键参考广告的「编辑原视频」必须把 `video_edit` 阶段绑定到 Seedance 2.5 / 2.5 Flash 模型并声明 `video_protocol=sub2api`，同时需在「业务阶段路由」中配置并验证 `vision` 阶段模型（用于报价前识别命中片段），否则报价直接拒绝；编辑步骤已改为命中片段异步任务协议（`POST /contents/generations/tasks` 提交并轮询任务结果），不再使用同步 `/v1/videos/generations`，模型验证与连通性仍以目标网络实际结果为准。
   - **HTTP API**：`GET /api/admin/models-center` 的阶段项实际返回 `taskTypeConstraints` 与 `videoProtocol`（未声明时 `videoProtocol` 为 `null`，阶段其它字段同前）。`POST /api/admin/models-center/stages/bind` 接受可选 `taskTypeConstraints`（bool）与 `videoProtocol`（`string|null`）；传 `null` 或省略均视为未提供。只有未传 `catalogModelId` 的**手工绑定**分支会把这两个字段传给 `SaveStageModel`；传 `catalogModelId` 的目录绑定分支会忽略它们（`BindCatalogModelToStage`）。CLI `backend/cmd/creative-stage-model/` 支持 `-task-type-constraints` 与 `-video-protocol`（只有显式传参才写入），但它只写隔离 SQLite 根目录，不能直接操作 PostgreSQL 生产库。
   - **同绑定保留、更换重置**：省略 `taskTypeConstraints`/`videoProtocol` 时，仅当「同阶段、同模型 ID、同规范化端点」的同一绑定才沿用旧值（旧绑定声明 `sub2api` 时按提升 `/api/v3` 后的端点比较）；更换模型或端点且未显式传值时，`task_type_constraints` 重置为 `false`、`video_protocol` 重置为空串（回退到非 sub2api 旧行为）；显式传 `videoProtocol: ""` 立即清除声明，显式传 `taskTypeConstraints: false` 清除约束声明。按目录模型绑定时只在目录模型 ID 与端点等价时保留旧声明，换绑定同样重置。仅当显式声明或同绑定保留 `sub2api` 时，已验证的裸站点根才提升为 `/api/v3`，已有自定义反代路径保持不变；每次保存仍递增 `version` 并把 `verified` 置为待验证/继承状态（见上）。
   - **实际前端限制**：React `/admin/models` 的「业务阶段路由」表格与绑定弹窗（`admin-models-stages-tab.tsx`、`web/src/services/api/creative-admin.ts`）目前**不显示也不提交** `taskTypeConstraints` 或 `videoProtocol`，手工表单只有模型名、Endpoint、API Key，目录表单只有目录模型选择。因此：① 在 UI 中保持同模型同端点重新保存，可以沿用既有声明；② UI 无法新建 `sub2api` 声明或 `taskTypeConstraints=true`，也无法在界面上查看当前值；③ 在 UI 中更换模型或端点会按上述规则把两项重置，之后必须直接调用管理 API（传手工绑定字段）重新声明；④ 既有声明在 UI 不显示并不代表后端不生效，后端始终按数据库值执行，运营调整前应先通过 API/数据库核对当前值。
   - **目标部署口径**：阶段五、阶段六与 2026-12-19 合并发布已部署到目标环境（见 [validation.md](validation.md) 1.3/1.6/1.7）；参考广告命中片段编辑要求 `video_edit` 阶段声明 `sub2api` 并完成 `vision` 阶段验证，生产验收时 `vision` 阶段为 `verified=0`（能力探测 `visionConfigured` 会因 `general_text` 回退为 true，不能据此判断视觉阶段就绪），配置前以目标环境 API/数据库核对；具体阶段当前是否带 `video_protocol`/`task_type_constraints` 也应以目标环境 API 或数据库为准，不能仅凭本地工作区或页面表单推断。
4. 在**外部数据接口**中，查询商城商品详情只需配置 JustOneAPI（默认端点 `https://api.justoneapi.com`，回退环境变量 `JUSTONE_TOKEN`）。要从抖音视频或笔记中提取挂车商品，再配置 TikHub（默认端点 `https://api.tikhub.io`，回退环境变量 `TIKHUB_TOKEN`）。服务端加密保存 Token，优先使用数据库配置，接口通过 `hasKey` 和 `db` / `env` 标明凭据状态和来源。

> 兼容旧入口：`/admin/models?legacy=1` 仍可打开旧 HTML 模型表单，POST 同样走保存/验证/调价/外部配置逻辑；日常管理以 React `/admin/models` 为准。

### 4.7 审计日志 `/admin/audits`

- `GET /api/admin/audits?action=&query=&page=&pageSize=` 分页查询，展示时间、操作者、动作、目标、详情；`action` 过滤与查询在 SQL 层完成，记录中的目标会尽量映射为用户名/企业名等可读信息。
- 已接入的主要动作：`register_account`、`admin_create_account`、`account_role_update`、`account_disable`/`account_enable`、`account_password_reset`、`account_sessions_revoke`、`adjust_credits`、`org_update`、`org_credit_adjust`、`org_member_add`、`org_member_update`、`invite_code_create`、`invite_code_update`、`enterprise_application_submit`/`enterprise_application_review`、`promotion_assign`/`promotion_unassign`、`system_settings_update`、`scenario_price_save`、`model_stage_price`、`model_channel_save`/`model_channel_delete`、`catalog_model_save`/`catalog_model_delete`、`model_stage_save`/`model_stage_bind`/`model_stage_verify`、`external_config_save`、`admin_task_recover`/`admin_task_cancel`/`admin_task_retry`。
- 审计详情不写入上游密钥明文、签名 URL 或原始敏感载荷；模型密钥仅以密文保存在各自业务表。

## 5. 前台模型隔离（锁死规则）

- 浏览器端不再提供自定义渠道配置或模型密钥录入：`/api/workspace/bootstrap` 返回的 `features.customChannelsEnabled=false`，前端设置页隐藏/禁用自定义渠道入口（只读展示平台托管模型）。
- `GET /api/web/model-config` 返回单个逻辑渠道 `creative-managed`（名称「平台托管模型」，`baseUrl=""`、`apiKey=""`、`secretKey=""`、`hasApiKey=true`）与默认模型/逻辑模型摘要（来源 `creative-managed`，`revision` 为已验证阶段版本之和）；不包含上游端点或密钥。
- 对 `/api/web/model-config` 的任何写请求（POST/PUT/PATCH/DELETE）以及全部 `/api/ai/custom*` 请求统一返回 403，`reason=managed_models_only`，提示「模型渠道由平台运营统一配置，前台仅支持选择已上架模型」。管理员必须使用 `/api/admin/models-center/*` 配置模型。
- 平台模型下架或停用后，前台逻辑模型列表只反映可用的已验证阶段；未验证的阶段不可被业务调用（`model_unverified`），不要用测试占位模型或零积分价格直接对外。
