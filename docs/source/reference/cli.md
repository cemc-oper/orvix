# 命令参考

orvix 提供六个功能子命令：`generate`、`submit`、`status`、`watch`、`kill`、`version`，
另有 cobra 自带的 `help` 与 `completion`（生成 shell 补全脚本）。

所有命令支持 `--debug`，向 stderr 输出调试日志（解析、后端选择、实际执行的调度器命令等）。
任何命令出错时，向 stderr 打印 `orvix: <错误>` 并以退出码 1 结束；成功为 0。

## orvix generate

```bash
orvix generate [flags] <脚本>
```

解析 `#ORVIX` 指令并生成翻译后的脚本，**不提交**，也不生成 `.info.yaml`。

| 选项 | 默认 | 说明 |
|---|---|---|
| `--scheduler=<名称>` | 空 | 强制指定后端，覆盖脚本中的 `scheduler=` |
| `--output-script=<路径>` | `<脚本>.submit` | 自定义生成脚本路径 |

输出与退出码：

- 成功：stdout 打印 `Generated: <绝对路径>`，退出 0。
- 失败：退出 1，**仍写出 `<脚本>.submit.log`** 记录错误（首行标签为 `ERROR: orvix submit failed`）。

```bash
$ orvix generate myjob.sh
Generated: /abs/path/myjob.sh.submit
```

## orvix submit

```bash
orvix submit [flags] <脚本>
```

生成翻译后的脚本并提交。普通提交成功时 stdout 只打印一行作业号，
`--watch` 会在作业号之后继续输出监视结果。

| 选项 | 默认 | 说明 |
|---|---|---|
| `--dry-run` | `false` | 只把翻译后的脚本写到 stdout，不提交，不写 `.submit` / `.info.yaml` |
| `--scheduler=<名称>` | 空 | 强制指定后端 |
| `--output-script=<路径>` | `<脚本>.submit` | 自定义生成脚本路径 |
| `--output-info=<路径>` | `<脚本>.info.yaml` | 自定义元数据 sidecar 路径 |
| `--watch` | `false` | 提交成功后轮询状态直到终止态 |
| `--watch-interval=<时长>` | `5s` | `--watch` 的轮询间隔 |
| `--no-log` | `false` | 不写 `.submit.log`（成功与失败都不写） |

执行顺序：解析 → 选后端 → 渲染 → 写 `.submit` → 提交 → 写 `.info.yaml` → 打印作业号 →
写 `.submit.log` →（可选）进入 watch。因此**提交失败时 `.submit` 已经存在**，
`.submit.log` 也会记录失败原因；`.submit.log` 的路径恒为 `<脚本>.submit.log`，
不受 `--output-script` 影响。

```bash
$ orvix submit myjob.sh
12345678
```

SLURM 已接收作业但无法确认集群时，普通提交仍写出作业号和 info，发出警告并退出 0。
若同时指定 `--watch`，监视可能失败。此时提交成功的记录仍然有效，请先核对已有作业。

(slurm-cluster-check)=
## SLURM 集群校验

对带 [`cluster` 字段](file-formats.md#slurm-info-cluster) 的 SLURM 作业，orvix 在按作业号
执行命令前核对当前集群。校验未通过时不会执行 `squeue`、`sacct` 或 `scancel`。

| 条件 | `status` | `watch` 和 `submit --watch` 的监视阶段 | `kill`，包括 `-s` |
|---|---|---|---|
| 集群一致 | 正常查询 | 正常轮询 | 正常取消 |
| 集群名不同 | stderr 警告，输出 `UNKNOWN` 或空状态 JSON，退出 0 | 退出 1，不进入轮询 | 拒绝取消，退出 1 |
| 提交集群为空、探测失败或目标有歧义 | stderr 报错，stdout 为空，退出 1 | 退出 1，不进入轮询 | 拒绝取消，退出 1 |
| 旧文件缺少该字段 | 按作业号查询 | 按作业号轮询 | 警告后按作业号取消 |

orvix 不会自动切换集群。环境要求见 [集群选择](configuration.md#slurm-cluster-env)。
Donau 和 local 的命令不依赖 SLURM。

(orvix-status)=
## orvix status

```bash
orvix status [--format text|json|tsv] <info.yaml>
```

查询一次作业状态。输入是 `submit` 生成的 `.info.yaml`，orvix 从中读取后端名与作业号。

| 选项 | 默认 | 说明 |
|---|---|---|
| `--format=text\|json\|tsv` | `text` | `text` 打印原始状态，空状态显示 `UNKNOWN`。`json` 输出机器可读对象，`tsv` 输出一行制表符分隔的字段 |

`--format json` 的字段：

| 字段 | 说明 |
|---|---|
| `job_id` | 作业号 |
| `scheduler` | 后端名 |
| `state` | 归一化状态，见 [调度器映射](scheduler-mapping.md) |
| `raw_state` | 调度器原始状态字符串，未取得状态时保留空字符串 |
| `terminal` | 是否为终止状态 |
| `started` | 本次提交是否曾启动执行，跨同一次提交的重排记录。布尔值或 `null` |

```bash
$ orvix status --format json myjob.sh.info.yaml
{"job_id":"12345","scheduler":"slurm","state":"COMPLETED","raw_state":"COMPLETED","terminal":true,"started":true}
```

SLURM 回退到 `sacct` 后，如果命令成功但没有状态，文本和 JSON 分别如下。

```bash
$ orvix status myjob.sh.info.yaml
UNKNOWN
$ orvix status --format json myjob.sh.info.yaml
{"job_id":"12345","scheduler":"slurm","state":"UNKNOWN","raw_state":"","terminal":false,"started":null}
```

成功返回状态（包括 `UNKNOWN`）时退出码为 0。**退出码不能说明作业是否成功。**
info 文件缺失、缺 `job_id`、后端未知、`--format` 非法或状态查询失败时退出码为 1，
错误写入 stderr。使用 `--debug` 不改变 stdout 的格式。

**区分排队取消与运行后取消**　两种作业的 `state` 都可能是 `CANCELLED`。
只有 `terminal == true`、`state == "CANCELLED"` 且 `started == false` 才表示确认从未启动的取消。
旧版本缺少 `started` 时应与 `null` 一样按未知处理。不要对缺失值使用默认值 `false`。

Slurm 的 JSON 和 TSV 查询按需读取调度器的控制器信息和记账。正在运行或有可关联的 batch 执行记录时为
`true`。只有核实首次排队，或离队后两次一致的取消记账显示未分配节点、耗时零、无作业步和重排时，
才返回 `false`。时间戳相同的作业也可能启动过。重排后已执行过的作业再次排队仍可返回 `true`。
Donau 根据作业级详情核对本次提交、启动和终止历史。等待期间直接取消的单任务作业，
确认从未分配或执行时为 `false`。调度已下发但无法确认是否启动时为 `null`。
原始状态 `FAILED` 在明确用户取消或超时时分别归一化为 `CANCELLED` 或 `TIMEOUT`。
详见[调度器映射](scheduler-mapping.md#donau)。

无法核实的提交、冲突记录、补充查询失败和 local 的 `started` 均为 `null`。
补充查询失败不改变主查询的退出码。Orvix 不保存运行历史，也不回写提交记录。

**Bash 读取 TSV**　`--format tsv` 固定输出一行，无表头，依次为 `job_id`、`scheduler`、
`state`、`terminal`、`started`。末列取值为 `true`、`false` 或字面量 `null`。
需要含调度器原文的 `raw_state` 时使用 JSON。

```bash
row=$(orvix status --format tsv myjob.sh.info.yaml) || exit 1
IFS=$'\t' read -r job_id scheduler state terminal started <<< "$row"
```

## orvix watch

```bash
orvix watch [flags] <info.yaml>
```

持续轮询，每次打印一行 `[RFC3339 时间戳] <归一化状态>`，直到作业到达终止态或状态查询失败。

| 选项 | 默认 | 说明 |
|---|---|---|
| `-i, --interval=<时长>` | `5s` | 轮询间隔 |

```bash
$ orvix watch myjob.sh.info.yaml
[2026-05-22T10:00:00Z] PENDING
[2026-05-22T10:00:05Z] RUNNING
[2026-05-22T10:02:00Z] COMPLETED
```

到达任何终止态（包括 `FAILED`、`CANCELLED`、`TIMEOUT`）都返回 0。
若[集群校验](#slurm-cluster-check)失败，监视开始前就会报错。轮询期间查询失败会打印
`[时间戳] ERROR: ...` 并非零退出。正常轮询中的 `UNKNOWN` 会继续等待下一次查询。
`submit --watch` 的监视阶段遵循同样的规则。

因此**不要用 `orvix watch` / `orvix submit --watch` 的退出码判断作业成败**；
在脚本或 CI 中请在 watch 结束后再读 `orvix status --format json` 的 `state` 字段：

```bash
orvix watch myjob.sh.info.yaml
state=$(orvix status --format json myjob.sh.info.yaml | python3 -c 'import json,sys; print(json.load(sys.stdin)["state"])')
if [ "$state" != "COMPLETED" ]; then
    echo "job finished with state=$state" >&2
    exit 1
fi
```

注意 `local` 后端只能区分运行中与已结束，作业失败同样归一化为 `COMPLETED`，
不能用于判断脚本是否成功。

## orvix kill

```bash
orvix kill [flags] <info.yaml>
```

终止作业。SLURM 先执行[集群校验](#slurm-cluster-check)，通过后沿用对已结束作业的幂等处理。

| 选项 | 默认 | 说明 |
|---|---|---|
| `-s, --signal=<信号>` | 空 | 显式指定信号：名称（`TERM`/`KILL`/`SIGUSR1`，大小写不敏感、可省 `SIG` 前缀）或数字 1–64 |

默认行为按后端区分：

| 后端 | 默认终止方式 | `-s` 支持 |
|---|---|---|
| `slurm` | 分阶段优雅终止：`scancel --full --signal=TERM` → 等待宽限期 → 兜底 `scancel`；PENDING/CONFIGURING 作业直接 `scancel` | 单次 `scancel --full --signal=<数字>` |
| `donau` | `djob -T <作业号>` | **不支持**，指定即报错 |
| `local` | 向整个进程组发 SIGTERM；无进程组时回退单进程 | 支持 |

宽限期默认 30 秒，可用 `ORVIX_SLURM_KILL_GRACE` 调整，见 [环境变量与默认值](configuration.md)。

## orvix version

```bash
orvix version
```

打印版本。发布构建为 Git 标签（如 `v1.2.3`，由 GoReleaser 在链接期注入）；
`go install` 安装的二进制为模块版本；本地开发构建为模块伪版本或 VCS 短哈希
（12 位，工作区有改动时加 `+dirty`）；均无信息时为 `dev`。

## 相关页面

- [调度器映射](scheduler-mapping.md) — 原始状态与归一化状态的对照
- [文件格式](file-formats.md) — 各命令生成文件的完整格式
- [环境变量与默认值](configuration.md) — 环境变量与全部默认值汇总

核对：`cmd/*.go`、`main.go`、`internal/submit/`、`internal/watch/watch.go`。
