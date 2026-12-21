# optimize-perf-halve-codebase-and-verify-invariants

先把隐含不变量与历史缺陷变成可机检护栏，再做等价瘦身（T1 ≈ −20%）与分域加速（仅三条路径承诺 100x）。

- `proposal.md`：为什么、改什么、能力边界（T1 硬承诺 / T2、T3 需批准）
- `baseline.md`：2026-12-14 实测取证（体积、样板、零引用、跨模块耦合、性能门禁现状、可达性算术）
- `design.md`：INV-1~7 验证方案、零依赖 `proptest` 设计、T1/T2/T3 削减机制、分域性能目标与乘数依据
- `specs/`：`verification-and-invariants`（新增）、`platform-architecture`、`data-service`、`identity-access` 增量
- `tasks.md`：P0 基础设施 → P1 护栏 → P2 瘦身 → P3 加速 → P4 决策项 → 整合验收
