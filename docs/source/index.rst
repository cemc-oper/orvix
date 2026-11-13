orvix 文档
==========

`orvix` 是一个用于向 HPC 集群提交脚本作业的命令行工具。它用统一的作业描述屏蔽调度器差异，
并提供从脚本翻译到作业终止的完整命令链。

.. grid:: 1 2 2 2
   :gutter: 3

   .. grid-item-card:: 统一资源描述
      :link: reference/directives
      :link-type: doc

      在脚本头部用 19 个 ``#ORVIX key=value`` 指令描述资源与调度选项，
      同一份脚本可复用于不同集群。

   .. grid-item-card:: 多调度器后端
      :link: guide/choosing-scheduler
      :link-type: doc

      支持 SLURM、华为 Donau 和本地运行；``generate`` 可在提交前检查
      ``#SBATCH`` / ``#DSUB`` 翻译结果。

   .. grid-item-card:: 完整作业生命周期
      :link: reference/cli
      :link-type: doc

      提供 ``generate``、``submit``、``status``、``watch``、``kill``，
      通过 sidecar 文件持续定位已提交作业。

   .. grid-item-card:: 轻量且易于集成
      :link: guide/ecflow
      :link-type: doc

      单个静态二进制即可运行，可作为 ecFlow / takflow 的作业提交层，
      并通过 jobspec 契约连接工作流生成器。

**从哪里读起**：

- :doc:`开始 <start/index>` — 第一次接触 orvix：简介、安装，以及在 CMA-HPC2023-SC1 上跑通一个作业。
- :doc:`指南 <guide/index>` — 日常使用的操作方法，按任务组织。
- :doc:`开发 <develop/index>` — 修改 orvix 本身所需的架构说明与贡献者清单。
- :doc:`参考 <reference/index>` — 指令、命令、状态与文件格式的精确定义。

.. 文档站分为四区：开始 → 指南 → 开发 → 参考。
   顶层只列四个区的落地页，各区子页面在该区 index 的 toctree 中，
   避免侧边栏把全部页面平铺展开。
   所有 toctree 都带 :hidden: —— 它只负责导航，正文入口由上面的导览列表承担，
   否则 Sphinx 会在正文里再渲染一遍整棵目录树。
   页面归属与写作约定见 develop/documentation。

.. toctree::
   :hidden:
   :maxdepth: 2

   start/index
   guide/index
   develop/index
   reference/index
