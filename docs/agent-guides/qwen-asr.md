# 阿里百炼语音识别

- 公开名只有 `qwen3-asr-flash`（2026-12-09 用户决定：原公开名 `qwen-audio-3.1-asr-flash` 并进来并退役）。渠道 `model_mapping` 把它转上游 `qwen-audio-3.1-asr-flash`，所以**协议格式跟上游名走、计费跟公开名走**：请求体 model、请求结构、响应解析都按上游 3.1 走，计费按 `qwen3-asr-flash` 的 `ModelRatio`（¥13.2/百万输入 Token，`CompletionRatio=0` → 输出 token 不计费，实测约 ¥0.61/小时）。旧公开名已下架（目录软删、abilities 删除、两个价格键删除），调用它返回 503「分组下无可用渠道」。
- 本站 `POST /v1/audio/transcriptions` multipart 接收一个 `file`，返回 `json` 或 `text`。不支持流式、字幕格式与说话人分离；文件上限 10 MB，格式按适配器白名单；上游单次时长上限 300 秒，超了上游报 `audio duration ... over service process (300s)`；上游解不了的音频报 400 `DECODE_ERROR`（常见于空/截断文件）。
- 上游请求结构（3.1）：`type=input_audio` + `input_audio.data`，`parameters.format` 取文件扩展名，语言提示映射到 `language_hints`，音频转 Base64 Data URI。上游用量按真实 `input_tokens` / `output_tokens` 结算，用量缺失时明确失败，不用不可靠的猜测数结算。
- 渠道：`#37 Aliyun-Qwen-ASR`（老 key，priority 0，重试兜底）与 `#38 Aliyun-Qwen-ASR-2`（用户提供的 key，priority 1，主力），两条都只挂 `qwen3-asr-flash`、base `https://dashscope.aliyuncs.com`。定价金额由生产 `ModelRatio` / `CompletionRatio` 决定；汇率取同机 `Price`，需两台同步并核对。
- 密钥只在数据库内部复制，不在日志、测试输出、文档或提交中出现；渠道与万相视频渠道分离。
- 生产备份表（回滚按表还原，两台同名）：新增 `#38` 用 `bak_20261209_ali_asr_ch37` / `bak_20261209_ali_asr_ch37_abilities`；公开名合并用 `bak_20261209_qwen_asr_rename_models` / `_abilities` / `_channels` / `_ratio`。
