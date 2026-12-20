# 单机发布目录清理

此维护任务适用于独立目录发布的 BeefTV systemd 服务。每小时检查一次，启动时间最多随机延后 90 秒。定时器启用持久化，开机后补查错过的周期。

- 以发布目录下可执行文件的修改时间排序，同时间按目录修改时间和名称排序。保留最新五份完整版本，额外保护当前服务、其发布前备份单元指向的版本以及其他进程正在使用的工作目录和可执行文件。
- 遇到未识别的布局、额外文件、不完整版本或链接目录，保留该目录。运行版本无法核对或发现嵌套挂载时，停止清理。排查时先查看服务日志。
- 项目 Go 编译缓存超过 2 GiB 时运行 `go clean -cache`。下一次编译会慢一些。模块下载缓存、构建源目录、用户数据、素材与数据库备份独立保留。
- 构建和切换脚本应从操作开始到结束持有同一把 `/opt/beeftv/private/publish.lock` 文件锁。清理拿不到锁或发现运行中的 Go 构建时跳过本次。部署新机器时先创建锁文件。

## 安装与验证

在维护目录运行 `python3 -B -m unittest discover -v`。以下命令适用于已部署的 Linux 服务器，需管理员权限。首次安装先查看预演列出的保留和过期版本。

```sh
install -D -m 0755 retention.py /usr/local/libexec/beeftv-retention.py
install -m 0644 beeftv-retention.service beeftv-retention.timer /etc/systemd/system/
systemd-analyze verify /etc/systemd/system/beeftv-retention.{service,timer}
systemctl daemon-reload
/usr/bin/python3 -I /usr/local/libexec/beeftv-retention.py
```

确认清单后执行首次清理并启用定时器。

```sh
systemctl start beeftv-retention.service
systemctl enable --now beeftv-retention.timer
systemctl list-timers --all beeftv-retention.timer
journalctl -u beeftv-retention.service --no-pager -n 50
```

暂停后续调度使用 `systemctl disable --now beeftv-retention.timer`。此操作不会恢复已经删除的发布文件。
