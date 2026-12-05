# F-07 执行适配器

> 状态：草案 · 依赖：无 · 里程碑：v0

## 1. 问题

框架要编排的是一批已经存在的 harness：Claude Code、Codex、各类 CLI 与 HTTP 模型。
它们的工具、状态、权限语义、事件格式都不一样。控制平面不可能为每一个写死逻辑，
需要一个稳定的协议边界。

Go 的插件机制不适合承载用户扩展，进程边界同时解决了异构性和语言绑定两个问题。

## 2. 目标

- 用一条协议接入任意 harness，进程隔离
- 能力标签可声明、可探测，调度前据此准入
- 生命周期可管理：启动、握手、派发、心跳、取消、回收
- 错误可映射到统一的节点状态

## 3. 非目标

- 不在 Go 里内嵌 agent 循环
- 不统一各 harness 的提示词风格
- 不做模型路由（路由在 spec 层声明）

## 4. 设计

### 4.1 三种接入方式

| 方式 | 适用 | 特点 |
|---|---|---|
| ACP（Agent Client Protocol）| 原生支持 ACP 的 harness | 首选，有结构化事件与权限协商 |
| CLI 包装 | 只有命令行的工具 | 通用，靠退出码与文件约定，能力较弱 |
| HTTP | OpenAI 兼容接口 / 远端服务 | 无本地进程，需额外的状态管理 |

优先级：ACP > CLI > HTTP。能力不足的组合在准入阶段被拒，不做静默降级。

### 4.2 能力标签

适配器必须声明，运行时据此准入：

| 标签 | 含义 | 缺失时的影响 |
|---|---|---|
| `stateful` | 支持跨调用续接会话 | 不能接多节点复用同一会话的图 |
| `file_access` | 能读写工作目录 | 交付物只能走 stdout，大小受限 |
| `streaming` | 流式输出 | 无实时进度，只能等终态 |
| `cancellation` | 支持协作式取消 | 只能强杀，副作用风险高 |
| `tool_allowlist` | 能按调用限制工具 | 无法做细粒度授权 |
| `structured_output` | 支持 JSON schema 约束 | 交付物需额外的解析与容错 |
| `heartbeat` | 运行期可上报存活 | 长任务只能用超时判定 |

`quad adapter probe <name>` 探测并输出实际能力，与声明不符时告警。

### 4.3 生命周期

```mermaid
sequenceDiagram
    participant R as 运行时
    participant A as 适配器
    participant H as Harness 进程
    R->>A: spawn(config)
    A->>H: 启动
    H-->>A: handshake(capabilities)
    A-->>R: ready(capabilities)
    R->>A: dispatch(node, inputs, budget)
    A->>H: 执行
    H-->>A: event(progress) [可选]
    H-->>A: result(artifacts, usage)
    A-->>R: node.completed
    R->>A: cancel() [超时或用户中止]
    A->>H: SIGTERM → 宽限期 → SIGKILL(进程组)
```

握手超时 30s，心跳间隔 15s（可选），宽限期 10s。

### 4.4 派发契约

适配器收到的输入是自包含的：

```json
{
  "run_id": "...",
  "node_id": "check",
  "attempt": 1,
  "workdir": "/runs/<id>/work/check",
  "inputs": [{"name": "rows", "path": "...", "sha256": "..."}],
  "outputs": [{"name": "report", "path": "artifacts/report.md", "schema": "..."}],
  "instructions": "...",
  "limits": {"wall": "20m", "tokens": 200000},
  "idempotency_key": "..."
}
```

路径必须都已实体化。适配器不解析 `$nodes.x` 这类引用，引用在控制平面解析完。

### 4.5 结果与错误映射

| 适配器结局 | 节点状态 |
|---|---|
| 正常结束 + 交付物存在 | completed（仍需过 F-06 校验）|
| 非零退出 + 可重试错误码 | exception |
| 非零退出 + 不可重试 | failed |
| 超时 / 心跳丢失 | exception（首次）→ failed（重试耗尽）|
| 协议错误 / 握手失败 | rejected |
| 被取消 | cancelled |

适配器负责把自家错误码翻译成统一分类，翻译表放在适配器内，不进核心。

### 4.6 沙箱：bubblewrap

v0 用 bubblewrap（`bwrap`）做进程级隔离：无 root、单文件、启动开销在毫秒级。
本机（Debian 13 / WSL2，bwrap 0.11.0）已实测非特权 user namespace 可用。

基线策略：

```bash
bwrap \
  --die-with-parent --new-session \
  --unshare-all --unshare-user --disable-userns \
  --cap-drop ALL \
  --clearenv \
  --ro-bind /usr /usr \
  --ro-bind-try /bin /bin --ro-bind-try /sbin /sbin \
  --ro-bind-try /lib /lib --ro-bind-try /lib64 /lib64 \
  --ro-bind /etc/ssl /etc/ssl \
  --proc /proc --dev /dev --tmpfs /tmp \
  --bind "$WORKDIR" /work \
  --ro-bind "$CHECKS" /checks \
  --ro-bind "$ARTIFACTS" /artifacts \
  --chdir /work \
  --setenv PATH /usr/local/bin:/usr/bin:/bin \
  --setenv HOME /work \
  /bin/sh -c "$CMD"
```

要点：

- `--unshare-all` 同时隔离 net/pid/ipc/uts/cgroup，默认无外网
- `--unshare-all` **不含** user namespace，必须显式加 `--unshare-user`；
  否则 `--disable-userns` 直接报 `requires --unshare-user`
- `--die-with-parent` 加 PID 命名空间，父进程死亡后整组回收，不留孤儿
- `--clearenv` 后按白名单 `setenv`，凭据无从泄漏
- `/checks` 与 `/artifacts` 只读挂载，落地 F-11 的只读保护
- `--cap-drop ALL`，进程不持有任何 capability
- merged-/usr 系统里 `/bin`、`/sbin` 是软链，漏绑会得到
  `execvp /bin/sh: No such file or directory`；用 `--ro-bind-try` 兜住

基线在本机（WSL2 / Debian 13 / bwrap 0.11.0）实测结果：

| 检查 | 实测 |
|---|---|
| 用户 | `uid=1000`，非 root |
| capability | `CapEff: 0000000000000000` |
| 环境变量 | 宿主 secret 不泄漏（`leak=[]`）|
| 工作目录 | 可写 |
| `/usr` | 只读 |
| 网络 | 无网络接口，外网不可达 |

已知限制，需要补：

| 限制 | 补法 | 阶段 |
|---|---|---|
| 不做 CPU/内存限制 | cgroup v2（`systemd-run --user --scope -p MemoryMax=...`）| v0 |
| 不做 syscall 过滤 | `--seccomp` profile | v2 |
| 仅 Linux | macOS 用 `sandbox-exec`，原生 Windows 用 WSL/Job Objects | v2 |
| 依赖非特权 userns | 启动探测 `unshare -Ur true`，失败给明确提示 | v0 |

宿主兼容性提示：Ubuntu 23.10+ 默认开启
`kernel.apparmor_restrict_unprivileged_userns`，会让 bwrap 直接失败。
启动时必须探测，不能假设可用。

网络：开启时用 `--share-net`。域名级白名单在容器内做不到，
由控制平面上的代理实现，子进程通过 `HTTP(S)_PROXY` 指向代理。

沙箱接口抽象成 `Sandbox` 接口，v0 只实现 bubblewrap 驱动。

## 5. 失败模式

- **适配器泄漏资源**：子进程退出但文件句柄/端口未释放。退出时统一回收进程组与临时目录
- **能力声明造假**：声明 stateful 实际无状态。以 probe 结果为准，声明仅作提示
- **CLI 包装的脆弱性**：靠正则解析输出，工具升级即失效。优先推动 ACP，CLI 只做兜底
- **环境差异**：WSL / macOS / Linux 的进程信号语义不同。取消逻辑需要平台分支与测试
- **凭据透传**：环境变量白名单漏配导致 token 泄露。默认拒绝，显式放行

## 6. 验收标准

- [ ] 三个真实 harness（含一个 CLI 包装）跑通完整派发与取消
- [ ] 取消后 10s 内进程组全部回收，无残留
- [ ] 每种错误映射有集成测试
- [ ] probe 结果与声明不一致时产生明确告警
- [ ] 适配器崩溃不影响控制平面

## 7. 开放问题

- ACP 版本演进如何兼容，是否需要能力协商的最小公共集
- 是否支持常驻适配器进程（省启动开销），与隔离性如何权衡
- 远端 HTTP harness 的会话状态由谁持有
