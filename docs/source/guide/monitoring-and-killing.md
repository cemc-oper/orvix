# 监视与终止作业

本页讲作业提交之后怎么跟踪状态、怎么安全地终止，以及各后端的行为差异。
状态字符串的完整对照见 [调度器映射](../reference/scheduler-mapping.md)。

## 查询状态

```bash
orvix status myjob.sh.info.yaml                  # 原始状态，空值显示 UNKNOWN
orvix status --format json myjob.sh.info.yaml    # 原始 + 归一化状态
orvix status --format tsv myjob.sh.info.yaml     # Bash 可直接读取五列，无需 JSON 解析器
```

**看到 `UNKNOWN` 时，先保留作业号并排查查询环境。** 这时无法确定作业是否仍在运行，
直接重新提交可能产生重复作业。用 `orvix status --debug myjob.sh.info.yaml` 查看
提交和查询两侧的主机、用户及调度器返回的信息。

旧脚本若通过空行或 `[ -z "$state" ]` 判断状态缺失，应改为检查 `UNKNOWN`，
并单独处理命令执行失败。自动化调用建议使用 [JSON 输出](../reference/cli.md#orvix-status)，
允许 `raw_state` 为空，结合 `state` 和 `terminal` 判断能否结束监视。

两次取消都可能显示 `CANCELLED`，但启动历史不同。JSON 或 TSV 中的 `started` 为 `true` 时，
本次提交曾经运行过，包括此前运行后又被重排的情况。只有明确返回 `false` 才能确认从未启动。
出现 `null` 时证据不足，应保留记录稍后复核。不要根据时长为零推断作业从未执行。

- SLURM 先查 `squeue`，查不到或报错时再查 `sacct`，以便取得已离开队列的作业状态。
- Donau 的普通失败、用户取消和墙钟超时都可能显示为 `FAILED`。使用结构化状态查看
  作业结束原因对应的 `FAILED`、`CANCELLED` 或 `TIMEOUT`。只有 `CANCELLED`、
  `terminal=true`、`started=false` 同时成立时才能确认作业在启动前已取消。
- **local 只有两种状态**：`RUNNING` 与 `FINISHED`，归一化后分别是 `RUNNING` 与
  `COMPLETED`，无法反映脚本是否成功。
- 状态字符串里的限定后缀（如 sacct 的 `CANCELLED by 30255`、SLURM 20.11 的 `CANCELLED+`）
  在 SLURM 归一化时只取状态名本身。

## 在不同登录节点管理 SLURM 作业

登录节点可以不同，但它们需要连接到同一集群。即使用户名、队列和作业号相同，
两个集群也可能分别有一个这样的作业。先在准备操作的环境中检查提交记录和当前配置。

```bash
grep -E '^(cluster|job_id|hostname|user):' myjob.sh.info.yaml
env -u SLURM_CLUSTERS scontrol show config | grep '^ClusterName'
orvix status --debug myjob.sh.info.yaml
```

若作业属于 `cmb`，当前连接到 `cma`，请回到连接 `cmb` 的节点操作。
程序会在轮询或发信号之前停止，详见 [SLURM 集群校验](../reference/cli.md#slurm-cluster-check)。
若文件缺少集群字段，**旧版作业没有跨集群保护**，请先独立确认目标再执行 `kill`。
有字段但值为空时按[集群归属排查步骤](troubleshooting.md#slurm-cluster-recovery)处理。

## 持续监视

```bash
orvix watch myjob.sh.info.yaml            # 默认每 5 秒一轮
orvix watch -i 2s myjob.sh.info.yaml      # 自定义轮询间隔
```

每轮打印一行带时间戳的**归一化状态**，到达终止态（COMPLETED / FAILED / CANCELLED /
TIMEOUT）即退出。

两个边界情况：

- `UNKNOWN` **不是**终止态，状态一直无法识别时 watch 会一直跑；需要限时就用
  `timeout 30m orvix watch ...`。
- 状态查询本身失败时打印 `[时间戳] ERROR: ...` 并以非零码退出；
  而作业失败/取消/超时到达终止态时退出码是 **0**。判断成败请读 `status --format json`，
  示例见 [提交与运行作业](running-jobs.md)。

## 终止作业

```bash
orvix kill myjob.sh.info.yaml              # 后端默认行为
orvix kill -s KILL myjob.sh.info.yaml      # 显式指定信号（Donau 不支持）
```

| 后端 | 默认行为 | 适用建议 |
|---|---|---|
| `slurm` | 分阶段优雅终止：先 TERM 到整个作业，等待宽限期，再兜底 `scancel` | 默认即可，让脚本的清理/trap 有机会执行 |
| `donau` | `djob -T <作业号>` | 无信号可选，指定 `-s` 会报错 |
| `local` | 向整个进程组发 SIGTERM | 默认即可；需要强杀用 `-s KILL` |

SLURM 上，在集群校验通过并确认作业身份后，对已结束作业重复执行 `kill` 视为成功。
集群校验无法识别同一集群中已被复用的作业号，清理历史文件前应核对提交时间和作业所有者。

### 让脚本有机会清理

SLURM 的默认 kill 用 `scancel --full --signal=TERM`，TERM 会同时送达 batch 脚本及其子进程，
所以脚本里的 trap 能正常执行（裸 `scancel` 只信号 batch shell，脚本前台等待子进程时
trap 会被推迟到来不及执行）：

```bash
#!/bin/bash
#ORVIX scheduler=slurm
#ORVIX queue=normal

trap 'echo "caught TERM, cleaning up"; rm -f "$TMPDIR/lock"; exit 143' TERM

echo "running"
sleep 3600
```

宽限期默认 30 秒，清理逻辑较慢时可以延长：

```bash
ORVIX_SLURM_KILL_GRACE=120 orvix kill myjob.sh.info.yaml
```

PENDING / CONFIGURING 的作业直接走 `scancel`（尚未运行，无需优雅终止）；
信号阶段失败而作业仍存活时也会立即升级为 `scancel`。完整过程见
[调度器映射](../reference/scheduler-mapping.md)。

### 与 ecFlow 的配合

ecFlow 任务被杀时正是靠这条链路：`ECF_KILL_CMD` 调用 `orvix kill`，
SLURM 的 TERM 触发 `head.h` 里的 trap，上报 `ecflow_client --abort`。
配置方法见 [与 ecFlow 集成](ecflow.md)。

## 终止之后检查什么

```bash
# 看 orvix 侧状态
orvix status --format json myjob.sh.info.yaml

# 集群侧复核（确认没有孤儿作业），把 <作业号> 换成实际值
squeue -j <作业号>
sacct -j <作业号> --format=JobID,JobName,State
```

如果 `.info.yaml` 已经丢失，orvix 无法定位作业。请在已确认的提交集群核对作业身份，
见 [故障排查](troubleshooting.md)。

## 相关页面

- [命令参考](../reference/cli.md) — status / watch / kill 的选项与退出码
- [环境变量与默认值](../reference/configuration.md)
- [故障排查](troubleshooting.md)
