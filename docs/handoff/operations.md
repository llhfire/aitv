# 本机运行与运维

## 前置条件和启动边界

需要 Go（版本见 `backend/go.mod`）、Bun（使用 `web/bun.lock`）、支持所需编解码和 `subtitles`/libass 的 FFmpeg、TOS 凭据，以及已存在的隔离预览数据目录。源码构建产物、私密文件和数据不在仓库中。

预览强制监听 `127.0.0.1`，要求数据根目录是非符号链接目录，含 `.creative-preview-only` 标记和已存在的 `accounts.sqlite`。启动过程可能执行数据库迁移；**先备份，再运行**。不要把标记补到原系统数据目录，也不要把服务改为公网监听。`-oneclick` 加载一键路由，`-oneclick-worker` 才运行已确认的后台任务；开启 worker 可能恢复既有任务并调用付费模型，必须先检查待执行任务和运营配置。

在受信任的隔离副本中，可按以下模板操作（路径从受限交接清单获取；不在命令行填写密钥值）：

```sh
cd web
bun install --frozen-lockfile
bun run build
cd ../backend
go build -o "$CREATIVE_PREVIEW_BINARY" ./cmd/creative-preview
"$CREATIVE_PREVIEW_BINARY" \
  -root "$CREATIVE_PREVIEW_ROOT" \
  -host creative-lab2.localhost -port 8906 \
  -canvas-dist "$CREATIVE_CANVAS_DIST" \
  -tos-env-file "$CREATIVE_TOS_ENV_FILE" \
  -oneclick
```

上例有意没有开启 worker；首次运行、升级或切换数据前均先检查配置。`CREATIVE_CANVAS_DIST` 使用独立固定构建目录：正在被浏览器使用的构建不能被直接覆盖，升级保留旧哈希静态文件以免旧页面 chunk 加载失败。模型插件路径与本机网络代理设置见受限交接清单；生产网络不得沿用本机 Fake-IP 兼容设置而不审查。

TOS 配置文件须为私有普通文件、绝对路径，权限不能允许组或其他用户访问。解析字段为 `TOS_BUCKET`、`TOS_REGION`、`TOS_ENDPOINT`、`TOS_ACCESS_KEY_ID`、`TOS_SECRET_ACCESS_KEY`；不要提交配置文件、打印其值或用聊天传递凭据。运营后台配置模型、阶段和价格；先验证线上网络及适配能力，勿认为本机测试即代表大陆云服务器可用。

## 备份、恢复和回退

- 停止前确认一键任务和画布任务无待运行、执行或未知结果；保留上游任务 ID 和对账状态。停止所有写入者、确认进程退出；不得随意杀死正在进行的付费任务。
- 对三份 SQLite 使用一致快照或 SQLite 在线备份 API，核对 WAL 与 `PRAGMA quick_check`；同时备份完整画布工作区资源、账号库所需 `model-keys/.settings-key`、模型加密配置、TOS 对象及映射、迁移清单、版本和历史引用。不能只复制 `.db` 主文件而忽略活动 WAL，也不能只备份 TOS。
- 独立安全保管私有配置和解密密钥，确认恢复路径、访问权限与可读性；丢失或替换 `.settings-key` 会使历史原文或模型配置不可解密。不要让程序悄悄创建替代密钥。
- 在隔离目录恢复同一时间点的数据库、密钥、文件和对象，并用匹配版本启动、检查账号隔离、旧作品及资源；保留备份不覆盖原件。回退是完整数据加匹配代码的回退，不是仅替换二进制。
- 维护恢复演练记录、保留策略、对象生命周期和异地备份；这些能力尚未证明满足正式生产要求。

## 任务故障处理

1. 先查任务中心的状态、步骤、时间和安全错误，再核对上游与费用；日志中禁止暴露签名 URL、密钥和原始敏感载荷。
2. 有已知上游任务时使用原任务取回路径；确认不了是否提交或扣费时保留待核对，不要重复生成或人工退费。
3. 租约失效会停止执行，重启可能触发恢复；操作前核对任务、账务和对象状态。必要时停 worker 做只读排查。
4. 素材无法读取时检查归属、对象存在、签名有效期和 TOS 网络。不要通过放宽鉴权或删除旧记录解决。

API 与工作区能力以 `backend/internal/creativepreview/` 及其测试为准；上线前还须完成监控、告警、审计留存、容量及恢复演练。
