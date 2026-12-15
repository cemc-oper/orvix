# 安装

本页介绍 orvix 的运行环境，以及下载、Go 安装、本地编译和交叉编译四种获取可执行文件的方式。
orvix 是单个静态二进制（发布构建关闭 CGO），不依赖 Python 或其他语言运行时，
可直接放在老版本 glibc 的 HPC 登录节点上运行。

## 环境准备

orvix 自身无运行期依赖，但提交、查询和终止作业时要调用目标调度器的原生命令：

| 后端 | 需要的命令 |
|---|---|
| `slurm` | `sbatch`、`scontrol`、`squeue`、`sacct`、`scancel` |
| `donau` | `dsub`、`djob` |
| `local` | 无 |

在 HPC 上通常先 `module load` 相应调度器环境，并确认这些命令对 orvix 的调用方
（例如 ecFlow server 进程）可见。例如在 SLURM 登录节点上检查：

```bash
command -v sbatch scontrol squeue sacct scancel
```

使用下载或 `go install` 之外的源码构建方式时，还需要 Go 工具链、`make` 和 `git`；
Go 版本以仓库 `go.mod` 为准。

## 获取 orvix 可执行文件

### 下载预编译二进制（推荐）

从 [GitHub Releases](https://github.com/cemc-oper/orvix/releases) 下载对应平台的压缩包，
解压后将 `orvix` 放入 `PATH`。CMA-HPC2023-SC1 选择 `linux/amd64` 产物：

```bash
tar -xzf orvix_<version>_linux_amd64.tar.gz
install -m 755 orvix /path/to/bin/orvix
```

发布页同时提供 `checksums.txt`（SHA-256），下载后可校验压缩包完整性：

```bash
sha256sum -c checksums.txt --ignore-missing
```

发布产物目前只有 `linux/amd64` 与 `linux/arm64` 两个目标。

### 使用 go install

在有 Go 工具链和网络的环境中执行：

```bash
go install github.com/cemc-oper/orvix@latest
```

需要固定版本时，将 `@latest` 换成发布页的 Git 标签。二进制默认写入 `$GOBIN`；
未设置 `$GOBIN` 时写入 `$GOPATH/bin`，请确保目标目录已加入 `PATH`。

### 从源码本地编译

在目标机器有 Go 工具链时，直接编译当前平台的可执行文件：

```bash
git clone https://github.com/cemc-oper/orvix.git
cd orvix
make build
install -m 755 bin/orvix /path/to/bin/orvix
```

`make build` 默认设置 `CGO_ENABLED=0`，生成 `bin/orvix` 静态二进制。

### 从源码交叉编译

HPC 没有外网或没有 Go 工具链时，在另一台有 Go 工具链的机器上交叉编译，再上传二进制：

```bash
git clone https://github.com/cemc-oper/orvix.git
cd orvix
make build-linux-amd64  # 生成 bin/orvix-linux-amd64，适用于 CMA-HPC2023-SC1
make build-linux-arm64  # 生成 bin/orvix-linux-arm64
make build-all          # 当前平台 + 上述两个 Linux 目标
```

以 SC1 为例，将 AMD64 产物上传为 `orvix` 并赋予执行权限：

```bash
scp bin/orvix-linux-amd64 user@sc1:/path/to/bin/orvix
ssh user@sc1 chmod 755 /path/to/bin/orvix
```

## 验证安装

```bash
$ orvix version
v1.2.3
```

版本字符串的来源：

| 构建方式 | 显示内容 |
|---|---|
| 正式发布（GoReleaser 注入） | Git 标签，如 `v1.2.3` |
| `go install ...@vX.Y.Z` | 模块版本 |
| 本地 `make build` / `go build` | 模块伪版本（如 `v0.2.1-0.2026...`）或 VCS 短哈希（12 位，工作区有改动时带 `+dirty`） |
| 无法获取任何版本信息 | `dev` |

## 下一步

[快速上手](quickstart.md) — 在 CMA-HPC2023-SC1 上生成并提交第一个 SLURM 作业。

核对：`Makefile`、`.goreleaser.yaml`、`go.mod`、`internal/version/`。
