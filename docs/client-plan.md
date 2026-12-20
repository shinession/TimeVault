# English

# The client for people's computers: plan and state of the work

## 1. State on 2026-12-20: paused

The work was paused on 2026-12-20 and goes on at another computer, because the security software of the first one ended the programs twice while tests ran (section 6). It starts from version 1.3.0 (commit `1d260ef`).

- **Nothing of the client can be used yet.** There is no client program, no window, no server side for clients and no page for them. The version number is still 1.3.0, and `changelog.md` does not mention the client.
- **What exists is the ground floor:** storing large files in pieces, snapshots of a volume, and an engine and a restore that no longer depend on a local database and a local repository. Section 4 lists it file by file, with what was tested.
- **A server behaves as before.** The new parts are switched off unless a caller asks for them, and no database migration was added.
- When this document was written the changes were in the working folder only: not committed, not pushed.

Everything in sections 2 and 3 is a decision or a plan, not a description of something that runs, unless section 4 says so.

## 2. What was decided

The wish: a client like the one of MailLens. The files of a person's computer are backed up to a server that can be chosen, people browse them on the pages of that server, the client is a member of the group of servers, and live data is asked over an API or a WebSocket.

| # | Question | Decision of the owner |
|---|---|---|
| 1 | May administrators see the files of a client? | **No.** They see the state and the space used, unless the person gives them access. |
| 2 | Where does a restore go? | To the **person's own computer**; the folder there can be chosen. A new computer can take over the backups of the old one. |
| 3 | With which rights does the client run? | As **local administrator, with VSS**, so that files in use are backed up. Without local administrator rights it ends with a message. |
| 4 | Large files? | **Storage in pieces first**, so that only what changed is stored. |
| 5 | Who may use it? | Accounts an administrator **allows one by one**, with a limit of space each, 200 GB by default. |
| 6 | What can be chosen? | The **server**, and also an **own shared folder or NAS** for the content. |
| 7 | In how many steps? | Two versions, each committed and pushed when it is done; the owner tests when both are done. **1.4.0:** client, backup, history, restore. **1.5.0:** live view, search, and "Back up now" from the page at once. |

## 3. The design

### 3.1 Roles and storage

- **Host:** the TimeVault server that keeps clients. **Client:** `timevault.exe` itself on a person's computer. Started without arguments and without an `.env` next to it, it is the client. It holds no database password, only a sign-in of its own.
- **Each client is one computer** with a schema of its own (`tv_pc_<name>`, the name made from the name of the computer), so it appears in the folder lists like a server.
- **Each client has a repository folder of its own.** The sweep deletes what its own schema does not refer to, so two schemas must never share a repository.
- With an own shared folder or NAS the client writes and reads the content itself; the host keeps the catalog only. The sweep of the content, the deep verification and the restore are then done by the client.

### 3.2 Register (schema `timevault_cluster`), migration `0003_clients.sql`, not written yet

- `servers` gets `kind` (`server` or `client`), `host`, `owner`, `owner_name`, `computer`, `machine` (a hash), `storage` (`server` or `folder`), `storage_path`, `used_bytes`.
- `client_accounts`: the allowed accounts and their limit. `client_tokens`: the SHA-256 of each sign-in, the client, the account, the computer, when it was made and last used.
- **The row of a client reports read contract 2.** Servers up to 1.3.0 know contract 1 only, show such a row as "version not compatible" and do not read it. With contract 1 they would show the files of the client to every administrator, against decision 1.

### 3.3 Who sees what

- The folders of a client are private: the owner of the register has Full and sees the real paths; the grants of a folder work as before; being an administrator gives nothing. This concerns folders, jobs and the audit log, also in the API.
- Administrators get a list of the clients with computer, owner, state, version and space, and the list of allowed accounts.
- The places to change are `levelAt`, `restrictTo`, `physicalAt` and every use of `isAdmin` in `internal/server`.

### 3.4 Protocol (below `/api/client/v1/`)

- `hello`, `signin`, `sso/start`, `sso/poll`, `revoke`, `setup`, `sync`, `sources`, `jobs/start`, `jobs/{id}/claim`, `jobs/{id}/report`, `jobs/{id}/finish`, `jobs/{id}/catalog/{op}`, `jobs/{id}/content/...`, and the program for the update of the client.
- In 1.4.0 the client asks with `sync` every 10 to 20 seconds. That shows that it is there, and brings queued jobs, so a request made on the page reaches it within that time.
- **The host keeps the source lock and the gate of the sweep for a job of a client** while it runs. Without a report for 2 minutes the job is failed and its unfinished recovery point removed.
- `children` sends a part of the tree ahead, so that a scan of 100,000 folders does not need 100,000 requests. `walk` is a stream of lines.
- Content: ask what is missing, upload only that. Downloads take `Range`, so a broken restore of a large file goes on where it stopped. More than the limit is refused with `507` (`quota`), too little disk space with `507` (`no_space`).
- The requests of the client need to be outside the limit of 1 MiB that `Server.Handler` puts on every body, and downloads need a longer write deadline.

### 3.5 Jobs

The schema of a client has the same `jobs` table as a server. The host runs `prune`, and `verify` when it has the content. The client runs `backup` and `restore`, and `verify` when the content is in its own folder. Retention (versions per file, days deleted files are kept) runs on the host.

On the host each client has a `service.Service` of its own on its schema. With it the pages can work on the folders of a client: back up now, verify, cancel, preview and start of a restore, and the settings of a folder.

### 3.6 Restore and taking over

- A restore runs on the computer of the person, into a new folder below its restore folder. The preview on the page is made from the catalog only (`restore.Config.Remote`) and cannot see what is at the destination already.
- Taking over by a new computer: the same owner signs in, the sign-in of the old computer ends, and **all folders are switched off first**. Otherwise the empty folders of the new computer would be recorded as "everything was deleted".

### 3.7 The program on the computer

- Not a member of the local administrators: a message and the end. A member that was started without the rights: it starts itself again with them (the question of Windows).
- Start with Windows by a scheduled task with the highest rights, window and icon in the notification area, sign-in with password or Windows account, update from the page: to be taken over from the client of MailLens (`internal/client` and `internal/ingest` there).
- New Go modules: the WebView2 window that MailLens uses, and for 1.5.0 a WebSocket library (`github.com/coder/websocket` was considered).

### 3.8 Version 1.5.0

The client opens a WebSocket to the host, because a person's computer has no fixed address and may have a firewall. Over it the host asks for the live listing, the search, the presence of content and the state of a restore destination, and wakes the client for a job. The client runs the NTFS index for search and folder sizes. Another server of the group asks through the host; it needs its cluster key for that.

## 4. What is done

Every test needs PostgreSQL except those of `internal/chunk`, `internal/repository` and `internal/vss`.

| Part | Files | State |
|---|---|---|
| Cutting files into pieces by their content (256 KiB to 4 MiB, 1 MiB on average) | `internal/chunk/` (new) | Written. About 2 GB/s on the first computer. All tests passed except the one that pins the borders: its expected value was filled in from that run, and it has **not been run since**. |
| Repository with pieces: files from 8 MiB on are stored as a list and pieces; `Open`, `Stat`, `Check`, `Verify` and `Delete` take both forms; `SweepChunks` removes pieces no list names; `Usage` | `internal/repository/chunks.go`, `chunks_test.go` (new), `repository.go` | Written, tests passed. Only used with `repository.OpenWith(root, Options{Chunked: true})`; the servers use `Open` and store files whole as before. |
| Engine on interfaces instead of the local stores; a hook for snapshots; cloud files (OneDrive) that a snapshot cannot show are read live; a point read from a snapshot says `vss` | `internal/backup/ports.go` (new), `engine.go`, `scan.go`, `capture.go`, `verify.go`, `retention.go` | Written. The tests that existed passed. The three new tests in `snapshot_test.go` **have never given a result**: both times the programs were ended while they ran. |
| A source lock that is held elsewhere; the consistency of a point set when it is committed | `internal/catalog/points.go`, `types.go` | Written, the tests that existed passed. |
| Restore on interfaces; a mode that only plans, for a destination on another computer | `internal/restore/restore.go`, `execute.go` | Written, the tests that existed passed. **The new mode has no test yet.** |
| Snapshot of a volume through the interface of Windows (`IVssBackupComponents`) | `internal/vss/` (new) | Written. On the first computer a locked file was read from a real snapshot, several times, 1.5 to 6 seconds each. **Not connected to the engine yet.** The tests that make a real snapshot run only with `TIMEVAULT_TEST_VSS=1` (section 6). |

The last run of the packages `backup`, `restore`, `catalog`, `repository` and `service` before `internal/vss` was written passed. **The whole suite (`go test ./...`) has not been run with these changes.**

Choices that are in the code and worth knowing:

- **The snapshot is made without the writers** (`VSS_CTX_FILE_SHARE_BACKUP`): with them it took 13 seconds, without them 1.5 to 6. The files are as they would be after a power failure at that moment.
- **Snapshots are never deleted through `vssadmin` or WMI.** They are of the kind that Windows removes when the program lets go of them. One test program that crashed left its snapshot behind for at least a few minutes; whether it goes before the next restart of the computer was not found out.
- **Pieces that no list names stay for 7 days**, so that an interrupted first backup of a large file goes on instead of starting again.
- A damaged list stops `SweepChunks` before anything is removed.

## 5. What comes next

1. On the new computer: run `go test ./internal/chunk ./internal/repository`, then the packages of section 4, then everything. See section 6 first.
2. A test for the restore that only plans; connect `internal/vss` to `backup.Config.Snapshot`.
3. The register: migration `0003_clients.sql`, read contract 2, the functions of `internal/cluster`.
4. The host: protocol package, hosted clients, jobs, catalog, content, limit of space, daily maintenance.
5. The pages: private folders, work on the folders of a client, the list of clients and allowed accounts.
6. The client: catalog and repository over HTTP, runner, rights, window, update.
7. Run the real programs against a scratch database; the documents (decision records 0021 for the client and 0022 for the pieces, `api.md`, `architecture.md`, `runbook.md`, `security.md`, `changelog.md`); version 1.4.0. Then 1.5.0.

## 6. The security software: read this before running tests

On the first computer **Cortex XDR ended the terminal and everything started from it, twice**, on 2026-12-20:

| | First time, 10:40 | Second time, after 12:33 |
|---|---|---|
| What was running | `go test ./internal/backup -run 'Snapshot\|Pieces\|ReadLive'` | the same command |
| What had happened shortly before | several real snapshots by test programs, and three questions for the list of snapshots through PowerShell | nothing of that kind; the tests of real snapshots were switched off already |

**The reason is not known.** Nothing about it was in the event log of the computer; the agent or its console would have to say which rule it was. The real snapshots cannot be the only reason, because the second time there were none. Candidates in that command: the test that makes junctions with `mklink` from a test program; test programs that are not signed and are built anew each time; the writing and deleting of many files with random content; the names of the snapshot interface inside a program.

What to do:

- **Ask whoever looks after Cortex** which rule it was, and for an exception for development, before these tests run again. Do not look for a way around it.
- Until then do not set `TIMEVAULT_TEST_VSS`, and do not ask for the list of snapshots through WMI or PowerShell.
- **It concerns the product too.** The client runs with administrator rights, makes snapshots, reads all documents of a person and sends them to a server. Security software can stop that on every computer. Before the client is given to others it needs the agreement of the people responsible, probably a signed program. Without it, decision 3 has to be looked at again: the engine already goes on without a snapshot, reads the files as they are and skips the locked ones.

## 7. Setting up the new computer

- Go 1.25 or newer (1.27.4 was used), and PostgreSQL for the tests. Never point the tests at a database that is in use.
- PostgreSQL does not start directly from an elevated window; `pg_ctl` starts it.
- `TIMEVAULT_TEST_DATABASE_URL` has to be set in the same window as `go test`. **Without it the tests that need the database are skipped and the package still says `ok`.** Use `-v` when in doubt.
- See [runbook.md](./runbook.md#tests) for the rest.

---

# 中文

# 个人电脑客户端：计划与进展

## 1. 2026-12-20 的状态：已暂停

这项工作于 2026-12-20 暂停，将换一台电脑继续，因为第一台电脑的安全软件在运行测试时两次结束了相关程序（见第 6 节）。起点是 1.3.0 版（提交 `1d260ef`）。

- **客户端目前完全不能用。** 还没有客户端程序、窗口、服务器端，也没有相应的页面。版本号仍是 1.3.0，`changelog.md` 里也没有提到客户端。
- **已有的是底层部分：** 大文件分块存储、卷的快照，以及不再依赖本机数据库和本机仓库的备份引擎与恢复功能。第 4 节按文件列出，并说明测试到什么程度。
- **服务器的行为和以前一样。** 新的部分只有调用方要求时才启用，也没有增加数据库迁移。
- 写这份文档时，改动只在工作文件夹里：没有提交，也没有推送。

除非第 4 节另有说明，第 2、3 节的内容都是决定或计划，不是已经能运行的功能。

## 2. 已经决定的事项

需求：做一个类似 MailLens 的客户端。个人电脑上的文件备份到可以选择的服务器，人们在该服务器的页面上浏览；客户端加入服务器组；需要实时数据时通过 API 或 WebSocket 询问。

| # | 问题 | 负责人的决定 |
|---|---|---|
| 1 | 管理员能看到客户端的文件吗？ | **不能。** 只能看到状态和占用的空间，除非本人授权。 |
| 2 | 恢复到哪里？ | 恢复到**本人的电脑**，可以指定电脑上的文件夹。新电脑可以接管旧电脑的备份。 |
| 3 | 客户端用什么权限运行？ | 以**本机管理员运行并使用 VSS**，这样正在使用的文件也能备份。没有本机管理员权限时，提示后直接退出。 |
| 4 | 大文件怎么办？ | **先做分块存储**，只存变化的部分。 |
| 5 | 谁可以用？ | 由管理员**逐个开通**账号，每人有空间上限，默认 200 GB。 |
| 6 | 可以指定什么？ | 可以选择**服务器**，也可以指定**自己的共享文件夹或 NAS** 来存放内容。 |
| 7 | 分几步做？ | 分两版，每做完一版就提交并推送；两版都完成后由负责人测试。**1.4.0：** 客户端、备份、历史、恢复。**1.5.0：** 实时浏览、搜索，以及从页面上立即执行"立即备份"。 |

## 3. 设计

### 3.1 角色与存储

- **主机：** 保存客户端的 TimeVault 服务器。**客户端：** 就是个人电脑上的 `timevault.exe`。启动时没有参数、旁边也没有 `.env`，它就是客户端。它不保存数据库密码，只有自己的登录凭据。
- **每台电脑是一个客户端**，有自己的 schema（`tv_pc_<名称>`，名称由电脑名得来），所以在文件夹列表里像一台服务器那样出现。
- **每个客户端有自己的仓库文件夹。** 清扫会删除自己的 schema 没有引用的内容，所以两个 schema 绝不能共用一个仓库。
- 使用自己的共享文件夹或 NAS 时，内容由客户端自己读写，主机只保存目录库。这时内容的清扫、深度校验和恢复都由客户端执行。

### 3.2 登记表（schema `timevault_cluster`），迁移 `0003_clients.sql`，尚未编写

- `servers` 增加 `kind`（`server` 或 `client`）、`host`、`owner`、`owner_name`、`computer`、`machine`（哈希）、`storage`（`server` 或 `folder`）、`storage_path`、`used_bytes`。
- `client_accounts`：已开通的账号及其空间上限。`client_tokens`：每个登录凭据的 SHA-256、客户端、账号、电脑，以及创建时间和最后使用时间。
- **客户端的行报告读取契约 2。** 1.3.0 及更早的服务器只认识契约 1，会把这样的行显示为"版本不兼容"并且不读取它。如果用契约 1，它们会把客户端的文件显示给每个管理员，违反第 1 项决定。

### 3.3 谁能看到什么

- 客户端的文件夹是私有的：登记表中的所有者拥有"完全"权限，并能看到真实路径；文件夹的授权照常有效；管理员身份不带来任何权限。这适用于文件夹、任务和审计日志，API 也一样。
- 管理员可以看到客户端列表（电脑、所有者、状态、版本和空间），以及已开通账号的列表。
- 需要修改的地方是 `internal/server` 中的 `levelAt`、`restrictTo`、`physicalAt`，以及每一处使用 `isAdmin` 的代码。

### 3.4 协议（位于 `/api/client/v1/` 之下）

- `hello`、`signin`、`sso/start`、`sso/poll`、`revoke`、`setup`、`sync`、`sources`、`jobs/start`、`jobs/{id}/claim`、`jobs/{id}/report`、`jobs/{id}/finish`、`jobs/{id}/catalog/{op}`、`jobs/{id}/content/...`，以及供客户端更新用的程序。
- 在 1.4.0 中，客户端每 10 到 20 秒用 `sync` 询问一次。这既表明它在线，也会带回排队的任务，所以在页面上提出的请求会在这段时间内到达客户端。
- **客户端的任务运行期间，由主机持有备份源的锁和清扫的闸门。** 2 分钟没有报告，任务就记为失败，并删除未完成的恢复点。
- `children` 会提前发送一部分目录树，这样扫描 10 万个文件夹不需要 10 万次请求。`walk` 是逐行的流。
- 内容：先询问缺少什么，只上传缺少的部分。下载支持 `Range`，所以大文件的恢复中断后可以从断点继续。超过上限时返回 `507`（`quota`），磁盘空间不足时返回 `507`（`no_space`）。
- 客户端的请求不能受 `Server.Handler` 对每个请求体 1 MiB 的限制，下载也需要更长的写入期限。

### 3.5 任务

客户端的 schema 有与服务器相同的 `jobs` 表。主机执行 `prune`，内容在主机上时也执行 `verify`。客户端执行 `backup` 和 `restore`，内容在自己的文件夹时也执行 `verify`。保留规则（每个文件的版本数、已删除文件保留的天数）在主机上执行。

在主机上，每个客户端的 schema 都有自己的 `service.Service`。有了它，页面就能处理客户端的文件夹：立即备份、校验、取消、恢复的预览和启动，以及文件夹的设置。

### 3.6 恢复与接管

- 恢复在本人的电脑上执行，写入其恢复文件夹之下的新文件夹。页面上的预览只根据目录库生成（`restore.Config.Remote`），看不到目标位置已有什么。
- 新电脑接管：同一所有者登录后，旧电脑的登录失效，并且**先停用全部文件夹**。否则新电脑上空的文件夹会被记录成"全部已删除"。

### 3.7 电脑上的程序

- 不是本机管理员组的成员：提示后退出。是成员但启动时没有相应权限：以管理员权限重新启动自己（Windows 会询问）。
- 以最高权限的计划任务实现开机启动、窗口和通知区域图标、用密码或 Windows 账号登录、从页面更新：沿用 MailLens 客户端的做法（该仓库的 `internal/client` 和 `internal/ingest`）。
- 新的 Go 模块：MailLens 所用的 WebView2 窗口；1.5.0 还需要一个 WebSocket 库（考虑过 `github.com/coder/websocket`）。

### 3.8 1.5.0 版

由客户端主动向主机建立 WebSocket，因为个人电脑没有固定地址，还可能有防火墙。主机通过它询问实时列表、搜索、内容是否存在以及恢复目标的状态，并唤醒客户端执行任务。客户端运行 NTFS 索引，用于搜索和文件夹大小。组内其他服务器通过主机询问；为此它需要有自己的集群密钥。

## 4. 已完成的部分

除 `internal/chunk`、`internal/repository` 和 `internal/vss` 之外，所有测试都需要 PostgreSQL。

| 部分 | 文件 | 状态 |
|---|---|---|
| 按内容把文件切成块（256 KiB 到 4 MiB，平均 1 MiB） | `internal/chunk/`（新增） | 已编写。在第一台电脑上约 2 GB/s。除固定切分边界的那个测试外全部通过；该测试的预期值取自那次运行的结果，**之后还没有再运行过**。 |
| 支持分块的仓库：8 MiB 及以上的文件存为一个清单和若干块；`Open`、`Stat`、`Check`、`Verify`、`Delete` 同时支持两种形式；`SweepChunks` 删除没有清单引用的块；`Usage` | `internal/repository/chunks.go`、`chunks_test.go`（新增）、`repository.go` | 已编写，测试通过。只有使用 `repository.OpenWith(root, Options{Chunked: true})` 时才启用；服务器使用 `Open`，仍像以前一样整个存储文件。 |
| 引擎改用接口，不再直接依赖本机存储；快照接入点；快照中无法显示的云端文件（OneDrive）改为从实时文件系统读取；从快照读取的恢复点标记为 `vss` | `internal/backup/ports.go`（新增）、`engine.go`、`scan.go`、`capture.go`、`verify.go`、`retention.go` | 已编写。原有的测试通过。`snapshot_test.go` 中的三个新测试**从未得出结果**：两次都是在运行它们时程序被结束。 |
| 由别处持有的备份源锁；提交恢复点时设置其一致性 | `internal/catalog/points.go`、`types.go` | 已编写，原有的测试通过。 |
| 恢复改用接口；只做计划的模式，用于目标在另一台电脑上的情况 | `internal/restore/restore.go`、`execute.go` | 已编写，原有的测试通过。**新模式还没有测试。** |
| 通过 Windows 接口（`IVssBackupComponents`）创建卷快照 | `internal/vss/`（新增） | 已编写。在第一台电脑上多次从真实快照中读取了被锁定的文件，每次 1.5 到 6 秒。**尚未接入引擎。** 创建真实快照的测试只有在 `TIMEVAULT_TEST_VSS=1` 时才运行（见第 6 节）。 |

在编写 `internal/vss` 之前，`backup`、`restore`、`catalog`、`repository` 和 `service` 这几个包的最后一次测试是通过的。**加入这些改动后，还没有运行过全部测试（`go test ./...`）。**

代码中已经作出、值得了解的选择：

- **创建快照时不通知写入程序**（`VSS_CTX_FILE_SHARE_BACKUP`）：通知时需要 13 秒，不通知时为 1.5 到 6 秒。文件的状态相当于那一刻突然断电。
- **绝不通过 `vssadmin` 或 WMI 删除快照。** 使用的是程序释放后由 Windows 自动删除的类型。有一个崩溃的测试程序留下了快照，至少保留了几分钟；没有查明它是否会在电脑下次重启之前消失。
- **没有清单引用的块会保留 7 天**，这样大文件的首次备份中断后可以接着做，而不是从头开始。
- 遇到损坏的清单时，`SweepChunks` 会在删除任何内容之前停止。

## 5. 接下来的步骤

1. 在新电脑上：先运行 `go test ./internal/chunk ./internal/repository`，再运行第 4 节涉及的包，最后运行全部测试。运行之前先看第 6 节。
2. 为只做计划的恢复模式补充测试；把 `internal/vss` 接入 `backup.Config.Snapshot`。
3. 登记表：迁移 `0003_clients.sql`、读取契约 2、`internal/cluster` 中的函数。
4. 主机：协议包、托管的客户端、任务、目录库、内容、空间上限、每日维护。
5. 页面：私有文件夹、处理客户端的文件夹、客户端列表和已开通账号列表。
6. 客户端：通过 HTTP 访问的目录库和仓库、运行器、权限、窗口、更新。
7. 用真实程序对临时数据库运行一遍；文档（决策记录 0021 对应客户端、0022 对应分块，以及 `api.md`、`architecture.md`、`runbook.md`、`security.md`、`changelog.md`）；1.4.0 版。然后是 1.5.0。

## 6. 安全软件：运行测试之前请先阅读

2026-12-20，在第一台电脑上，**Cortex XDR 两次结束了终端以及从中启动的所有程序**：

| | 第一次，10:40 | 第二次，12:33 之后 |
|---|---|---|
| 当时正在运行 | `go test ./internal/backup -run 'Snapshot\|Pieces\|ReadLive'` | 同一条命令 |
| 之前不久发生过 | 测试程序创建了几次真实快照，并通过 PowerShell 查询了三次快照列表 | 没有这类操作；创建真实快照的测试当时已经关闭 |

**原因尚不清楚。** 电脑的事件日志里没有相关记录；要知道是哪条规则，需要查看该软件本身或它的控制台。真实快照不可能是唯一的原因，因为第二次并没有创建快照。这条命令中可能的原因有：由测试程序用 `mklink` 创建联接的那个测试；没有签名、每次重新编译的测试程序；写入并删除大量随机内容的文件；程序中含有快照接口的名称。

应该怎么做：

- **向负责 Cortex 的人**询问是哪条规则，并申请开发用途的例外，之后再运行这些测试。不要想办法绕过它。
- 在此之前不要设置 `TIMEVAULT_TEST_VSS`，也不要通过 WMI 或 PowerShell 查询快照列表。
- **这也关系到产品本身。** 客户端以管理员权限运行、创建快照、读取一个人的全部文档并发送到服务器。安全软件可能在每台电脑上拦截它。把客户端交给其他人之前，需要得到负责部门的同意，程序很可能还需要签名。如果得不到同意，就要重新考虑第 3 项决定：引擎已经支持在没有快照时继续，按文件当前的状态读取，并跳过被锁定的文件。

## 7. 准备新电脑

- Go 1.25 或更新的版本（之前用的是 1.27.4），以及供测试使用的 PostgreSQL。绝不要让测试连接正在使用的数据库。
- PostgreSQL 不能从管理员权限的窗口直接启动，要用 `pg_ctl` 启动。
- `TIMEVAULT_TEST_DATABASE_URL` 必须在运行 `go test` 的同一个窗口中设置。**没有它时，需要数据库的测试会被跳过，而该包仍显示 `ok`。** 拿不准时加上 `-v`。
- 其余内容见 [runbook.md](./runbook.md#测试)。
