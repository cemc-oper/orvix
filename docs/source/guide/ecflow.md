# 与 ecFlow 集成

ecFlow 负责任务编排与状态跟踪，orvix 负责把作业脚本里的 `#ORVIX` 指令翻译成调度器指令
并提交/终止作业。两者通过 `ECF_JOB_CMD` 与 `ECF_KILL_CMD` 两个变量对接。

> **HPC-only**：完整集成需要 ecFlow server 与真实调度器。没有集群时，仍可用
> `orvix generate` 对 ecFlow 生成的作业脚本做静态检查。

## 集成原理

```
ecflow_server
  │  ECF_JOB_CMD  = %ORVIX_BIN% submit --scheduler %ORVIX_SCHEDULER% %ECF_JOB%
  │  ECF_KILL_CMD = %ORVIX_BIN% kill %ECF_JOB%.info.yaml
  ▼
orvix submit 读取 %ECF_JOB%（head/tail 已展开、变量已替换的作业脚本）
  解析 #ORVIX 指令 → 生成 %ECF_JOB%.submit → sbatch/dsub 提交
  → 生成 %ECF_JOB%.info.yaml（作业元数据 sidecar）
  ▼
作业在计算节点运行：head.h 的 ecflow_client --init 置为 active，
  tail.h 的 --complete（或 ERR、TERM trap 的 --abort）回报最终状态
  ▼
kill 时：orvix kill 读取 .info.yaml 中的 scheduler、job_id 和可选的 cluster，
  校验通过后向对应调度器发取消（scancel / djob -T）
```

**sidecar 是 kill 链路的关键**：ecFlow 只知道任务路径（如 `/suite/family/task`），
不知道调度器作业号。submit 时 orvix 把 `scheduler`、`job_id` 等写进
`%ECF_JOB%.info.yaml`，`ECF_KILL_CMD` 据此找到并终止正确的作业。
sidecar 缺失（submit 失败、被清理）时 kill 无从下手——这是 kill 链路排查的第一检查点。

## suite 中的配置

```bash
edit ORVIX_BIN       'orvix'      # server 进程 PATH 找不到时改成绝对路径
edit ORVIX_SCHEDULER 'slurm'      # 或 donau

edit ECF_JOB_CMD  '%ORVIX_BIN% submit --scheduler %ORVIX_SCHEDULER% %ECF_JOB%'
edit ECF_KILL_CMD '%ORVIX_BIN% kill %ECF_JOB%.info.yaml'
```

部署要点：

- `ORVIX_BIN` 必须对 **ecflow_server 进程**可用；不确定时写绝对路径。
- SLURM 提交和取消命令的运行环境都需要能执行 `scontrol show config`。
  检查 server 实际使用的 `PATH`、`SLURM_CONF` 和[集群选择变量](../reference/configuration.md#slurm-cluster-env)。
  切换 server 节点时，先确认新节点连接到在途作业的提交集群，再恢复取消操作。
- 同步更新提交端和管理端的 orvix。旧版管理端会忽略新增的集群字段。
  已有的旧文件缺少该字段，升级程序后仍需人工确认所属集群。
- `ECF_HOME` 目录要提前创建，server 不会自动创建。
  若预处理时报找不到 `head.h`，且错误路径仍包含 `%SUITE_DIR%`，
  将 `ECF_INCLUDE`、`ECF_FILES` 和 `ECF_HOME` 分别设为实际目录的绝对路径。
- 作业脚本（`.ecf`）里的 `#ORVIX` 指令同样遵守解析规则：写在开头注释区，
  用 `queue=` 而不是已废弃的 `partition=`。
- 部署支持 JobSpec 2 的 orvix 后，可在模板中使用 `#ORVIX memory=%MEMORY:%`。
  ecFlow 未找到变量时生成 `memory=`，orvix 将其忽略。设置 `MEMORY=0` 会保留零值。
  旧版 Slurm 后端会输出空的 `--mem=`，需先升级提交端。平台必填项仍需提供有效值。

## 作业头尾（head.h / tail.h）的要求

orvix 不管 ecFlow 的状态上报，头尾文件仍按 ecFlow 惯例编写。与 kill 链路相关的两点：

1. `--init` 时把调度器作业号作为 `ECF_RID` 上报，便于在 ecFlow 与调度器之间对账：

   ```bash
   export ECF_RID="${SLURM_JOB_ID:-$$}"
   ecflow_client --init="$ECF_RID"
   ```

2. 在 `--init` 成功后分别处理 `ERR` 和 `TERM`。SLURM 对运行中作业先执行
   `scancel --full --signal=TERM`，默认留出 30 秒宽限期。只处理 `ERR` 时，
   作业可能在收到信号后直接退出，ecFlow 仍停在 `active`。

   ```bash
   set -eEuo pipefail
   report_abort() {
       local code=$1 reason=$2
       trap - ERR TERM
       ecflow_client --abort="$reason rc=$code" || echo "ecFlow abort failed" >&2
       exit "$code"
   }
   trap 'report_abort "$?" "task failed"' ERR
   trap 'report_abort 143 "received TERM"' TERM
   ```

   已有清理函数的脚本应把上报逻辑合并到现有处理函数中，避免覆盖原有 trap。
   `tail.h` 在正常结束时调用 `ecflow_client --complete`。

清理逻辑特别长的任务，可在 suite 的 kill 命令中调大宽限期，例如
`ORVIX_SLURM_KILL_GRACE=120 %ORVIX_BIN% kill %ECF_JOB%.info.yaml`。

## 运行后检查什么

任务运行后，`%ECF_HOME%` 下应能看到：

```
task.job1             ecFlow 生成的作业脚本（head/tail 已展开）
task.job1.submit      orvix 翻译后的脚本：含 #SBATCH/#DSUB 行、无 #ORVIX 行
task.job1.info.yaml   作业元数据 sidecar
task.1                作业输出示例，实际文件名以 ECF_JOBOUT 为准
```

## 集成排错

| 现象 | 检查点 |
|---|---|
| 任务 submitted 后不动 | `ORVIX_BIN` 是否在 server 进程 PATH 中；`%ECF_JOB%.submit` 是否生成 |
| 作业被调度器拒绝 | 队列名是否合法；`.submit.log` 中的错误；是否有空旗标 |
| `--kill` 后调度器作业仍在 | 核对 `.info.yaml` 的作业号及集群。若 stderr 包含 `refusing to cancel`，校验已阻止取消，在原集群复核作业 |
| `--kill` 后作业已退出，ecFlow 仍为 `active` | 核对 TERM trap 是否上报了 `--abort`。信号终止的作业在 `sacct` 中可能显示为 `FAILED`，应同时检查队列和 ecFlow 状态 |
| 任务一直 active 不变 complete | `tail.h` 是否被包含；作业输出里是否有 `ecflow_client` 报错 |

更多通用症状见 [故障排查](troubleshooting.md)。

## 可运行示例

工作区的 `runtime/orvix-devel/repo/orvix-hpc-test/examples/ecflow/` 提供一个最小套件
（`suite.def` + `include/head.h` / `tail.h` + 两个任务：串行任务与供手动 kill 的长任务），
其 `docs/ecflow.md` 给出部署步骤与手动验证 runbook，包括 kill 链路的逐步检查方法。

## 相关页面

- [监视与终止作业](monitoring-and-killing.md) — SLURM 分阶段 kill 与 trap 的关系
- [被工作流生成器使用](workflow-generators.md) — takflow 等生成器如何产出 `#ORVIX` 指令
- [文件格式](../reference/file-formats.md)
