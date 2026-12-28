# 贡献指南

本仓库由维护者独立开发，不接受外部贡献者的 Pull Request。

## 开发流程

- 所有功能开发和 bugfix 一律走 Pull Request：从 `master` 切出分支，提交并推送后开 PR。
- PR 必须通过 CI 检查（`Test, vet and catalogs` 与 `Build APK and AAB`）后才能合并。
- `master` 分支受保护，只接收 PR 合并和滚动发布（rolling release，tag 固定为 `latest`）；禁止直接推送、强推和删除。
- 合并后 `master` 的构建会自动替换 `latest` Release：版本号形如 `0.1.0.<UTC 时间>git.<短 commit>`，`versionCode` 随时间递增。
- 仓库的 PR 创建权限仅限协作者（目前只有维护者），外部 PR 无法创建，也不会被接受。

## 提交信息

使用 Conventional Commits，例如 `fix: ...`、`feat: ...`、`ci: ...`。
