# 阿里百炼语音识别

- `qwen-audio-3.1-asr-flash` 与 `qwen3-asr-flash` 通过独立的阿里渠道，以本站 `POST /v1/audio/transcriptions` multipart 接收一个 `file`，返回 `json` 或 `text`。不支持流式、字幕格式与说话人分离；音频单次上限 10 MB，具体格式以适配器白名单为准。
- 两个模型的 DashScope 请求结构不同：前者用 `type=input_audio` 和 `input_audio.data`，后者用 `audio`。语言提示和上下文分别映射到各自的参数；请求转发为 Base64 Data URI。
- 3.1 根据上游 `input_tokens` 和 `output_tokens` 结算；qwen3 按上游 `seconds` 结算，内部按每分钟 1000 个计费单位换算，输出 token 不计费。上游用量缺失时明确失败，不用不可靠的猜测数结算。定价金额由生产 `ModelRatio` / `CompletionRatio` 决定；汇率取同机 `Price`，需两台同步并核对。
- 生产渠道应与原有万相视频渠道分离，密钥只在数据库内部复制；先发支持适配器的双机同版本，再配置渠道、模型目录和定价，确保缓存生效。不要在日志、测试输出或提交中写入 API Key。
