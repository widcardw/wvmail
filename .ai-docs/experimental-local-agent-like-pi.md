# Use Local Agent Like Pi instead of Adding API Keys manually again

## 结论

**不建议现在就做“自动检测并默认使用”**。这个功能技术上做得到，但收益主要集中在“已经装了 coding agent 的开发者”，维护成本和隐私风险都很高。

比较合理的是做成**可选的实验性 Local Agent Provider**：检测到就列出来，用户手动选择并确认后，才用它跑翻译/摘要；默认仍然走现在的 API Key / 自定义 Base URL。首批只支持 Pi、Codex，DSH 可以接但放到后面。

## 现成样例

- **thwip** 是最接近的完整样例：自动检测 Claude Code / Codex / Antigravity 等 CLI，直接复用它们自己的登录态，不需要 API Key；Codex 走 App Server JSON-RPC，Claude 走 `stream-json` print 模式。说明“检测 + 复用登录”可行，但它是 Beta、单人维护，且明确不加额外权限限制。[thwip](https://pypi.org/project/thwip-cli/)
- **iterion 的 Go `detect` 包** 和 wvmail 的技术栈最接近：扫描环境变量、CLI 二进制、认证状态，带 TTL 缓存，`codex` 默认不自动选。可以直接借鉴它的 `BackendStatus` / `ProviderStatus` 设计。[iterion detect](https://pkg.go.dev/github.com/SocialGouv/iterion/pkg/backend/detect)
- **Orca 的修复 PR** 说明检测的真实坑：macOS 上 GUI/版本管理器安装的 Codex、Cursor、OpenCode 经常不在 PATH，需要“扫 PATH + 常见安装目录”双路径。[Orca #18336](https://github.com/stablyai/orca/pull/18336)
- **ccproxy / cli2api** 是另一条路：把 Claude Code 包成 OpenAI 兼容 HTTP API，wvmail 现有 LLM 客户端几乎不用改。但多一个本地守护进程，且是第三方。[ccproxy](https://pkg.go.dev/github.com/guryn/ccproxy)、[cli2api](https://pypi.org/project/cli2api/)

## 各工具的接入面

| 工具 | 一次性调用 | 结构化输出 | 禁工具/会话 | 备注 |
|---|---|---|---|---|
| **Pi** | `pi --print` / `--mode json` | JSONL 事件流 | `--no-tools`、`--no-session`、`--no-context-files` | 最适合这个场景，限制最干净 |
| **Codex** | `codex exec` | `--json` / `--output-schema` | 默认 `read-only`，不跑网络/编辑 | 复用现有登录；建议 `--skip-git-repo-check` |
| **Claude Code** | `claude -p` | `--output-format json` | `--bare` 跳过 hooks/MCP；但 bare **不使用订阅登录**，要 `ANTHROPIC_API_KEY` | 不加 bare 会加载项目 hooks/MCP，风险高 |
| **OpenCode** | `opencode run` | `--format json` | 没有 `--no-tools`，要自定义无工具 agent | `--auto` 不要用 |
| **DSH** | `dsh --profile headless --json -` | NDJSON：`session` / `text` / `final` | `--permission-mode` + 自定义 profile | 见下 |

来源：[Pi CLI](https://docs.pi.dev/latest/cli)、[Codex exec](https://github.com/openai/codex/blob/640192ac3d058e96ec16344006a8378605e5e531/docs/exec.md)、[Claude headless](https://code.claude.com/docs/en/headless)、[OpenCode CLI](https://opencode.ai/v1/docs/cli.md)。

## DSH 能不能接

**能接，而且入口很干净**。本机 0.2.2-rc.5 已确认：

```bash
dsh --profile headless --json -   # 从 stdin 读任务，stdout 输出 NDJSON
```

事件流以 `session` 开始、`final` 结束；`final.reason` 和退出码能判断是否完成。也可以走 `dsh --profile acp` 的 ACP 长连接，但对“翻译一段邮件”来说太重。

三个坑：

1. **headless 默认不读 GUI 保存的凭据**，只用环境变量 / `.env` / `$DSH_HOME`。用户如果在 GUI 里登录过 DeepSeek，shell 出来跑 `dsh headless` 不一定有模型可用，需要额外配置。
2. **它是 agent runtime，不是 completion API**：会带工具、沙箱、session 持久化、系统提示；一次翻译要启动一整个 agent，延迟和资源占用都高于直接调 HTTP。
3. **邮件正文是不可信输入**：如果 agent 带 shell/文件工具，恶意邮件可能诱导它执行操作。必须用无工具 profile / 最小权限 preset，并接受它会写 session 日志。

所以 DSH 适合做“已有 DSH 的开发者”的可选后端，不适合作为默认路径。

## 值不值得

**收益**：省掉配置 API Key；复用用户已经付费的 CLI 订阅；对开发者用户有吸引力。

**成本**：

- 检测层：PATH + 常见安装目录 + 版本 + 认证探测 + 手动路径覆盖，约 3–5 天；
- 每个 agent 一个 adapter（argv、输出解析、超时、错误映射），2–4 天/个；
- UI/Provider 抽象、隐私确认、测试，约 1 周；
- 之后是持续的版本兼容维护：5 个工具 × 3 个平台 × 频繁的 CLI 变更。

**风险**：

- 延迟通常 5–15 秒，明显慢于直接 API；
- agent 会把 session / 邮件内容写到本地日志；
- 订阅型 CLI 用于非编码用途，可能违反服务条款或触发限额；
- GUI app 的 PATH 很短，检测很容易“明明装了却找不到”。

## 建议

如果要做，建议这个 MVP：

1. 新增一个 **“Local Agent（实验性）”** provider，默认关闭，不自动选择；
2. 先只支持 **Pi + Codex**：Pi 用 `--print --no-tools --no-session --no-context-files`，Codex 用 `codex exec --json --sandbox read-only`；
3. 固定空临时目录作为 cwd，30–60 秒超时，杀进程组，只取最终 assistant 文本；
4. 检测结果只做展示，用户点“测试”并明确同意后才启用；
5. DSH 作为第二阶段，用独立的 `DSH_HOME` + 无工具 permission preset；OpenCode 需要先配无工具 agent；Claude Code 如果走 `--bare` 就失去“复用订阅”的意义，优先级最低。

一句话：**“检测”本身不难，难的是长期维护和安全边界；作为开发者可选实验功能值得，作为邮件客户端的默认 AI 路径不值得。**
