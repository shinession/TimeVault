# English

# CI: Tests and Release on Every Push

**Updated:** 2026-12-26. This describes `.gitea/workflows/ci.yml` and `-OnlyNewer` of `scripts/release.ps1`. The decisions are in [adr/0027-ci.md](adr/0027-ci.md).

## 1. What happens

A push of `main` to the Gitea server starts a run on the runner. It can also be started by hand on the Actions page. **Pull requests and other branches are not tested, and neither is anything that needs PostgreSQL (`TIMEVAULT_TEST_DATABASE_URL` is not set).** The job does not run for every repository other than `MES-Tuas/TimeVault`.

1. The runner checks the repository out into a folder of its own, so only what is committed counts.
2. It runs `go test ./...`, then `scripts\release.ps1`: `go vet`, the build and the signature. When something fails, the run is red and nothing is published.
3. The version is compared with the one that is published in the folder `TIMEVAULT_PUBLISH_DIR`:

| Version in `cmd\timevault-server\main.go` | Result |
|---|---|
| newer than the published one | `timevault.exe` and then `timevault.json` are written |
| the same | Nothing is published, the run is green (`Nothing to do`) |
| older | Nothing is published, the run is red |
| no `timevault.json` in the folder, or a version that is not a number like `1.5.5` | Nothing is published, the run is red |

So a push without a new version is only tested. To release, raise the version ([runbook.md](runbook.md), "Releasing and automatic updates") and push.

## 2. Settings

They are set in `config.yaml` of the runner, not in this repository. The runner reads the file at its start only.

| Setting | Meaning |
|---|---|
| `TIMEVAULT_PUBLISH_DIR` | The folder a new version goes to: the release folder on the computer of the runner. Without it nothing is published |
| `TIMEVAULT_RELEASE_KEY` | The file of the release key ([ADR 0023](./adr/0023-signed-releases.md)). Without it the program is built and tested, but not published |

- Copying a release to the servers stays work by hand: `timevault.exe` first and `timevault.json` last. The clients take their program from their server, so they change only when it does.
- **The release key signs without a person looking**, so what is pushed to `main` with a new version is a signed release. Nobody but the people who release may push there.

## 3. Troubleshooting

- **The run waits and does not start:** the runner is not running. After 24 hours the run is cancelled.
- **Going back to an older version** is not possible through CI. Run `scripts\release.ps1` by hand on the older source, without `-OnlyNewer`.

## 4. Verification

2026-12-26, **without the runner**, with the steps of `ci.yml` in a clean copy of `33bb19e` with this change, publishing to temporary folders: all 30 packages with tests passed, and 1.5.5 was published in place of an older version, with the right size, sha256 and signature (checked with the public key in the program). The other rows of the table behaved as written; so did another branch, a missing `TIMEVAULT_PUBLISH_DIR`, a missing key setting (built, not published) and a missing key file. A failing test published nothing. Not verified: a run on the runner.

---

# 中文

# CI：每次推送时测试并发布

**更新日期：** 2026-12-26。本文描述 `.gitea/workflows/ci.yml` 和 `scripts/release.ps1` 的 `-OnlyNewer`。决策见 [adr/0027-ci.md](adr/0027-ci.md)。

## 1. 会发生什么

把 `main` 推送到 Gitea 服务器时，runner 会开始一次运行。也可以在 Actions 页面手动运行。**pull request 和其他分支不测试，需要 PostgreSQL 的测试也不运行（没有设置 `TIMEVAULT_TEST_DATABASE_URL`）。** `MES-Tuas/TimeVault` 以外的仓库不会运行这个作业。

1. runner 把仓库检出到自己的文件夹，所以只有已提交的内容算数。
2. 运行 `go test ./...`，再运行 `scripts\release.ps1`：`go vet`、构建并签名。有任何一步失败时，运行变红，不发布任何内容。
3. 把版本与文件夹 `TIMEVAULT_PUBLISH_DIR` 中已发布的版本比较：

| `cmd\timevault-server\main.go` 中的版本 | 结果 |
|---|---|
| 比已发布的新 | 先写入 `timevault.exe`，再写入 `timevault.json` |
| 相同 | 不发布，运行为绿色（`Nothing to do`） |
| 更旧 | 不发布，运行变红 |
| 文件夹中没有 `timevault.json`，或版本不是 `1.5.5` 这样的数字 | 不发布，运行变红 |

所以没有新版本的推送只做测试。要发布时，提高版本号（[runbook.md](runbook.md)，"发布与自动更新"一节）并推送。

## 2. 设置

这些设置在 runner 的 `config.yaml` 中，不在本仓库中。runner 只在启动时读取这个文件。

| 设置 | 含义 |
|---|---|
| `TIMEVAULT_PUBLISH_DIR` | 新版本放到哪个文件夹：runner 所在电脑上的发布文件夹。没有它时不发布 |
| `TIMEVAULT_RELEASE_KEY` | 发布密钥的文件（[ADR 0023](./adr/0023-signed-releases.md)）。没有它时只构建和测试，不发布 |

- 把发布复制到服务器仍由人工完成：先 `timevault.exe`，最后 `timevault.json`。客户端从它的服务器取程序，所以只有服务器更新了，客户端才会变。
- **发布密钥会在没有人查看的情况下签名**，所以推送到 `main` 的新版本就是已签名的发布。只有负责发布的人才能向那里推送。

## 3. 故障排查

- **运行一直等待、没有开始：** runner 没有启动。24 小时后该运行会被取消。
- **退回旧版本** 不能通过 CI 完成。请在旧的源代码上人工运行 `scripts\release.ps1`，不带 `-OnlyNewer`。

## 4. 验证

2026-12-26，**不经过 runner**，在 `33bb19e` 加上本次改动的干净副本中运行 `ci.yml` 的步骤，发布到临时文件夹：30 个有测试的包全部通过，1.5.5 取代了一个更旧的版本，大小、sha256 和签名（用程序里的公钥核对）都正确。表中其他各行都与描述一致；其他分支、没有 `TIMEVAULT_PUBLISH_DIR`、没有密钥设置（只构建、不发布）和密钥文件不存在的情况也一致。有测试失败时没有发布。未验证：在 runner 上的运行。
