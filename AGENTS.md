# English

# TimeVault: Instructions for AI Agents

The rules for every project are in `common.md` of the `agents` repository, which lies beside this one (`..\agents\common.md`, gitea `MES-Tuas/agents`); its debugging lessons are in `..\agents\lessons\`. Claude Code loads `common.md` by itself through the user-level `CLAUDE.md`; any other tool reads it first. If it is neither in your context nor on this computer, say so before you change anything.

This file holds only what is special to this repository. Where the two differ, this file decides.

## Documents

The documents are indexed in [docs/README.md](docs/README.md). Look a topic up there before you change or debug it, and add every new document to it.

## Remotes

Push to `main` on both: gitea `MES-Tuas/TimeVault` and GitHub `shinession/TimeVault`. The names of the remotes differ between computers: check with `git remote -v`.

# 中文

# TimeVault：AI 代理说明

所有项目的共用规则在 `agents` 仓库的 `common.md` 中（中文翻译是 `common.zh.md`），该仓库与本仓库并列（`..\agents\common.md`，gitea `MES-Tuas/agents`）；调试经验在 `..\agents\lessons\` 中。Claude Code 通过用户级 `CLAUDE.md` 自动加载 `common.md`；其他工具要先读它。如果它既不在上下文中，也不在这台电脑上，修改任何内容之前要先说明。

本文件只记录本仓库特有的内容。两者不一致时，以本文件为准。

## 文档

文档索引在 [docs/README.md](docs/README.md)。修改或排查某个主题之前先在其中查找，新增文档时也要把它加到索引中。

## 远程

推送到两处的 `main`：gitea `MES-Tuas/TimeVault` 和 GitHub `shinession/TimeVault`。远程的名字在不同电脑上不一样，用 `git remote -v` 确认。
