# Repository Guidelines

## Orvix 作业提交工具

Orvix 将脚本中的 `#ORVIX` 指令转换为 Slurm、Donau 或本地执行所需的脚本，提供提交、状态查询、监控和取消命令。示例见[中文说明](README.zh-CN.md)。Go 工具链版本以 `go.mod` 为准。

## 修改边界

- `cmd/` 定义 Cobra 命令和参数，`internal/directive/` 解析指令，`internal/script/` 渲染脚本，`internal/submit/` 组织生成与提交。保持 `generate` 只生成脚本，检查标准输出、诊断信息和退出码对调用方的影响。
- `internal/scheduler/` 实现各后端，`internal/jobinfo/` 保存作业信息。修改 Slurm 集群识别时覆盖旧信息文件、目标无法确认和集群不匹配的情况。对照 `status`、`watch` 和 `kill` 的行为，检查 Donau 与本地后端未受影响。
- `spec/jobspec/` 是 JobSpec 契约源。修改指令时核对 schema、版本、测试向量和各后端预期脚本。仅在预期输出确实改变时运行 `make regen-golden`，逐项审核差异，并说明对 TakFlow 和 `orvix-hpc-test` 固定副本的影响。

## 构建与验证

在仓库根目录运行 `make build` 生成 `bin/orvix`。可用以下命令检查示例脚本的转换结果，整个过程不会提交作业。

```bash
work=$(mktemp -d) &&
  bin/orvix generate --output-script "$work/hello.submit" examples/hello.sh
```

- Go 文件用 `gofmt` 格式化，测试放在同包的 `*_test.go`。运行 `make vet` 和 `make test`，并发或信号处理变更补跑 `go test -race ./...`。
- JobSpec 变更运行 `go test ./spec/jobspec/ -run TestConformanceGolden -v`。指令表由 schema 与 `docs/data/directives.json` 生成，更新用 `make docs-directives`，验证用 `make docs-html`。
