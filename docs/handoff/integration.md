# 本地 main 合并与验收记录

## 基线和来源

以下短提交号可在交付的 Git 历史中查询。后续文档提交只更新交接内容。

| 提交 | 来源与结果 |
| --- | --- |
| `4cfbdea8` | 合并前本地 main 与当次拉取的 origin/main 共同基线 |
| `96958b3e` | 功能分支原提交，比共同基线多 22 个提交 |
| `44c72987` | 创意工作台快照。纳入参考广告、商品档案、清理工具和相关测试。排除运行中产生的视频、密钥与内部排期 |
| `83749a05` | 达人验证工作区快照。35 个变动文件 |
| `eddf85cd` | MediaKit 工作区快照。完整包含上一行剪辑改动，以该快照为父提交，保留其余增量 |
| `e78ab95a` | 首次合并到本地 main，接入创意工作台 |
| `fd82ec0d` | 第二次合并，整合达人验证及 MediaKit。后续验收以此代码为准 |

三个原工作区各自的未提交状态仍独立保留。接手方不要重复应用旧工作区补丁。仅本地 main 更新，未推送或替换线上服务。早期发布记录见 [validation.md](validation.md)。

### 冲突如何处理

- 报价沿用当前 `plannedStepsFor` 和 `buildBudgetLines`，视频工具使用场景价格与外部配置版本。手动确认、单次限额、复刻试制与恢复各自保留。
- 列表继续使用分页、筛选和账号隔离，补入视频工具名称。任务详情同时保留复刻资产、历史版本、可恢复步骤和媒体结果。
- 短剧采用当前请求构造与校验函数，避免合入重复实现。对象存储测试沿用无需 DNS 的模拟地址。
- 保留当前前端表单名称、原片选择和拍摄方案入口。两份助手工具文案合并为单一实现，重建共享技能种子，验证操作与命名空间。
- 9 个冲突文件均已处理。MediaKit 恢复测试按当前 HTTP 构造函数传入共享预算服务。

## 本次真实执行范围

| 项目 | 结果 | 证据边界 |
| --- | --- | --- |
| 前端 | 28 个测试文件共 196 项通过，类型检查、Vite 构建、ESLint 通过 | 构建有大分包提示。没有用 WebMCP 验收新页面 |
| 一键制作 | 280 个顶层测试通过，2 个跳过 | 不重复计子测试。实际调用本地媒体工具，模型请求用替身 |
| 合并关键用例 | 29 个 MediaKit 基础动作协议子测试、组合复核恢复、限额 HTTP、完整复刻流程通过 | 已计入一键制作测试。未调用真实付费渠道 |
| 服务与媒体 | `cmd/creative-preview`、`cmd/media-worker`、`internal/mediakit`、`referencestorage`、`commerce`、`mediatools`、`creativestudio` 包通过 | `modelregistry` 和 `cut` 编译成功，包内无测试文件 |
| 专项 | 创意预览的带货及模型相关定向测试、剪辑 20 个顶层测试通过 | 未覆盖全套字幕渲染或全部预览路径 |
| 助手 | 操作与命名空间 Go 定向测试通过，技能同步检查通过，Bun 两个文件 9 项通过 | 未执行真实模型会话 |
| 构建和维护 | API、媒体进程二进制均可构建。版本保留工具 6 项通过 | 未在生产机器执行清理或部署 |

结构预算、死代码预算和公开文档审计均通过。当前三平台共有的死代码计数为 182，与基线相同。

**跳过的两项测试**

`TestPGCompatLivePostgresQueue` 缺隔离 PostgreSQL DSN。`TestReferenceSourceRejectsUnsupportedRotation` 在本机 FFmpeg 未写出要求的旋转测试素材。旧版独立 PostgreSQL 实验不能代替合并版回归。合并前全仓 `go test ./...` 有多包超时、桌面端更新和字幕渲染失败。本次按受影响包复跑，完整后端套件仍待验证。

## 重放步骤

从仓库根目录执行。使用干净测试环境，关闭生产通道，不载入生产配置或真实任务库。Go 模块至少要求 1.26，本次使用 Go 1.27.1。前端使用 Bun 1.3.14 实测通过，助手锁文件要求更新的 Bun。建议统一使用部署文件钉选的 Bun 1.4.2。Node 用于运行助手服务，助手测试使用 Bun。

```bash
mkdir -p .local/bin .local/cache/go-build
export GOCACHE="$PWD/.local/cache/go-build"
(cd web && bun install --frozen-lockfile && bun run build && bun run lint)
(cd web && bun test test/replica* test/creative*.test.* test/ad-reference-studio.test.ts test/reference-review-resume.test.tsx test/media-analysis.test.ts test/media-results.test.tsx test/canvas-assistant-presentation.test.ts test/commerce*.test.*)
(cd agent-host && bun install --frozen-lockfile --ignore-scripts && bun test operation-policy.test.mjs tool-namespaces.test.mjs)
(cd backend && go build -o ../.local/bin/ ./cmd/creative-preview ./cmd/media-worker)
(cd backend && go test -count=1 ./internal/operations -run 'Test(HostPolicyContract|DefaultNamespacesCoverAllRegisteredOps|Media.*|.*VideoPlan.*)')
(cd backend && go test -p 2 -count=1 -timeout 5m ./internal/mediakit ./internal/referencestorage ./internal/modelregistry ./cmd/media-worker ./cmd/creative-preview ./internal/commerce ./internal/mediatools ./internal/cut ./internal/creativestudio)
(cd backend && go test -count=1 -run 'Test(Commerce.*|ReferencePrompt.*|.*VisionCapabilit.*|.*MediaKit.*|.*MediaTool.*|.*Douyin.*)' ./internal/creativepreview)
(cd backend && go test -count=1 -run 'Test(.*SRT.*|.*Source.*|.*Cue.*|Compile.*|.*Timeline.*|.*Speech.*|.*ASR.*)' ./internal/editing)
(cd deploy/maintenance && python3 -B -m unittest discover -v)
node scripts/structure-budget.mjs
node scripts/deadcode-budget.mjs
./scripts/audit-public-docs.sh
```

### 一键制作快速验收与完整包回归

```bash
(cd backend && go test -count=1 -v ./internal/oneclick -run '^Test(MediaToolContracts|MediaReviewQuoteRecovery|ReplicaAutomaticFlow|ReplicaLimit.*|ReplicaDefault.*|StrictReviewMatrix27|ReviewEditBatchIsolation|ReviewHistory27)$')
(cd backend && go test -count=1 -v -timeout=6m ./internal/oneclick)
```

完整包部分用例需要另行授权的真实素材，未设置时会额外跳过。素材不会随 Git 包分发。

| 环境变量 | 条件 |
| --- | --- |
| `REPLICA_SAMPLE_DIR` | 下含 `01b`、`06a`、`06b` 原片测试段，用于验证窗口和切点 |
| `REPLICA_RISK_SAMPLE_DIR` | 下含 `01b`、`08b` 的 `原片测试段.mp4`，验证风险帧采样 |
| `REPLICA_SPEECH_VIDEO`、`REPLICA_SPEECH_IMAGE` | 同一组 946 帧口播样片与替换图，验证边界和路由 |
| `CREATIVE_TEST_POSTGRES_DSN` | 仅允许一次性可销毁的空测试数据库。绝不指向生产、日常开发或真实恢复库 |

### 如何解释验证结果

完整替身用例以十秒原片模拟前四秒视频参考、中间两秒沿用、最后四秒口播编辑。系统自动审四张图和两段视频，合成一次，相同报价重复确认没有新增预留。它证明了程序如何分流，不证明真实画面合格。

此前独立实验在 96 个复核输入上复现原版误放行 54 个应拒样本，合并版的同组用例通过。原始模型响应缺失时，历史记录只说明当时的展示结果。进程强退、跨实例清点、持久化检查点和双向切换仍属独立实验。历史受理状态未知的任务没有重新提交。
