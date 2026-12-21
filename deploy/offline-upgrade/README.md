# 离线镜像升级

发布包包含完整的 `image.tar.gz`、`release.env`、`SHA256SUMS` 与本目录脚本。
通过 Xftp 将压缩包和同名 `.sha256` 上传到服务器 `/opt`，校验通过后解压并执行 `bash ./deploy.sh`。

升级脚本从现有 `sub2api` 容器标签发现 Compose 项目、服务、工作目录和配置文件，保留已有数据库、环境配置和数据卷；仅停止并重建应用服务。停止前后检查未结算的视频/图片任务，备份数据库和 `/app/data`，保留上一镜像标签。新容器健康检查失败时自动切回上一镜像。

不会使用 `docker cp` 覆盖容器内程序。`last-backup-path.txt` 中记录备份目录，目录内保留 Compose 快照与镜像回退脚本，不应删除。

需要回退时（正常升级不执行）：

```bash
BACKUP_DIR="$(cat ./last-backup-path.txt)"
bash "$BACKUP_DIR/rollback.sh" "$BACKUP_DIR"
```

回退只切换镜像，不自动恢复旧数据库，避免覆盖升级后客户的充值和消费。成本对账为新增表/列，旧镜像可忽略这些列，但旧版本没有“已实账不被重估覆盖”的保护，回退后不要执行历史成本重估。
