# 状态、测试与上线阻断

本文汇总一次本机隔离预览的证据；测试结果不是未来部署或所有数据的保证。历史记录中的早期状态会被后续阶段覆盖，发生矛盾时先看最新代码、当前配置和测试证据。

## 已有证据

| 项目 | 证据及限制 |
| --- | --- |
| 登录和隔离 | 有两个测试账号的 HTTP 画布、TOS 资源、运营权限隔离检查；一键任务与历史导入另有归属、重放和 race 测试。还需在最终部署做完整多账号验收。 |
| 四类制作 | 产品口播、参考生成新片、小剧场和短剧分别在隔离账号做过真实模型与 TOS 链路；产品口播使用已有首帧；短剧为控制成本使用两个短分镜且清空对白。这不是四类最终统一界面的完整浏览器验收。 |
| 参考原片编辑 | 单次真实 `edit` 上游返回 `chat_stream_incomplete`；按原任务取回仍失败，未重新创建。原任务和待核对结算要保留，不能标为成功。 |
| 配音与口型 | Qwen 配音做过单项真实音频生成和回读；运营要配置可用模型与价格。MediaKit 口型仅注册协议，缺有效凭证和权限验证，保持禁用。 |
| 历史与素材 | 历史摘要和详情在独立副本重复导入；错误及日志解密逐字段对照源快照，接口只显示安全内容。旧媒体的部分文件与 TOS 对象有大小和哈希读回证明，不代表所有历史数据均逐字段验收。 |
| 已有画布交接 | 隔离 WebMCP 实际操作登录、打开日志、选择已有画布及送入；两个旧节点逐字段不变，新增一个预期视频节点，点击新节点后出现 video 元素。没有验证实际解码播放帧；隔离仪表只注入测试副本。另有真实 TOS 只读资源及跨账号拒绝的 HTTP 演练。 |
| 代码检查 | 已有前端构建、类型检查、lint、交接及恢复 41 项测试、定向 Go race、结构/死代码预算与公开文档审计记录；测试覆盖范围和时点不同，不能称全仓测试通过。上次完整预览包 race 重跑中断，未取得结果。 |
| 数据保护 | 最近一次预览更新前检查无运行中的任务并备份；更新前后原有 20 + 5 + 86 张表摘要一致，三库 `quick_check` 正常、密钥未改变。该比较只证明那个时间窗口内的表，不能替代交付时新备份。 |

WebMCP 指南在当时受 Modern Web Guidance 的 Origin Trial 门禁限制，测试工具使用实验性接口且只安装在隔离副本；未据此宣称正式预览全部浏览器流程通过。浏览器验收遵循交接方当前的项目规则。

## 上线前必须完成

- 现有 `creative-preview` 仅监听本机。设计并验证正式网络入口、TLS、代理、会话安全、登录防护、权限、环境隔离、模型与密钥托管。
- 单机 SQLite 与进程内 worker/限流不是已经验收的多实例队列；需要完成共享持久化、并发领取、故障转移、幂等和费用核对方案，再在真实部署环境压力及故障演练。
- 运营必须配置经过大陆云服务器网络验证的可用模型、价格、额度和计量；实际供应商费用未完整核算，不能用测试零积分价格上线。确认 TOS 生命周期、访问策略和签名有效期。
- 提供带 libass 的 FFmpeg 并验证字幕、转场、拼接及产物；确认视频实际播放、跨账号全链路、旧作品与素材恢复、备份回滚。
- 参考原片编辑仍有上游失败，口型仍缺凭证；不可在产品中宣称已通过。确认相关供应商权限、模型可用性和稳定性后再单独验收。
- 用户提供的参考视频指南描述了更宽泛的供应商能力；当前实现的 `edit` 路径要求原片加参考图，且服务器探测原片时长为 4 至 30 整秒。指南中的无参考图、小数秒编辑不能据此视作本项目已支持；`reference` 与 `edit` 的校验分别以现有代码为准。
- 按仓库 `LICENSE`、`NOTICE` 和第三方组件许可核实对外服务所需书面授权及范围；交接记录不证明授权已取得。

## 可重复的无付费检查

在仓库根目录执行 `node scripts/structure-budget.mjs`、`node scripts/deadcode-budget.mjs`、`./scripts/audit-public-docs.sh`。前端可在 `web/` 执行 `bun run lint`、`bun run build` 和针对交接的 `bun test test/canvas-video-handoff.test.ts test/canvas-resource-handoff-plan.test.ts test/canvas-local-generation-recovery.test.ts test/canvas-generation-recovery-eligibility.test.ts`。后端可在 `backend/` 执行 `go test -race ./internal/creativehistory` 和有针对性的 `go test -race ./internal/creativepreview -run 'TestCreativeHistoryAPIOwnerAndBinding|TestCanvasVideoHandoffRoutesPreserveOwnerAndDocuments'`。这些检查使用测试数据，不替代真实生产验收；若环境或命令失败应如实记录。
