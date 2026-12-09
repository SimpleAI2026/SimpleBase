# Backend Simplification Delta

## ADDED Requirements

### Requirement: Wire-compatible table-driven codec dispatch

The gosandbox protocol SHALL dispatch each `Kind` through a table of existing layout encode/decode functions instead of duplicated switches.

#### Scenario: Every published frame kind

- **GIVEN** the full-Kind golden fixtures and contract fixtures
- **WHEN** any published message is encoded, decoded, truncated, or rejected for excessive field length
- **THEN** payload bytes, partial decode results, error identity, and error text SHALL remain byte-for-byte compatible with the previous implementation.

### Requirement: SQL-compatible KV shared skeletons

Shared KV helpers SHALL preserve each repository method's concrete return types, SQL statements, command results, and domain errors.

#### Scenario: Typed repository commands

- **WHEN** string, hash, list, set, or zset commands succeed or fail
- **THEN** their outputs and errors SHALL match the existing command contract and no type-specific validation SHALL be removed.

### Requirement: Registry-driven CLI dispatch

The sbcli and gocloudagent command registries SHALL be the single source of dispatch metadata for the commands they cover.

#### Scenario: Existing CLI invocation

- **WHEN** a known command, help alias, version alias, missing flag, or unknown command is invoked
- **THEN** its dispatch target, exit code, and output SHALL remain unchanged.

### Requirement: Architecture-preserving interface reduction

Interface reduction SHALL be limited to same-package, single-implementation interfaces with no test fake and no dependency-direction role.

#### Scenario: Cross-layer port

- **WHEN** an interface is an application port, has a fake, or prevents a forbidden concrete dependency
- **THEN** it SHALL be retained even if it has only one production implementation.
