# Spec Delta

## MODIFIED Requirements

### Requirement: 示例工程清单一致

四个站点示例（`shop`、`community`、`iot-telemetry`、`ops-assistant`）MUST 显式声明 `data_model`、只声明一个数据库、`once` 任务写死 `run_at`；否则 `skills/simplebase/scripts/sbdev.py` 的推断或校验必须失败。示例验证 MUST 在临时副本中执行，不得写入仓库内 `.simplebase/`。

#### Scenario: 清单缺字段

- **WHEN** 示例清单遗漏 `data_model` 或声明多个数据库
- **THEN** `sbdev.py` 校验失败并给出可定位的提示

#### Scenario: 运行示例验证

- **WHEN** 执行 `examples/run_all.sh`
- **THEN** 使用参数化端口（默认 18xxx）与临时工作区，不修改仓库内样例目录
