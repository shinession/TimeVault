# English

## Status

Accepted for 1.4.0 (2026-12-20). Builds on [0019](./0019-several-servers-one-database-one-schema-each.md) (a computer is a member of the group, with a schema of its own) and [0022](./0022-large-files-are-stored-in-pieces.md) (its content is stored in pieces). The plan, the questions that were asked and the state of the work are in [client-plan.md](../client-plan.md). Version 1.5.0 added the live view, the search and an immediate "Back up now" of a computer, over a held request (below).

## Context

- The owner wants the files of people's computers backed up too, like the client of another company application (MailLens): to a server that can be chosen, browsed on the pages of that server, with the computer as a member of the group of servers.
- Seven questions were asked and answered by the owner (client-plan.md, section 2): administrators do not see the files of a person; a restore goes to the person's own computer; the client runs as local administrator; large files are stored in pieces first; accounts are allowed one by one with a limit of space; the content can be on the server or in a shared folder of the person's own; two versions, 1.4.0 and 1.5.0.
- A person's computer has no fixed address, may be off, may have a firewall, and must not hold a database password.

## Decision

- **The program is the server's own.** `timevault-server.exe` started without a command and without any setting of a server (no `TIMEVAULT_*` variable, no `.env`), or with `client`, is the client: an icon in the notification area and a WebView2 window. Without administrator rights a member of the local administrators is asked by Windows to start it with them; anybody else gets a message and the program ends. A scheduled task starts it with Windows, with the highest rights.
- **The host asks the computer over a held request (1.5.0).** The computer keeps a call open (`listen`) that the host answers when it has a request of the pages (a folder as it is on the disk, a search with the computer's index) or a job to start at once; the computer answers each request with a call of its own (`answer`). Not a WebSocket: no new module and nothing to change in the reverse proxy, with the same delay. Another server asks the host for a computer with operations of their own (`client-live`, `client-search`), which an older host refuses instead of answering about a folder of its own.
- **The computer calls; the host answers.** A server with `TIMEVAULT_CLIENT_ROOT` that is in the register keeps clients (the host). The client speaks a JSON protocol below `/api/client/v1/` with a bearer token of its own; the host keeps only its SHA-256. The client asks every 15 seconds (`sync`), and the host gives it the jobs that wait. Nothing is pushed to the computer in 1.4.0.
- **Each computer is a client of the register** (`timevault_cluster.servers`, kind `client`), with a schema `tv_pc_<name>` that has the tables of a server, a repository folder of its own on the host (or a shared folder of its own), an owner and a host. The schema is written only by its host. Accounts are allowed one by one by an administrator, with a limit of space for all of their computers together (200 GiB unless set).
- **The engine runs on the computer, the catalog on the host.** The computer runs the backup engine and `restore.Manager` against the catalog of its schema over HTTP (`catalog/...`) and sends its content to the host (`content/...`, octet-stream, within the limit of space) or writes it to its own shared folder. The host holds the lock of the folder while a job runs, ends a job that is not reported for 30 minutes (two minutes before 1.5.1), and finishes it with the audit record. Since 1.5.1 the computer makes a call again when the host did not answer, and the host recognises a call it has done already. Retention, the sweep of the content and the count of the space run on the host; the content in a computer's own shared folder is swept and verified by the computer (1.5.1), because only it reaches that folder.
- **The folders of a computer are private.** Its owner has Full on them and sees the real folders; the grants of a folder work as on a server, but the administrators' Full does not apply, and the owner alone gives them, on the pages of the host (Browse or Back up; since 1.5.1); the local administrator sees nothing. A computer of which a visitor may see no folder is "not found". Administrators see the computers on the **Computers** page: computer, owner, host, state, version, space, last heard of; never a folder or a path.
- **Working on a computer from the pages is done on its host.** Back up now, cancel and restore are queued by the host and reach the computer with its next sync; another server of the group shows the history only. A restore is planned from the catalog alone and written below the restore folder that the computer reported. Since 1.5.0 the current files come from the computer and its search from its own NTFS index, which is on unless the person switches it off.
- **Taking over.** A new computer of the same owner may take over the backups of an old one; every folder is switched off first, so that the empty folders of the new computer are not recorded as "everything was deleted".
- **Updates come from the host, and only signed releases are taken** (1.5.1, [0023](./0023-signed-releases.md); 1.4.0 and 1.5.0 took any program of the host, but over https only). The host offers its own program; a computer with an older version downloads it, checks its size, its SHA-256 and the signature of the release, swaps it like the service does (0014) and starts again. The same version is not tried again for 6 hours.
- **No snapshots for now.** Decision 3 asked for VSS; on 2026-12-20 the owner decided against it for now: the NTFS index is enough. Security software had ended development programs that made snapshots (client-plan.md, section 6). A backup of a computer reads the files as they are, as on a server (0003), and skips the files that a program keeps locked.

## Alternatives considered

- **A separate client program.** Two programs to build, sign and update; the server's program already has the engine, the restore and the updater.
- **The computer as a full server with its own database account.** It would hold a database password on a person's computer.
- **Pushing jobs over a WebSocket in 1.4.0.** Needed for the live view (1.5.0), not for backups; a sync every 15 seconds is enough for "Back up now" to start within seconds.
- **Administrators see the files of every computer.** Refused by the owner.
- **Restoring to the host and letting the person copy the files.** The person's own computer is where the files are needed, and the host would hold them in another place.

## Consequences

- The host carries the catalogs and, unless a computer uses its own shared folder, the content of all its computers; the limit of space of the accounts is what bounds it.
- A computer that is off is not backed up; its jobs wait.
- A file that a program keeps locked while it runs (such as a mailbox file of a mail program) is skipped by the backups that run while it is locked, and named in their job.
- The program needs administrator rights and the WebView2 Runtime on the computer, and, before it is given to other people, the agreement of the people responsible for security software and probably a program with a certificate that Windows knows (the signature of 0023 is TimeVault's own).
- With separate database accounts, each server's account needs to read the `tv_pc_*` schemas that a host makes; nothing sets that up yet (with one account for all, as now, it is given).

---

# 中文

## 状态

于 2026-12-20 在 1.4.0 中被接受。以 [0019](./0019-several-servers-one-database-one-schema-each.md)（电脑是组的成员，有自己的 schema）和 [0022](./0022-large-files-are-stored-in-pieces.md)（它的内容分块存储）为基础。计划、提出的问题和工作进度见 [client-plan.md](../client-plan.md)。1.5.0 版通过挂起的请求（见下文）加入了电脑的实时浏览、搜索和立即生效的"立即备份"。

## 背景

- 负责人希望人们电脑上的文件也能备份，就像公司另一个应用（MailLens）的客户端那样：备份到可以选择的服务器，在该服务器的页面上浏览，电脑作为服务器组的成员。
- 负责人回答了七个问题（client-plan.md 第 2 节）：管理员看不到个人的文件；恢复到本人自己的电脑；客户端以本机管理员身份运行；先实现大文件分块存储；账号逐个开通，各有空间上限；内容可以放在服务器上，也可以放在本人自己的共享文件夹中；分两个版本，1.4.0 和 1.5.0。
- 个人电脑没有固定地址，可能关机，可能有防火墙，而且不能保存数据库密码。

## 决定

- **程序就是服务器自己的程序。** `timevault-server.exe` 在没有命令、也没有任何服务器设置（没有 `TIMEVAULT_*` 变量，没有 `.env`）的情况下启动，或者以 `client` 启动时，就是客户端：通知区域中的一个图标和一个 WebView2 窗口。没有管理员权限时，本机管理员组的成员会由 Windows 询问是否以管理员权限启动；其他人会看到一条消息，然后程序结束。计划任务以最高权限随 Windows 启动它。
- **主机通过挂起的请求询问电脑（1.5.0）。** 电脑保持一个调用（`listen`）处于打开状态，当主机有来自页面的请求（磁盘上的文件夹现状、用电脑的索引搜索）或有需要立即开始的任务时就回答它；电脑对每个请求再发一个调用（`answer`）作答。不是 WebSocket：不需要新模块，也不需要修改反向代理，延迟相同。其他服务器用专门的操作（`client-live`、`client-search`）向主机询问电脑，较旧的主机会拒绝这些操作，而不是用它自己的文件夹作答。
- **电脑发起调用，主机回答。** 设置了 `TIMEVAULT_CLIENT_ROOT` 且在登记表中的服务器保存客户端（主机）。客户端使用 `/api/client/v1/` 之下的 JSON 协议，带有自己的 bearer 令牌；主机只保存它的 SHA-256。客户端每 15 秒询问一次（`sync`），主机把等待中的任务交给它。1.4.0 中不会向电脑推送任何东西。
- **每台电脑都是登记表中的一个客户端**（`timevault_cluster.servers`，类型为 `client`），有一个包含服务器各表的 schema `tv_pc_<名称>`、主机上自己的仓库文件夹（或自己的共享文件夹）、一个所有者和一台主机。schema 只由它的主机写入。账号由管理员逐个开通，其所有电脑合计有一个空间上限（未设置时为 200 GiB）。
- **备份引擎在电脑上运行，目录库在主机上。** 电脑通过 HTTP（`catalog/...`）对它的 schema 中的目录库运行备份引擎和 `restore.Manager`，并把内容发送到主机（`content/...`，octet-stream，在空间上限之内），或写入它自己的共享文件夹。任务运行期间由主机持有文件夹锁，30 分钟没有报告的任务会被主机结束（1.5.1 之前是两分钟），并由主机写入审计记录结束任务。自 1.5.1 起，主机没有应答时电脑会重发该调用，主机能认出已经做过的调用。保留规则、内容清扫和空间统计在主机上运行；放在电脑自己共享文件夹中的内容由电脑清扫和校验（1.5.1），因为只有它能访问那个文件夹。
- **电脑的文件夹是私有的。** 所有者对它们拥有"完全控制"，并能看到真实文件夹；文件夹的授权和服务器上一样有效，但管理员的"完全控制"不适用，而且只有所有者能在主机的页面上授权（"浏览"或"备份"；自 1.5.1 起）；本机管理员什么都看不到。访问者看不到任何文件夹的电脑都是"未找到"。管理员在**个人电脑**页面上看到这些电脑：电脑名、所有者、主机、状态、版本、空间、最后联系时间；绝不显示文件夹或路径。
- **在页面上处理电脑是在它的主机上进行的。** 立即备份、取消和恢复由主机排队，在电脑下一次同步时到达电脑；组内的其他服务器只显示历史。恢复只根据目录库规划，并写入电脑报告的恢复文件夹之下。自 1.5.0 起，当前文件来自电脑，搜索使用电脑自己的 NTFS 索引，该索引默认开启，除非本人关闭。
- **接管。** 同一所有者的新电脑可以接管旧电脑的备份；所有文件夹会先被关闭，以免新电脑上空的文件夹被记录为"全部被删除"。
- **更新来自主机，而且只接受带签名的发布版本**（1.5.1，见 [0023](./0023-signed-releases.md)；1.4.0 和 1.5.0 接受主机的任何程序，但只通过 https）。主机提供它自己的程序；版本较旧的电脑会下载它，检查大小、SHA-256 和发布签名，像服务那样替换文件（0014），然后重新启动。同一版本在 6 小时内不会重试。
- **暂不使用快照。** 决定 3 要求使用 VSS；负责人于 2026-12-20 决定暂不使用：有 NTFS 索引就够了。安全软件曾结束创建快照的开发程序（client-plan.md 第 6 节）。电脑的备份和服务器一样直接读取文件当前的状态（0003），并跳过被程序锁定的文件。

## 考虑过的其他方案

- **单独的客户端程序。** 要构建、签名和更新两个程序；而服务器的程序已经有备份引擎、恢复和更新功能。
- **电脑作为完整的服务器，有自己的数据库账号。** 这会在个人电脑上保存数据库密码。
- **1.4.0 就通过 WebSocket 推送任务。** 实时浏览（1.5.0）需要它，备份不需要；每 15 秒同步一次，足以让"立即备份"在几秒内开始。
- **管理员能看到每台电脑的文件。** 被负责人否决。
- **恢复到主机，让本人自己复制文件。** 需要这些文件的地方是本人自己的电脑，而且主机会在另一个地方保存它们。

## 影响

- 主机承载其所有电脑的目录库，除非电脑使用自己的共享文件夹，还承载它们的内容；限制其大小的是账号的空间上限。
- 关机的电脑不会备份；它的任务会等待。
- 程序运行期间一直锁定的文件（例如邮件程序的邮箱文件），在它被锁定期间运行的备份会跳过它，并在任务中列出。
- 程序在电脑上需要管理员权限和 WebView2 Runtime；在交给其他人使用之前，还需要负责安全软件的人员同意，很可能还需要带有 Windows 认可证书的程序（0023 的签名是 TimeVault 自己的）。
- 使用不同的数据库账号时，每台服务器的账号都需要能读取主机创建的 `tv_pc_*` schema；目前还没有任何机制来设置（像现在这样全部使用同一个账号时，本来就有这个权限）。
