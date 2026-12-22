# 快速上手

本教程直接在 **CMA-HPC2023-SC1** 上跑通生成 → 提交 → 查询 → 监视 → 终止的完整流程。
示例使用 SC1 的 SLURM 后端和 `serial` 队列，不需要额外编译示例程序。

> **HPC-only**：以下命令需要在 CMA-HPC2023-SC1 登录节点执行，并已完成
> [orvix 安装](installation.md)。

## 1. 准备 SC1 环境

确认 orvix 与 SLURM 命令可用：

```bash
orvix version
command -v sbatch scontrol squeue sacct scancel
env -u SLURM_CLUSTERS scontrol show config | grep '^ClusterName'
```

在作业临时空间创建教程目录：

```bash
mkdir -p "/g7/JOB_TMP/${USER}/orvix-quickstart"
cd "/g7/JOB_TMP/${USER}/orvix-quickstart"
```

SC1 会校验项目号是否属于提交用户。下面示例沿用 SC1 测试配置中的
`project=105-04-01` 和 `application=GRAPES`，**复制脚本后必须先把 `project` 改成自己的项目号**。
合法项目号可查看 `/opt/gridview/slurm/etc/luaconfig/ProjectInfo`，应用名可用 `modelname` 查询。
如果这两个值不适用于你的账号，提交会被 SLURM 拒绝。

## 2. 编写 SLURM 作业脚本

创建 `hello.sh`：

```bash
#!/bin/bash
#ORVIX scheduler=slurm
#ORVIX job-name=orvix-quickstart
#ORVIX output=hello.%j.out
#ORVIX error=hello.%j.err
#ORVIX nodes=1
#ORVIX ntasks=1
#ORVIX cpus-per-task=1
#ORVIX time=00:02:00
#ORVIX queue=serial
#ORVIX project=105-04-01
#ORVIX application=GRAPES

set -euo pipefail

echo "Job ID: ${SLURM_JOB_ID}"
echo "Node:   $(hostname)"
sleep 10
echo "=== done ==="
```

这里申请了 1 个节点、1 个任务和 2 分钟运行时限。输出文件名中的 `%j` 由 SLURM 替换为作业号，
标准输出和标准错误分别写入 `hello.<作业号>.out` 与 `hello.<作业号>.err`。

## 3. 生成并检查提交脚本

```bash
$ orvix generate hello.sh
Generated: /g7/JOB_TMP/<用户>/orvix-quickstart/hello.sh.submit
```

`generate` 只生成 `hello.sh.submit`，不会提交作业。脚本头部已转换为：

```bash
#!/bin/bash
#SBATCH --job-name=orvix-quickstart
#SBATCH --output=hello.%j.out
#SBATCH --error=hello.%j.err
#SBATCH --nodes=1
#SBATCH --ntasks=1
#SBATCH --cpus-per-task=1
#SBATCH --time=00:02:00
#SBATCH --partition=serial
#SBATCH --wckey=105-04-01
#SBATCH --comment=GRAPES

set -euo pipefail

# 后续作业内容保持不变……
```

其中 `queue` 映射为 SLURM 的 `--partition`，`project` 和 `application` 分别映射为
`--wckey` 和 `--comment`。完整映射见 [调度器映射](../reference/scheduler-mapping.md)。

## 4. 提交并保存作业号

```bash
$ job_id=$(orvix submit hello.sh)
$ echo "${job_id}"
12345678
```

`submit` 成功时 stdout 只有作业号，因此可以直接赋给 shell 变量。同目录下还会生成：

```text
hello.sh              原始脚本，内容不变
hello.sh.submit       翻译后的脚本，实际提交给 sbatch
hello.sh.info.yaml    作业元数据，status / watch / kill 的输入
hello.sh.submit.log   提交命令与调度器返回信息
```

如果提交失败，先查看 `hello.sh.submit.log`。后续操作请留在提交集群。
若已拿到作业号但提示无法确认集群，保留 `hello.sh.info.yaml`，按[故障排查](../guide/troubleshooting.md#slurm-cluster-recovery)核对。

## 5. 查询、监视并查看输出

查询一次状态：

```bash
$ orvix status hello.sh.info.yaml
RUNNING
```

持续监视直到作业到达终止态：

```bash
$ orvix watch hello.sh.info.yaml
[2026-11-13T10:00:00+08:00] RUNNING
[2026-11-13T10:00:05+08:00] RUNNING
[2026-11-13T10:00:10+08:00] COMPLETED
```

也可以在提交时一步完成：`orvix submit --watch hello.sh`。

作业结束后读取归一化状态，并查看输出：

```bash
$ orvix status --format json hello.sh.info.yaml
{"job_id":"12345678","scheduler":"slurm","state":"COMPLETED","raw_state":"COMPLETED","terminal":true,"started":true}
$ cat "hello.${job_id}.out"
Job ID: 12345678
Node:   <计算节点名>
=== done ===
```

> **注意退出码语义**：`watch` 与 `submit --watch` 在作业失败、被取消或超时时同样返回 0。
> 在脚本中判断作业成败时，请读取 `status --format json` 的 `state` 字段，
> 详见 [命令参考](../reference/cli.md)。

## 6. 终止正在运行的作业

创建 `long.sh`，仍使用上面相同的 SC1 资源参数，并将 `project` 改成自己的项目号：

```bash
#!/bin/bash
#ORVIX scheduler=slurm
#ORVIX job-name=orvix-quickstart-kill
#ORVIX output=long.%j.out
#ORVIX error=long.%j.err
#ORVIX nodes=1
#ORVIX ntasks=1
#ORVIX cpus-per-task=1
#ORVIX time=00:05:00
#ORVIX queue=serial
#ORVIX project=105-04-01
#ORVIX application=GRAPES

set -euo pipefail

cleanup() {
    echo "Received termination signal"
    exit 0
}
trap cleanup SIGTERM SIGINT

echo "Started on $(hostname)"
sleep 300
echo "=== done (not killed) ==="
```

提交后，用 `orvix status long.sh.info.yaml` 观察状态；待状态变为 `RUNNING`，再终止并监视：

```bash
$ job_id=$(orvix submit long.sh)
$ orvix status long.sh.info.yaml
RUNNING
$ orvix kill long.sh.info.yaml
$ orvix watch long.sh.info.yaml
[2026-11-13T10:05:00+08:00] RUNNING
[2026-11-13T10:05:01+08:00] COMPLETED
$ cat "long.${job_id}.out"
Started on <计算节点名>
Received termination signal
```

SC1 上 `kill` 默认先向整个 SLURM 作业发送 TERM，给脚本清理的机会，必要时再兜底取消。
本例的 `trap` 捕获 TERM 后以 0 退出，所以最终状态为 `COMPLETED`，且输出中没有
`=== done (not killed) ===`。`kill` 是幂等的，对已结束的作业重复执行不会报错。

## 下一步

- [编写作业脚本](../guide/writing-scripts.md) — 指令语法、条件指令与常用资源配方
- [提交与运行作业](../guide/running-jobs.md) — 自定义产物路径及脚本化用法
- [与 ecFlow 集成](../guide/ecflow.md) — 将 orvix 接入工作流任务提交与终止链路
- [指令参考](../reference/directives.md) — 全部 19 个指令键与后端支持矩阵
