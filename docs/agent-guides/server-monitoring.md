# 服务器监控

服务器详情的监控由机器上的 `scripts/server_metrics_collector.py` 采集并上报；
接口只返回真实采样，超过三分钟没有新采样时显示无数据。首次采集前不存在历史曲线。
CPU 使用 cgroup v2 配额（不可用时用 `/proc/stat`），内存使用 cgroup 限额，网络统计
默认路由接口的收发总量，磁盘由 `--disk-path` 指定，NVIDIA 指标通过 `nvidia-smi` 读取。
多 GPU 使用率为算术平均，温度为最高值；没有 GPU 数据时返回空值。每分钟最多保留一个采样，
采样按实例隔离，查询窗口为 24 小时。

每台机器使用独立的随机上报凭据，仅保存其 SHA-256 摘要在 `server_metric_credentials`。
管理员接口 `POST /api/server/provisioning/instances/:id/metrics-credential` 轮换凭据，
返回值仅交给该机器、以 600 权限保存在本地文件；轮换后旧凭据失效。上报地址为
`https://<站点>/api/server/metrics/report`。用户查询接口仍执行实例所有权校验。
不能把凭据写进仓库、日志或命令行参数；必须用 HTTPS。

启动示例：`python3 server_metrics_collector.py --url https://<站点>/api/server/metrics/report --token-file <600权限文件> --disk-path <要监控的挂载点>`。
AutoDL 容器重建后进程会消失，必须由实例的开机启动机制重新启动采集器；开机机制未启用时，
容器重建后页面会显示无数据，而不是填充模拟值。
