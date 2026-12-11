# 移除旧版后台

> **For agentic workers:** 步骤使用复选框跟踪。实施后运行清单中的校验。

**目标：** 只维护 `web-admin/` 的管理后台与收银台。
**架构：** Go 后端、生产镜像入口和 URL 不变。保留现有 `frontend` 与 `web-admin` CI 检查名。
**技术栈：** Bun、Rsbuild、GitHub Actions。

- [x] 在 `scripts/container_workflow_test.sh` 增加检查：旧 `web/` 不存在，`frontend` 指向现有前端的测试命令。运行脚本确认旧目录触发失败。
- [x] 将旧目录移出工作区。把 `Makefile` 的 `web-test` 指向 `web-admin` 的 Bun 测试，将审计切到现有前端；更新 CI、Dependabot、Docker 忽略配置和维护文档。保留历史发布记录。
- [x] 验证 Go 和 SDK 测试、前端测试、类型检查、生产构建、部署脚本测试和工作流检查通过；确认前端构建包含收银台路由，生产 Docker 镜像构建成功。

`make verify` 在 `govulncheck` 停止：扫描报告了现有 Go 工具链和依赖的安全告警。本次未修改 Go 版本或依赖；独立运行的 `go vet`（主模块和 SDK）、`bun audit` 和 `git diff --check` 均通过。
