# 调度器映射

本页是三个后端的**指令输出格式**与**状态映射**的权威定义。
各键的语义见 [指令参考](directives.md)。

`scheduler` 键只用于选择后端，自身不翻译成任何调度器指令行。

| 后端 | 提交命令 | 状态查询 | 终止命令 |
|---|---|---|---|
| `slurm` | `sbatch --parsable <脚本>` | `squeue -j <id> -h -o %T`，失败或为空回退 `sacct -j <id> -n -X -o State` | `scancel`（分阶段，见下） |
| `donau` | `dsub -s <脚本>` | `djob <id>`，读取该作业的 `JOB_STATE` 或 `STATE` 列 | `djob -T <id>` |
| `local` | 直接启动子进程，作业号为 PID | 对 PID 发信号 0 探测 | 向进程组发信号 |

## SLURM

翻译结果为 `#SBATCH` 行，按固定的内部顺序输出（**与脚本中指令的书写顺序无关**），
未设置的键不产生任何行。

| orvix 指令 | 输出 | 值处理 |
|---|---|---|
| `job-name` | `#SBATCH --job-name=<值>` | 含空白自动加双引号 |
| `output` | `#SBATCH --output=<值>` | 含空白加双引号 |
| `error` | `#SBATCH --error=<值>` | 含空白加双引号 |
| `nodes` | `#SBATCH --nodes=<值>` | 原样 |
| `ntasks` | `#SBATCH --ntasks=<值>` | 原样 |
| `ntasks-per-node` | `#SBATCH --ntasks-per-node=<值>` | 原样 |
| `cpus-per-task` | `#SBATCH --cpus-per-task=<值>` | 原样 |
| `time` | `#SBATCH --time=<值>` | 原样 |
| `queue` | `#SBATCH --partition=<值>` | 含空白加双引号 |
| `account` | `#SBATCH --account=<值>` | 含空白加双引号 |
| `project` | `#SBATCH --wckey=<值>` | 含空白加双引号 |
| `application` | `#SBATCH --comment=<值>` | 含空白加双引号 |
| `exclusive` | `#SBATCH --exclusive` 或 `--exclusive=<值>` | 裸键 / 带值 |
| `nodelist` | `#SBATCH --nodelist=<值>` | 含空白加双引号 |
| `memory` | `#SBATCH --mem=<值>` | 原样 |
| `dependency` | `#SBATCH --dependency=<值>` | 原样 |
| `requeue=false` | `#SBATCH --no-requeue` | 仅显式 `false`（大小写不敏感）时生成；`true` 或未设置时不生成 |
| `job-type` | 无对应指令 | 忽略 |

`#ORVIX memory=` 会在解析时省略。`#ORVIX memory=0` 会生成 `#SBATCH --mem=0`。

(slurm-submission-cluster)=
### 提交集群

`sbatch --parsable` 返回 `<jobid>;<cluster>` 时，orvix 分开保存作业号和实际集群名。
普通 `submit` 的 stdout 和提交日志的成功输出仍只有作业号。

若只返回作业号，orvix 先检查[集群选择环境变量](configuration.md#slurm-cluster-env)
和脚本开头生效的 `#SBATCH -M` / `--clusters` 指令。显式选过集群时，登录节点的配置
无法证明作业实际提交到哪里。其余情况下，orvix 从 `scontrol show config` 中读取唯一、
非空的 `ClusterName`。归属无法确认时写入 [空集群字段](file-formats.md#slurm-info-cluster)
并向 stderr 发出警告。已提交的作业不会因此重新提交。

后续操作先执行 [集群校验](cli.md#slurm-cluster-check)。`generate`、`submit --dry-run`、
失败的 `sbatch`、Donau 和 local 均不触发集群探测。

### 默认 kill 的分阶段过程

1. 若作业为 PENDING / CONFIGURING，直接 `scancel <作业号>`（控制器可能对排队作业拒绝信号阶段）。
2. 否则 `scancel --full --signal=TERM <作业号>`：`--full` 把 TERM 同时送达 batch 脚本及其子进程，
   使脚本的信号 trap（例如 ecFlow `head.h` 的 `ecflow_client --abort`）有机会执行；
   裸 `scancel` 只信号 batch shell，脚本前台等待子进程时 trap 会被推迟。
3. 每秒轮询一次状态，直到终止态或超过宽限期（默认 30 秒，`ORVIX_SLURM_KILL_GRACE` 可改，0 表示立即升级）。
4. 仍未结束则兜底 `scancel <作业号>`（控制器取消路径，作业标记为 CANCELLED）。

信号阶段失败而作业仍存活时立即升级为普通 `scancel`；状态查询已查不到作业时视为终止成功。
显式 `orvix kill -s <信号>` 保持单次发送语义，同样附加 `--full`。

(donau)=
## Donau

翻译结果为 `#DSUB` 行。组合参数只包含有效字段，两部分均缺失时省略整行。

| orvix 指令 | 输出 | 值处理 |
|---|---|---|
| `job-name` | `#DSUB -n <值>` | 原样 |
| `output` | `#DSUB -oo <值>` | 作业号占位符 `%j` 转为 `%J` |
| `error` | `#DSUB -eo <值>` | 同 `output` |
| `nodes` | `#DSUB -nn <值>` | 原样 |
| `ntasks-per-node` | `#DSUB -tpn <值>` | 原样 |
| `queue` | `#DSUB -q <值>` | 原样 |
| `account` | `#DSUB -A <值>` | 原样 |
| `nodelist` | `#DSUB -pn '<值>'` | 单引号包裹 |
| `job-type` | `#DSUB --job_type <值>` | 原样 |
| `time` | `#DSUB -T <秒>` | 纯整数视为秒；`MM:SS`、`HH:MM:SS` 转秒；其他形式（如 `8h`）原样传递 |
| `cpus-per-task` + `memory` | `#DSUB -R "cpu=<X>;mem=<Y>"` | 两者合并为一行，分号连接；只设置其一时只含对应部分 |
| `project` + `application` | `#DSUB -d "<项目>:<应用>"` | 两者合并为一行；只设置其一时 `-d "<其一>"` |
| `exclusive` | `#DSUB --exclusive` 或 `--exclusive <值>` | 裸键 / 带值 |
| `ntasks` / `dependency` / `requeue` | 无对应指令 | 忽略 |

在 `output` 和 `error` 的路径中，orvix 从左向右识别占位符。每对 `%%` 原样复制，单独的 `%j` 写成 `%J`。
例如 `%j%j` 生成 `%J%J`，`%%j` 和 `%04j` 原样传给 Donau。其他格式由 Donau 解释，实际作业号由调度器填入。

`dsub` 的输出为表格，作业号取 `JOBID` 表头下一行的首字段；解析不到时回退为
"首字段是纯数字的行"。`orvix kill -s` 在 Donau 上直接报错，不支持自定义信号。

查询状态时按作业号匹配汇总表中的行。表中的 `SUCCEEDED` 对应 `COMPLETED` 终态。
汇总查询失败或缺少匹配的状态时，兼容旧客户端的 `djob -L <id>.0` 中独立的 `STATE` 字段。
`TASK_STATE`、`EXIT_CODE` 和 `TRACE_MESSAGE` 描述单个任务及其重试过程，不能单独判定整个作业已结束。

JSON 和 TSV 通过一次 `djob -L <id>` 同时核对作业结束原因和启动记录。`watch` 只在
汇总状态为 `FAILED` 时补查原因。最后一条作业事件必须是同一作业转入 `FAILED` 的
`[JOB_FINISH]`。结束原因为 `job terminated by user` 时返回 `CANCELLED`，为
`job time out` 时返回 `TIMEOUT`。其他原因、单独的终止请求、后续重试或无法确认的结果
保留 `FAILED`。JSON 的 `raw_state` 和默认文本仍显示原始值。作业详情查不到时，
可从 `djob -L <id>.0` 的作业级结束事件兼容读取原因，启动历史仍为 `null`。

## local

不经过调度器，直接执行翻译后的脚本，因此**不产生任何调度器指令行**。

| orvix 指令 | 行为 |
|---|---|
| `output` | 启动子进程时把 stdout 重定向到该路径（创建并截断） |
| `error` | stderr 重定向到该路径；未设置或与 `output` 相同时并入 `output`（与 SLURM 语义一致） |
| 两者都未设置 | 继承父进程标准流 |
| 其余资源键 | 忽略 |

作业号为子进程 PID，子进程被放入独立进程组（pgid == pid）。
状态只能区分 `RUNNING` 与 `FINISHED`（信号 0 探测），**无法获知退出码**：
脚本以非零码结束同样归一化为 `COMPLETED`。
默认 kill 向整个进程组发 SIGTERM，对引入进程组机制之前提交的旧作业回退到单 PID。

## 状态映射

归一化状态共七种，其中 **COMPLETED、FAILED、CANCELLED、TIMEOUT 为终止态**；
`UNKNOWN` 不是终止态（持续 UNKNOWN 时 `watch` 不会结束）。

| 归一化状态 | SLURM 原始状态 | Donau 原始状态 | local |
|---|---|---|---|
| `PENDING` | PENDING、CONFIGURING | PENDING、WAITING、QUEUED、CONFIGURING | — |
| `RUNNING` | RUNNING | RUNNING | RUNNING |
| `COMPLETED` | COMPLETED | SUCCEEDED、COMPLETED、DONE、FINISHED | FINISHED |
| `FAILED` | FAILED、NODE_FAIL、BOOT_FAIL、DEADLINE、PREEMPTED、OUT_OF_MEMORY、OOM | FAILED、FAILURE、ABORTED、BOOT_FAIL、NODE_FAIL、DEADLINE、PREEMPTED、OUT_OF_MEMORY、OOM | — |
| `CANCELLED` | CANCELLED | CANCELLED、CANCELED，或 FAILED 且该作业的结束原因明确为用户终止 | — |
| `TIMEOUT` | TIMEOUT | TIMEOUT，或 FAILED 且作业结束原因为 job time out | — |
| `UNKNOWN` | 其他 | 其他 | 其他 |

归一化前的预处理两后端不同：

- **SLURM**：大写化并去首尾空白，取空白前的首个词，再去掉词尾的 `+` / `~` 后缀——因此
  sacct 的 `CANCELLED by 30255` 与 SLURM 20.11 的 `CANCELLED+` 都归一化为 `CANCELLED`。
- **Donau**：仅大写化，不做去空白与取首词。

SLURM 的 `squeue` 失败或返回空白时会改查 `sacct`。若 `sacct` 成功但没有记录，
原始状态为空串，归一化为 `UNKNOWN`。若 `sacct` 执行失败，orvix 返回查询错误。

`orvix status` 原样显示非空状态（包括无法识别的状态和 `CANCELLED+` 等带后缀的状态），
空状态显示 `UNKNOWN`。`orvix status --format json` 同时给出 `state` 和 `raw_state`，
可区分“调度器未返回状态”和“返回了无法识别的状态”。`orvix watch` 输出归一化状态。

JSON 和 TSV 的 [started 字段](cli.md#orvix-status)独立表达同一次提交的启动历史。
Slurm 按需调用 `scontrol show job` 区分首次排队与重排，并使用 `sacct -D` 保留多次分配与
batch 步记录。通过集群、用户、工作目录和首次提交时间关联记账，允许 Slurm 秒级时间相对于
提交记录提前最多 2 秒或滞后最多 30 秒。疑似未启动的取消需间隔半秒复核记账并确认已离队。
相应补充查询的总时限为 5 秒。

Donau 使用作业号、属主、提交目录、生成脚本路径和作业创建时间核实提交身份。
创建时间按提交时区解析，时间容差与 Slurm 相同。首次提交事件、重试次数和作业状态必须一致。

- 有执行节点、有效启动时间和同一时刻进入 RUNNING 的 `JOB_EXECUTION` 时返回 `true`。
- 若 COSCHED 作业仍在初始 WAITING 或 PENDING，未发生调度且没有启动时间、执行节点、
  成功或失败任务，则可返回 `false`。此时作业仍可随时启动。
- 只有从初始等待状态直接因用户取消结束、终态时间一致、未分配节点、没有启动记录、
  仅一个失败任务且没有其他任务时，才确认取消的作业从未运行。中间仅接受本用户的取消请求。
- SC5 预约启动的作业取消后，可能出现节点列表为空、`EXEC_NODE_CNT` 先为 1 后为 0 的情况。
  仅在上述单任务取消的其余条件均满足且计数为 1 时，再查 `djob -L <id>.0`。
  任务身份、创建和结束时间、未重试的失败状态和作业轨迹必须一致，任务的启动时间、
  执行节点和 PID 必须都为空。任一条件不满足时返回 `null`。
- 多个失败任务、调度下发、重试、历史冲突或无法核实的旧提交均不能证明未启动。
  补充查询共用 5 秒预算。local 始终返回 `null`。

## 相关页面

- [指令参考](directives.md) — 19 个指令键的语义与后端支持矩阵
- [命令参考](cli.md) — 各命令的选项、输出与退出码
- [环境变量与默认值](configuration.md) — `ORVIX_SLURM_KILL_GRACE` 等

核对：`internal/scheduler/{slurm,donau,donau_status,local,state}.go`；
可用 `orvix generate --scheduler <后端> <脚本>` 实测指令输出。
