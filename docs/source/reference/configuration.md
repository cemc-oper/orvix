# 环境变量与默认值

## 环境变量

orvix 自身提供一个用于调整 SLURM 取消行为的环境变量。

| 变量 | 作用域 | 说明 |
|---|---|---|
| `ORVIX_SLURM_KILL_GRACE` | `orvix kill`（SLURM 后端，未指定 `-s` 时） | TERM 信号阶段之后的等待宽限期，单位**秒**，默认 30；`0` 表示不等待、立即升级为普通 `scancel`；非法值被忽略并回退到默认值（`--debug` 有日志） |

```bash
ORVIX_SLURM_KILL_GRACE=60 orvix kill myjob.sh.info.yaml
```

分阶段终止的完整过程见 [调度器映射](scheduler-mapping.md)。

> ecFlow 集成中常见的 `%ORVIX_BIN%`、`%ORVIX_SCHEDULER%` 等是 **ecFlow suite 变量**，
> 由 suite 定义提供，不是 orvix 读取的环境变量。

(slurm-cluster-env)=
## SLURM 集群选择

以下是 SLURM 客户端的环境变量。orvix 在记录或校验集群时检查它们的非空值。

| 变量 | 影响 |
|---|---|
| `SBATCH_CLUSTERS` | 表示提交时显式选过集群。若回执只有作业号，orvix 不能依据本地配置推断提交集群 |
| `SLURM_CLUSTERS` | 提交时同上。校验时只接受与本地集群一致的单个目标，拒绝多目标和 `all` |
| `SQUEUE_FEDERATION`、`SQUEUE_SIBLING`、`SACCT_FEDERATION` | 查询范围可能涉及多个集群。带集群字段的作业无法通过单集群校验 |

探测本地集群时，orvix 只从 `scontrol show config` 子进程的环境中移除 `SLURM_CLUSTERS`，
保留 `SLURM_CONF` 等现场配置。各次命令分别探测，同一次命令最多探测一次。
警告和退出码见 [SLURM 集群校验](cli.md#slurm-cluster-check)。

## 默认值汇总

| 项 | 默认值 | 修改方式 |
|---|---|---|
| 调度器后端 | `local` | 脚本 `scheduler=` 或命令行 `--scheduler` |
| `submit --watch-interval` / `watch --interval` | `5s` | 对应命令选项 |
| `status --format` | `text` | `--format json` |
| `submit` 的提交日志 | 开启（成功/失败都写） | `--no-log` 关闭 |
| 生成脚本路径 | `<脚本>.submit` | `--output-script` |
| 元数据 sidecar 路径 | `<脚本>.info.yaml` | `--output-info` |
| 提交日志路径 | `<脚本>.submit.log` | 固定，不可配置 |
| 生成脚本权限 | 0755 | 固定 |
| `.info.yaml` / `.submit.log` 权限 | 0644 | 固定 |
| `requeue` | `true`（保持调度器默认行为） | `#ORVIX requeue=false` |
| SLURM 默认 kill 宽限期 | 30 秒 | `ORVIX_SLURM_KILL_GRACE` |
| SLURM 集群探测超时 | 3 秒 | 固定，仅针对 `scontrol show config` |
| SLURM kill 期间的状态轮询步长 | 1 秒 | 固定 |
| 指令解析 / 脚本改写的单行长度上限 | 1 MiB | 固定 |

## 相关页面

- [命令参考](cli.md) — 各命令选项的完整列表
- [指令参考](directives.md) — 指令键的类型与默认值
- [调度器映射](scheduler-mapping.md) — 后端行为差异

核对：`internal/scheduler/slurm.go`、`internal/scheduler/slurm_cluster.go`、`internal/directive/parser.go`、`cmd/*.go`、`internal/submit/`。
