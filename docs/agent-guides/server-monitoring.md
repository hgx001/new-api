# 服务器监控

服务器详情的监控由机器上的 `scripts/server_metrics_collector.py` 采集并上报；
接口只返回真实采样，超过三分钟没有新采样时显示无数据。首次采集前不存在历史曲线。
CPU 使用 cgroup v2 配额（不可用时用 `/proc/stat`），内存使用 cgroup 限额，网络统计
默认路由接口的收发总量，磁盘由 `--disk-path` 指定，NVIDIA 指标通过 `nvidia-smi` 读取。
多 GPU 使用率为算术平均，温度为最高值；没有 GPU 数据时返回空值。每分钟最多保留一个采样，
采样按实例隔离，查询窗口为 24 小时。

采集器通过 `--lease-attribution` 上报 `lease_active` 时，`lease_active=false`（仅平台自营
服务占用 GPU，包括 ComfyUI `main.py --port 8188`、`asr_server.py` 和 `/opt/arcreel` 下的
`llama-server`）会把**所有展示指标按空闲 0 返回**：CPU、内存、磁盘、网络、GPU、温度曲线
和概览值都显示为空闲；原始采样仍完整保留在数据库。只有租户非平台 GPU 进程在跑
（`lease_active=true`）才显示真实值。

旧的兜底路径：按实例配置 `server_metric_credentials.masked_channel_id` 后，仅当采集器在 GPU 采样前后
确认运行中的 ComfyUI 任务及 GPU 进程未变化，且所有运行任务均有 new-api 来源证据时，
页面 GPU 使用率和曲线显示 0；原始值保留在 `gpu` 列，展示值保存在 `gpu_display`。
视频任务可通过该渠道的 new-api 上游任务号匹配；同步图片不返回任务号，依靠渠道请求头
`X-Monitor-Origin` 和 GPU 网关本地 token 文件的校验，在网关任务记录中标记来源。
这个标识仅用于监控，不改变授权、调度、计费或实际 GPU 负载。渠道头和 GPU 文件里的 token
必须一致，均按凭据处理，不输出日志或提交仓库。没有 token 时回退为真实显示。
有其他 GPU 进程、任务来源未知、查询失败或任务切换时显示真实值，不靠「匿名」判断来源。
历史上没有归属信息的采样不回填。

每台机器使用独立的随机上报凭据，仅保存其 SHA-256 摘要在 `server_metric_credentials`。
管理员接口 `POST /api/server/provisioning/instances/:id/metrics-credential` 轮换凭据，
返回值仅交给该机器、以 600 权限保存在本地文件；轮换后旧凭据失效。上报地址为
`https://<站点>/api/server/metrics/report`。用户查询接口仍执行实例所有权校验。
不能把凭据写进仓库、日志或命令行参数；必须用 HTTPS。

启动示例：`python3 server_metrics_collector.py --url https://<站点>/api/server/metrics/report --token-file <600权限文件> --disk-path <要监控的挂载点>`。
AutoDL 容器重建后进程会消失，必须由实例的开机启动机制重新启动采集器；开机机制未启用时，
容器重建后页面会显示无数据，而不是填充模拟值。
