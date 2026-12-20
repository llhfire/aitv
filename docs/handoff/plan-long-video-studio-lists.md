# 开发计划：长视频分段（≤180 秒）+ 四工坊列表/详情 + 公网部署验证

> 状态：已完成本地验证与公网部署/全功能验证（本文件仅记录工程方案，不含任何凭据、内部链接或客户数据）

## 1. 目标与约束

1. “参考视频生成新片”和“编辑原视频”均支持 30 秒以上的视频，总时长上限 180 秒。
2. 分段策略：单段 4–15 秒，最多 12 段；按总时长确定性均分（`n=ceil(total/15)`，`base=total/n`，余数从前往后各 +1），保证每段为整秒且首尾连续。
   - 例如 31s → 11/10/10；46s → 12/12/11/11；180s → 12×15s。
3. 计费：严格按段计费。每段对应一条冻结报价行，`pending → inflight → committed/refunded`。
   - 已完成（ready）段保持 committed，不重复提交、不重复扣费。
   - 明确失败（未计费）段先置 failed 并 refunded，任务结算时退回；尚未开始的段退回。
   - 结果不明（超时/连接中断/上游失败）保持 inflight 与 `needs_attention`，禁止自动重提，沿用“尝试取回并继续”。
   - 失败后提供“补跑未完成步骤”：服务端只对未完成步骤重新报价并预占积分，复用已完成段产物，不重跑已完成段。
4. 放宽编辑约束：编辑模式不再限定 30 秒；仍要求原视频 4–180 秒、可真实探测、画幅为 16:9/9:16/1:1/4:3/3:4/21:9；超过 15 秒或带参考素材时仍要求整秒（分段边界精确）。参考图片 ≤4、参考音频 ≤4 且合计 ≤15 秒规则不变。
5. 四工坊信息架构：四个一键创作工坊都提供“列表（默认）→ 新建（/new）→ 详情（/:jobId）”完整闭环，任务中心继续作为全局视图。

## 2. 后端：长视频分段

### 2.1 新增/调整模块

- `backend/internal/oneclick/long_video.go`（新增）：
  - 常量：`maxLongVideoSec=180`、`segmentMaxSec=15`、`segmentMinSec=4`、`maxLongSegments=12`。
  - `splitVideoSegments(total int) []int`：确定性均分。
  - `resolveVideoPlan(ctx, owner, kind, raw, assets) (videoPlan, error)`：统一解析输入、探测编辑原片真实时长、生成计划步骤。
  - 步骤命名：单段保持 `reference-edit` / `reference-new`；长视频为 `reference-edit-01..NN` / `reference-new-01..NN`，并在末尾追加 `reference-merge`（`local_compose`）。
  - `segmentNote` 生成带“第 i/N 段、时间范围、风格衔接”的分段提示词，并限制总字节数 ≤12000。
- `budget.go`：`plannedSteps` 改为 `plannedStepsFor(kind, raw, editDuration)` 包装；`quote` 使用 `resolveVideoPlan`，长视频自动列出 N 条分段行 + 合并行（编辑开启新配音时继续追加 script/voice/lipsync）。保留 `plannedSteps(kind, raw)` 兼容旧调用/测试。
- `edit_source_probe.go`：
  - `maxEditDurationSec=180`；`ValidateEditWithDuration` 返回探测时长；`ValidateEditInput` 兼容包装。
  - 新增 `ValidateEditSegmentInput`：校验切出的分段（4–30s、比例容差 2%、MP4）。
- `sub2api_video.go`：`validateSub2APIVideoQuote` 识别分段行名（`reference-new-NN` 用对应分段时长；`reference-edit-NN` 走 edit 约束）；`prepareVideoStage` 保持按分段时长校验。
- `composer_long.go`（新增）+ `composer.go`：
  - 定义可选接口 `ReferenceComposer`：`SplitEditSource`、`ComposeGenerated`、`ComposeEdited`。
  - `TOSComposer` 实现：
    - 切段：下载原片 → ffprobe 校验 → ffmpeg 精确切段重编码 H.264/AAC（无音轨 `-an`）→ 确定性 uploadKey 存 TOS（`editseg:<job>:<idx>:<dur>`）。
    - 参考新片合并：支持新比例（含 adaptive 取首段画幅）、24 段/300s 上限，沿用现有归一化拼接与快速起播输出，`composition:<job>` uploadKey。
    - 编辑合并：分段视频归一化拼接 + 原片音轨（无音轨静音）→ H.264/AAC faststart 成片，校验时长/大小后入库。
  - 输出统一加 `bitexact`、去元数据，保证重试字节一致，uploadKey 幂等成功。
- `seedance.go`：`StageRequest.SourceVideo` 用于分段编辑覆盖原片；`submitEdit` 校验 `References` 为 `[分段视频, 图片..., 音频...]`，分段走 `ValidateEditSegmentInput`。
- `executor.go`：
  - `runClaimed` 用 `resolveVideoPlan` 一次校验并得到计划。
  - 编辑长视频：切段 → 最多 3 段并发执行 `stageWithSource` → `reference-merge` 本地合成 → 可选原配音流程。
  - 参考新片长视频：最多 3 段并发执行 `reference-new-NN` → `reference-merge` 合并。
  - 并发批完整 drain：不确定优先于明确失败，避免误退仍在跑的分段。
  - 新增 `localComposeStep`：合并失败按明确失败处理（本地无上游扣费），标记失败并退回该行，可补跑。
- `worker_quoted.go`：`CheckQuote` 使用 `resolveVideoPlan`；允许“补跑报价”的部分行，但未包含的计划步骤必须已有 ready 记录；`local_compose` 需 `Composer` 非空，`reference-merge` 需实现 `ReferenceComposer`。
- `budget_executor.go`：`finishBudgetStep` 对历史已 committed 的 ready 步骤在补跑报价中不再要求存在对应行。

### 2.2 失败补跑（同任务，不重扣已完成段）

- 新接口：`POST /api/oneclick/jobs/:id/resume`（Origin 校验、需服务可用）。
- `BudgetService.Resume` 事务：
  1. 校验任务属于当前账号、`kind=ad-reference`、状态 `failed`、无 reserved 报价；
  2. 重新解析计划（编辑模式重新探测原片），找出无 ready 记录的计划步骤；若存在 `submitting/submitted` 步骤或没有缺失步骤则拒绝；
  3. 为缺失步骤按当前阶段价格与模型版本生成新 `BudgetQuote(status=reserved, job_id=原任务)` 和 pending 行，原子扣减积分并写 ledger（`budget-retry-debit:<quoteId>`）；
  4. 删除对应 failed 步骤行、将任务置回 `queued`、写 `retry_requested` 历史记录。
- Worker 领取后：ready 步骤直接复用（不重提、不重扣），缺失步骤正常执行；终态结算只结算新报价（旧报价已 settled，committed 行为历史已付费段）。
- 详情接口返回 `resume` 预览（是否可补跑、缺失步骤与预计积分），前端展示确认弹窗后再调用。
- 明确限制：`needs_attention`（上游结果不明）必须先走现有 `recover` 核对流程，不允许直接补跑。

## 3. 后端：四工坊列表/详情 API

- `GET /api/oneclick/jobs` 与 `/jobs/hidden` 增加查询参数（保持无参兼容）：
  - `kind`（限合法类型）、`status`（`active|completed|failed|needs_attention` 或精确状态）、`q`（搜索标题/摘要/提示词片段）、`page`/`pageSize`（默认 pageSize=12，最大 50）、`archived=1` 可切换已隐藏。
  - 返回 `{ jobs, total, page, pageSize, hasNext }`。
- 列表项在原有 Job 字段外派生安全展示字段（不返回 Input 原文）：
  - `title`、`summary`、`mode`、`durationSec`、`ratio`、`creditTotal`、`coverResourceId`。
  - 标题/摘要从 Input 的产品/场景/文字提示截断生成，避免暴露敏感信息与原始 JSON。
- 详情 `GET /api/oneclick/jobs/:id` 增加：
  - `inputSummary`（安全参数摘要：模式/比例/时长/提示词/素材数量，可供“复制参数新建”使用，不包含任何密钥或资源签名 URL）；
  - `resume`（补跑预览）。
- 列表 SQL 分页/过滤；输入搜索限定在 derived `Title`/`Summary` 列（会在创建/迁移时回填，避免 JSON 文本搜索）；新增迁移只追加字段/索引。
- 任务状态与隐藏规则不变：仅 `completed|failed` 可隐藏。

## 4. 前端：四工坊列表/详情与长视频

- 路由（`web/src/router.tsx`）：
  - `/studio/marketing|drama|skit|reference` → 列表页
  - `/studio/<kind>/new` → 现有表单页
  - `/studio/<kind>/:jobId` → 详情页
  - 移除 `/studio/drama`、`/studio/drama/:projectId` 冲突旧重定向；`/studio/commerce` 保持不变。
- 后端静态页路由（`backend/internal/creativepreview/canvas_ui.go`）放行 `/studio/<kind>/new` 与 `/studio/<kind>/:jobId`。
- 新增共享组件：
  - `studio-job-list.tsx`：工坊标题/说明、新建按钮、状态筛选、搜索（防抖/回车）、分页、“已归档”切换、卡片（封面/标题/模式/时长/状态/时间/积分/摘要）、空态/错误重试；活跃任务轮询仅刷新当前页。
  - `studio-job-detail.tsx`：标题/状态/时间/积分/模式参数摘要、成片/音频预览下载、加入画布、阶段耗时与日志、取回/隐藏/恢复、补跑未完成步骤（显示预计积分并弹确认）、复制参数新建。
  - `studio-job-view.ts`（或 constants 扩展）：status tone、步骤名格式化（分段 `第 N 段`、`reference-merge` 合并成片）。
- 操作页：四页移到 `/new`；保留右侧当前任务面板；提交成功后跳转到详情页；支持 `?fromJob=` 或 location state 回填参数（参考广告优先支持完整回填；其余工坊安全回填提示词/时长/比例等可见字段）。
- `useCreativeStudioWorkspace` 修复：列表分页/过滤由服务端完成；轮询只在活跃任务存在时刷新当前页与选中详情；移除固定 100 条全量过滤。
- 参考广告页：编辑要求文案改为 4–180 秒并解释分段/按段计费/失败补跑；新片时长上限 180；前端仅做输入范围校验（不预检媒体）；报价弹窗与进度显示分段步骤。
- 任务中心：继续可用；kind 过滤改由服务端/兼容 hook 处理，不破坏已有入口。

## 5. 系统级改进（本次一并完成 / 后续分阶段）

本次（上线必需）：
1. 分段退款/补跑/待核对闭环、列表服务端分页与轻量轮询、详情参数摘要与补跑预览。
2. 合成/分段中间资源上限与确定性幂等；超时明确。
3. 上线前生产数据库核对：`local_compose` 阶段价格/模型、队列与待核对任务；备份+回滚脚本化。
4. 清理本地/服务器临时凭据工具与 SSH 控制通道。

后续（记录在案，不阻塞本次）：
- 上游同步编辑超时/反代读超时调优与告警；运营后台待核对任务处理台；中间分段资源过期清理；任务失败邮件/站内通知；限流与队列优先级；移动端 H5/提示词、脚本导出等达人侧功能（结合品牌工作台文档另行规划）。

## 6. 测试与验证

- 后端单测：
  - `splitVideoSegments` 边界（30/31/46/180/非法）。
  - 长视频计划/报价：参考 31s、编辑 31s/180s、newVoice 组合、分段时长、`reference-merge` 行。
  - 合成器本地 ffmpeg 测试（不调用上游）：切段可探测、重复切段字节一致、编辑合并保留源音轨与总时长、参考合并新比例。
  - 执行器 fake provider：分段并发、成功顺序合并、明确失败只退失败/未开始段、重试只跑失败/未完成段且已完成段不重提不重扣、不确定保持 inflight/needs_attention。
  - HTTP 列表过滤/分页/详情摘要/resume 预览与补跑。
- 前端：`bun test` 相关测试、`bun run lint`、`bun run build`。
- 门禁：`node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`./scripts/audit-public-docs.sh`。
- 本地预览：重启 `.local/bin/creative-preview`（不触碰生产数据），验证四工坊列表/详情/新建/报价/回填/归档及长视频报价（不调用真实付费上游；合成用本地视频文件测试）。

## 7. 公网部署与全功能测试

1. 只读核对生产：服务/进程、数据目录、SQLite 完整性、`local_compose` 价格与模型配置、队列状态、待核对任务、TOS 配置存在性（不打印密钥）。
2. 备份：生产 `<DATA_ROOT>`（SQLite `.backup` + `PRAGMA quick_check` + 原始文件备份）、`<RELEASE_ROOT>/releases/<current>` 与 `<RELEASE_ROOT>/build` 当前版本备份，记录回滚命令。
3. 构建：交叉/本机构建 Go `creative-preview` 与 `web/dist`，上传到新 release 目录，保留旧静态哈希资源；systemd 重启 `beeftv.service`。
4. 公网验证（`<PUBLIC_ORIGIN>`，HTTP 200/HTTPS/登录态/接口）：
   - 四工坊列表/筛选/分页/新建/详情/归档/复制参数；
   - 短参考新片/短编辑、31s 以上分段编辑与参考新片（按段扣费、合并成片、失败补跑）；
   - 待核对任务核对与退款/补跑边界；
   - 旧数据/旧链接/任务中心回归。
5. 清理：删除临时凭据处理文件与 SSH 控制通道、远端临时目录；输出脱敏验证证据。

## 8. 回滚

- 保留旧 release（`<RELEASE_ROOT>/releases/<old>`）与旧 `dist`；如需回滚：切回旧二进制/release、恢复 systemd 启动参数、重启服务；数据库只做增量迁移（新增列/索引），回滚二进制仍兼容旧数据；涉及积分的操作保留 ledger，可按备份恢复。
