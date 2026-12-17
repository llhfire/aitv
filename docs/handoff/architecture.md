# 系统架构与功能

## 边界与请求链

BeefTV 的 React/Vite 工作区承载画布及创意工作台页面；Go 的 `creative-preview` 在回环地址提供身份、授权后的画布、素材、任务和运营 API。它组合了 BeefTV 画布服务与改造模块，并非可以直接暴露公网的生产入口。上游 `cmd/server`、桌面版与此预览的权限和数据目录不同，切勿把它们当成相同部署。

```text
浏览器 / 登录会话
  └─ 统一工作区：画布、一键制作、素材库、任务中心、旧作品、运营
       └─ 本机受限预览 Go HTTP
            ├─ 账号与权限 / 运营模型价格 / 任务报价、预算和账本 → 账号 SQLite
            ├─ 素材元数据 / 旧作品归档 / 对象映射 → 素材 SQLite → 私有 TOS
            ├─ 画布、历史、节点和资源引用 → 画布 SQLite 与工作区资源
            └─ 任务 worker → 公网模型 → TOS；FFmpeg 负责必要的视频拼接
```

实际运行需身份 Cookie 和 `X-Creative-Workspace-Id` 一致；写请求还校验来源。画布及资源由服务端判断所属账号，运营接口由服务端判断管理员。不要只依赖侧栏是否隐藏。模型凭据仅在服务端加载，加密配置和密钥必须成对保管。

## 工作流

四个入口为产品口播广告、短剧创作、参考广告、搞笑带货小剧场。运营配置各阶段模型及价格；确认报价后预留预算，worker 处理阶段，终态按已确认结果结算。短剧分镜最多三路并行并可拼接。生成结果保存为素材，完成任务可送入新建或当前账号已有画布。交接期间保留原节点几何信息，新视频作为单独节点追加；并发修改仍以最新状态为准。

任务中心区分一键任务与迁入的只读画布历史；视频操作包括已知上游任务取回与尝试历史。提交结果不明时不得自动重新提交付费请求。已完成或已失败一键任务可隐藏和恢复，隐藏不删除结果或账目。详情展示经过安全处理的错误和日志，原始记录按账号、任务和来源绑定后加密保存。

## 素材与存储

TOS 中使用用户隔离的对象键；上传、读取和提供模型引用前验证归属。普通素材的受控签名读取为 15 分钟；提供给模型的签名读取为 12 小时，这些是链接有效期，不是对象生命周期。对象与缩略图何时过期取决于实际存储桶生命周期配置，不能据签名时长推断。素材库支持标签、版本关联、分页和画布/项目引用；实体删除和 GC 未启用，避免误删被历史引用的内容。

画布和任务数据由 SQLite 保存，TOS 不是数据库备份。媒体副本可能以后台异步方式写入 TOS，离线或失败时不能假定已经同步；要检查对应清单与读回结果。参考视频和图片发送前由后端确认归属并签发模型可读取的链接；不能把 `blob:` 或本机文件路径作为上游地址。

## 代码地图

| 模块 | 位置 |
| --- | --- |
| 受限预览组合入口 | `backend/cmd/creative-preview/`、`backend/internal/creativepreview/` |
| 账号、积分、模型阶段、运营读取 | `backend/internal/creativestudio/`、`backend/internal/modelregistry/` |
| 一键任务、报价、租约、结算、适配和拼接 | `backend/internal/oneclick/` |
| 素材对象、签名和引用 | `backend/internal/tosassets/`、`backend/internal/referencestorage/`、`backend/internal/mediabackup/` |
| 旧作品及历史导入 | `backend/internal/legacyimport/`、`backend/internal/creativehistory/`、`backend/cmd/creative-*-import/` |
| 用户归属和画布操作 | `backend/internal/handler/creative_principal.go`、`backend/internal/bootstrap/operations_canvas.go`、`backend/internal/repository/` |
| 前端入口 | `web/src/router.tsx`、`web/src/pages/creative*/`、`web/src/services/api/creative-*.ts` |
| 画布送入和几何保护 | `web/src/pages/canvas/use-canvas-resource-handoff.ts`、`canvas-handoff-geometry.ts` |

具体 API 的方法、参数与错误码应以相应 handler 和测试为准；历史入口为 `GET /api/creative-history/tasks`、`GET /api/creative-history/tasks/{id}/detail`，一键任务入口为 `/api/oneclick/jobs`，素材为 `/api/resources`，运营入口为 `/api/creative-operations/`。这些接口仍受会话与工作区约束。
