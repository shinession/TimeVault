# English

## Status

Accepted for 1.5.3 (2026-12-22). The project owner asked for it and answered the questions Q1 to Q9; the other decisions are the assistant's, made while building it, and are marked so.

## Context

Shares and NTFS permissions of the servers were set by hand in Windows Explorer and in Computer Management, folder by folder. That is slow and easy to get wrong, and the two servers do it differently: s1 gives rights to local groups (`IQA`, `SPC`, `SectionLeaderAbove`), s3 to a domain group (`CO\MES-PQE-Common`) and to single people. The owner asked to set them in TimeVault and have the program write them to Windows; TimeVault already runs with administrator rights on both servers. Until now TimeVault did not read NTFS permissions at all ([0013](./0013-per-folder-access-levels.md), [security.md](../security.md)).

## Decision

### What is left out (first, because it is not shown or not changed)

| Left out | Why | Who decided |
|---|---|---|
| The shares of Windows itself: `IPC$`, `ADMIN$`, `PRINT$`, `FAX$`, the drive shares (`C$`, `D$` ...), printer and device shares, temporary shares | They are not folders that people share; changing them can break remote administration. Hidden shares that people made (`01_Polymer$`) are listed. | Assistant |
| In the list of the folders in a folder: junctions and links, `System Volume Information`, `$RECYCLE.BIN`, and the folders beyond the first 1000 (the page says how many more there are) | A junction can lead out of the share; the others belong to Windows; a list of thousands helps nobody. A path that goes through a junction or `..` is answered "not found". | Assistant |
| The members of the groups of Windows itself (`BUILTIN\...`: Administrators, Users, Remote Desktop Users ...) | Shown, never changed or deleted: adding somebody to Administrators from a web page would make every TimeVault administrator account a key to the whole server. | Assistant |
| Entries that are neither "allow" nor "deny" (object or callback entries), and a folder without any list | Such a folder is shown with its entries but cannot be saved ("change it in Windows"): TimeVault could not write it back without losing something. A share without any list (everybody may do everything) can be given one. | Assistant |
| The entries a folder takes from the folder above | Shown under the folder's own, not changed there: they are changed at the folder they come from, or the folder stops taking them (decision 8). | Assistant (listed to the owner before building, no objection) |
| The permissions of the top of a drive (`E:\`), sharing a whole drive, sharing anything in the Windows folder | A change of a drive root would be passed on to every file of the drive. | Assistant |
| Changing the folder of a share, renaming a share or a group, changing the description of a group after it was made | Not asked for; remove and make again. | Assistant |
| A JSON API for these pages | Pages only in 1.5.3; an API can follow when a program needs it. | Assistant |

### What is managed

| # | Decision | Who decided |
|---|---|---|
| 1 | **Scope (Q1 B).** All disk shares of the server, also folders that TimeVault does not monitor. Shares can be made and removed. | Owner |
| 2 | **Who is given rights (Q2 A).** A permission can name a local group, a group of the domain or a single account. A page lists the local groups and changes their members. An employee ID that the user directory knows stands for `<domain of the computer>\<ID>` (the domain is read from Windows); anything else is asked of Windows as typed (`IQA`, `CO\MES-PQE-Common`, `Everyone`, `Authenticated Users`). | Owner |
| 3 | **Levels (Q3 A).** Read (Windows "Read & execute"), Modify and Full control, each for the folder, its subfolders and their files; for a share Read, Change and Full control. An entry that is none of these (for example SPC's "write and delete what is inside" on s1, or CREATOR OWNER) is shown as special and kept exactly as it is unless it is changed or taken away. "Deny" entries can be kept or taken away, not made or changed. | Owner (levels); assistant (deny) |
| 4 | **Windows is the only record (Q4 A).** Nothing is kept in the database: every page reads Windows again, and a change is written straight back. What is set in Explorer shows up here. A form remembers a digest of the list it was made from; when Windows has another list by then, nothing is written and the page shows what Windows has now (what was typed is not kept). | Owner (record); assistant (digest) |
| 5 | **Administrators only (Q5 A).** The `admin` accounts of the user directory and the local administrator; only on the server they run on: the group of servers does not pass these pages on, so s1's page manages s1 and s3's page manages s3. | Owner (who); assistant (this server only) |
| 6 | **Separate from TimeVault's own levels (Q6 A).** The levels of [0013](./0013-per-folder-access-levels.md) (who may see a monitored folder in TimeVault) and the Windows permissions are set apart; the share list names the monitored folders in each share. | Owner |
| 7 | **Share permissions (Q7 A).** A new share gives Authenticated Users full control and leaves the rest to NTFS. The share permissions of existing shares are shown and can be edited but are never changed by themselves; a share needs at least one entry that allows something. | Owner |
| 8 | **Folders below a share (Q8 B).** Every folder in a share can be opened and given permissions of its own. Switching "take the permissions of the folder above" off copies the entries it took into its own list, as Explorer does. | Owner (subfolders); assistant (copy) |
| 9 | **SYSTEM and Administrators keep full control.** They cannot be taken away or lowered on a folder; when a change would leave them without full control, an entry that gives it is added and recorded as `kept` in the audit log. TimeVault needs them to back the folder up and to change its permissions again. A folder that starts taking the permissions of the folder above again does not count on those for this. | Assistant (listed to the owner before building, no objection) |
| 10 | **Writing in the background, one at a time.** Windows passes a change of a folder on to every file below it, which takes minutes for a large folder. The change runs in the background; the request waits 3 seconds and otherwise says it is being written; the folder page shows it while it runs and the last result (also a failure, with Windows' text). One change is written at a time per server; another is refused until it has finished. The automatic update does not restart the service while a change is written, and no change starts while it waits to restart (`update.Drainers`). | Assistant |
| 11 | **Groups rather than people.** The pages explain that a group given a level once makes later changes quick (a member change rewrites nothing in the folder), and that a person gets a group's rights when they connect to the server again. TimeVault does not end the connections of a person: that would close their open files. | Assistant (listed to the owner before building, no objection) |
| 12 | **A new share.** The folder has to exist, or "Make the folder" is ticked: the new folder takes the permissions of the folder it is made in, like one made in Explorer, and is removed again when sharing fails. A name that ends with `$` is hidden. | Assistant |
| 13 | **Audit.** Eight actions: `share.create`, `share.update`, `share.delete`, `permission.request` (a folder change starts), `permission.finish` (written: the share and the path, how long it took, the result and Windows' text of a failure), `group.create`, `group.delete`, `group.member`. The others hold the lists before and after (`DOMAIN\name: level`); for a folder they are in `permission.request`. Their target types (`win_share`, `win_folder`, `win_group`) are shown to administrators only, on the Audit page and in the API (also those of the other servers of the group, which the Audit page reads like their other events), because they name folders of the server's disk and the people in them. | Assistant (that changes are audited was listed to the owner before building; the actions and who sees them while building) |
| 14 | **Names.** The name of a SID is kept for the life of the program; one that Windows could not give (a deleted account, an unreachable domain controller) is asked again after five minutes. A name that is not found here or in the domain, where a trusted domain could not be asked (Windows errors 1788 and 1789), is "unknown", with Windows' text. | Assistant |
| 15 | **No new dependency.** The calls are those of Windows itself (`netapi32` for shares and local groups, `GetNamedSecurityInfo`/`SetNamedSecurityInfo` for NTFS) through `golang.org/x/sys/windows`, which the project already uses; no PowerShell and no `icacls`. | Assistant |
| 16 | **Tests (Q9).** The pages are tested against a computer in memory (`winperm.Fake`); the calls to Windows are tested on the test's own temporary folder (reading names, groups and shares; writing NTFS permissions). Making and removing shares and local groups and changing members are not run on the development computer (Cortex watches such changes); the owner tests them by hand on s3 ([runbook.md](../runbook.md#windows-shares-and-permissions)). | Owner |
| 17 | **Version 1.5.3.** It also carries 1.5.2, which was not released. | Owner |

## Alternatives considered

- **Keep the wanted permissions in the database and sync them to Windows (Q4 B).** Two records that drift apart; a change in Explorer would be overwritten or would need a merge. Rejected by the owner.
- **One local group per folder and level, made by TimeVault (Q2 B).** Many groups that nobody named; s1 already has team groups. Rejected by the owner.
- **People written straight into the folder's list only (Q2 C).** Every change of a person rewrites the permissions of every file below the folder. Rejected by the owner; still possible for single people.
- **Let the people with Full control of a monitored folder change its Windows permissions (Q5 B).** A mistake can open a folder to everybody; rejected by the owner for now.
- **Derive TimeVault's Browse from Windows' Read (Q6 B).** Needs the members of groups, also of the domain, to be expanded; left for later.
- **Make every share give Authenticated Users full control.** Could widen what an existing share allows; only new shares get it.
- **PowerShell or `icacls`.** A process per call, text to parse, and the security software watches scripts that change permissions; the Windows calls do the same in the process.
- **Wait for the write in the request.** A large folder takes longer than the reverse proxy waits (300 s).

## Consequences

- An administrator shares a folder, gives groups and people levels and changes the members of groups on one page per server, and every change is in the audit log.
- Windows stays the place where the permissions are; Explorer and TimeVault can both be used, and a form that is out of date writes nothing.
- A change of the permissions of a large folder runs for minutes in the background; while it runs no other change is written on that server, and the service does not restart for an update. A change that is cut off (the computer stops) leaves the files below with the old permissions; saving the same change again finishes it.
- A member change takes effect when the person connects to the server again; until then they keep what they had.
- The groups of Windows itself are not changed here; Administrators is changed in Computer Management, as before.
- Each server is managed on its own page; there is no view of the shares of all servers together.
- What is not tested automatically: making and removing shares and local groups and changing members on a real Windows; the owner tests them by hand.

---

# 中文

## 状态

于 2026-12-22 在 1.5.3 中被接受。由项目负责人提出，并回答了 Q1 到 Q9；其余决定是助手在实现过程中做出的，下面都已注明。

## 背景

服务器的共享和 NTFS 权限一直在 Windows 资源管理器和计算机管理中逐个文件夹手动设置，又慢又容易出错，而且两台服务器的做法不一样：s1 把权限给本机组（`IQA`、`SPC`、`SectionLeaderAbove`），s3 给域组（`CO\MES-PQE-Common`）和个人。负责人要求在 TimeVault 里设置，由程序写入 Windows；TimeVault 在两台服务器上都已以管理员权限运行。到目前为止 TimeVault 完全不读取 NTFS 权限（[0013](./0013-per-folder-access-levels.md)、[security.md](../security.md)）。

## 决定

### 不显示或不修改的内容（放在最前面）

| 不包括 | 原因 | 决定者 |
|---|---|---|
| Windows 自己的共享：`IPC$`、`ADMIN$`、`PRINT$`、`FAX$`、磁盘共享（`C$`、`D$` ……）、打印机和设备共享、临时共享 | 它们不是人们共享的文件夹；修改它们可能破坏远程管理。人们自己建的隐藏共享（`01_Polymer$`）会列出。 | 助手 |
| 文件夹里的文件夹列表中：目录联接和链接、`System Volume Information`、`$RECYCLE.BIN`，以及前 1000 个之后的文件夹（页面会说明还有多少个） | 目录联接可能指向共享之外；其他几个属于 Windows；几千个的列表对谁都没用。经过目录联接或 `..` 的路径一律回答"找不到"。 | 助手 |
| Windows 自带组（`BUILTIN\...`：Administrators、Users、Remote Desktop Users ……）的成员 | 只显示，从不修改或删除：如果能在网页上把人加进 Administrators，每个 TimeVault 管理员账号都会成为整台服务器的钥匙。 | 助手 |
| 既不是"允许"也不是"拒绝"的条目（对象条目、回调条目），以及完全没有列表的文件夹 | 这样的文件夹会显示其条目，但不能保存（"请在 Windows 里修改"）：TimeVault 无法在不丢失内容的情况下写回。完全没有列表的共享（所有人都能做任何事）可以给它加上列表。 | 助手 |
| 文件夹从上级文件夹继承的条目 | 显示在本文件夹自己的条目下面，不在这里修改：要到它们所来自的文件夹去改，或者让本文件夹不再继承（决定 8）。 | 助手（动手前已列给负责人，未反对） |
| 磁盘根目录（`E:\`）的权限、共享整个磁盘、共享 Windows 文件夹里的任何内容 | 修改磁盘根目录会传到整个磁盘的每个文件。 | 助手 |
| 修改共享对应的文件夹、给共享或组改名、组建立后修改其描述 | 没有被要求；删除后重新建立即可。 | 助手 |
| 这些页面的 JSON API | 1.5.3 只有页面；以后有程序需要时再加 API。 | 助手 |

### 管理的内容

| # | 决定 | 决定者 |
|---|---|---|
| 1 | **范围（Q1 B）。** 服务器上所有磁盘共享，包括 TimeVault 没有监控的文件夹。可以新建和移除共享。 | 负责人 |
| 2 | **权限给谁（Q2 A）。** 权限可以指向本机组、域组或单个账号。有一个页面列出本机组并修改其成员。用户目录认识的工号代表 `<本机所在域>\<工号>`（域从 Windows 读取）；其他输入按原样交给 Windows 查找（`IQA`、`CO\MES-PQE-Common`、`Everyone`、`Authenticated Users`）。 | 负责人 |
| 3 | **级别（Q3 A）。** 读取（Windows 的"读取和执行"）、修改、完全控制，每个都作用于本文件夹、子文件夹及其中的文件；共享为读取、更改、完全控制。不属于这些级别的条目（例如 s1 上 SPC 的"写入并删除其中的内容"，或 CREATOR OWNER）显示为特殊，只要不修改或移除就原样保留。"拒绝"条目只能保留或移除，不能新建或修改。 | 负责人（级别）；助手（拒绝条目） |
| 4 | **以 Windows 为唯一记录（Q4 A）。** 数据库里什么都不存：每个页面都重新读取 Windows，修改直接写回。在资源管理器里设置的内容也会显示在这里。表单记住它所依据的列表的摘要；如果那时 Windows 的列表已经变了，就什么都不写，页面显示 Windows 现在的设置（已输入的内容不保留）。 | 负责人（记录）；助手（摘要） |
| 5 | **只有管理员（Q5 A）。** 用户目录中的 `admin` 账号和本地管理员；只管它们所在的服务器：服务器组不转发这些页面，所以 s1 的页面管 s1，s3 的页面管 s3。 | 负责人（谁）；助手（只管本服务器） |
| 6 | **与 TimeVault 自己的级别分开（Q6 A）。** [0013](./0013-per-folder-access-levels.md) 的级别（谁能在 TimeVault 里看到监控文件夹）和 Windows 权限分开设置；共享列表会写出每个共享里的监控文件夹。 | 负责人 |
| 7 | **共享权限（Q7 A）。** 新共享给 Authenticated Users 完全控制，其余交给 NTFS。现有共享的共享权限会显示并可以编辑，但不会被自动修改；共享至少要有一个允许某种操作的条目。 | 负责人 |
| 8 | **共享下面的文件夹（Q8 B）。** 共享里的每个文件夹都可以打开并单独设置权限。取消"继承上级文件夹的权限"时，会把继承来的条目复制成它自己的条目，和资源管理器一样。 | 负责人（子文件夹）；助手（复制） |
| 9 | **SYSTEM 和 Administrators 保留完全控制。** 在文件夹上不能移除或降低它们；如果某次修改会让它们失去完全控制，就加上一个给它们完全控制的条目，并在审计日志中记为 `kept`。TimeVault 需要它们来备份文件夹、以后再修改权限。重新开始继承上级文件夹权限的文件夹，不把上级的条目算在内。 | 助手（动手前已列给负责人，未反对） |
| 10 | **在后台写入，一次一个。** Windows 会把文件夹的修改传到下面的每个文件，大文件夹需要几分钟。修改在后台进行；请求等待 3 秒，否则提示正在写入；文件夹页面在写入期间会显示，并显示最近一次的结果（包括失败和 Windows 的原话）。每台服务器同时只写一个修改；另一个修改在它完成前被拒绝。自动更新在写入期间不重启服务，等待重启期间也不开始新的修改（`update.Drainers`）。 | 助手 |
| 11 | **优先用组，而不是个人。** 页面说明：给组设一次级别后，以后的修改很快（改成员不会重写文件夹里的任何东西）；某人要重新连接服务器后才有组的权限。TimeVault 不断开某人的连接：那会关闭对方打开的文件。 | 助手（动手前已列给负责人，未反对） |
| 12 | **新共享。** 文件夹必须已存在，或者勾选"文件夹不存在时新建"：新文件夹继承它所在文件夹的权限，和在资源管理器里新建的一样；如果共享失败，会再把它删掉。名称以 `$` 结尾的共享是隐藏的。 | 助手 |
| 13 | **审计。** 八种操作：`share.create`、`share.update`、`share.delete`、`permission.request`（开始修改文件夹）、`permission.finish`（已写入：共享和路径、用时、结果，以及失败时 Windows 的原话）、`group.create`、`group.delete`、`group.member`。其余各条都记录修改前后的列表（`域\名称: 级别`）；文件夹的列表记在 `permission.request` 中。它们的目标类型（`win_share`、`win_folder`、`win_group`）在审计页面和 API 中只对管理员显示（服务器组中其他服务器的这类事件也一样，审计页面像读取它们的其他事件那样读取），因为其中有服务器磁盘上的文件夹和其中的人。 | 助手（"每次修改都记入审计"在动手前已列给负责人；操作和可见范围在实现时决定） |
| 14 | **名称。** SID 的名称在程序运行期间一直保留；Windows 给不出名称的（已删除的账号、联系不上的域控制器）五分钟后再问。本机和域里都找不到、而某个受信任域又无法查询（Windows 错误 1788 和 1789）的名称，视为"不认识"，并附上 Windows 的原话。 | 助手 |
| 15 | **不加新依赖。** 用的是 Windows 自己的调用（共享和本机组用 `netapi32`，NTFS 用 `GetNamedSecurityInfo`/`SetNamedSecurityInfo`），通过项目已在使用的 `golang.org/x/sys/windows`；不用 PowerShell，也不用 `icacls`。 | 助手 |
| 16 | **测试（Q9）。** 页面用内存中的模拟电脑（`winperm.Fake`）测试；对 Windows 的调用在测试自己的临时文件夹上测试（读取名称、组和共享；写入 NTFS 权限）。新建和移除共享与本机组、修改成员，不在开发电脑上运行（Cortex 会监视这类修改）；由负责人在 s3 上手动测试（[runbook.md](../runbook.md#windows-共享与权限)）。 | 负责人 |
| 17 | **版本 1.5.3。** 其中也包含未发布的 1.5.2。 | 负责人 |

## 考虑过的其他方案

- **把想要的权限存在数据库里，再同步到 Windows（Q4 B）。** 两份记录会越来越不一致；在资源管理器里做的修改会被覆盖，或者需要合并。负责人否决。
- **由 TimeVault 为每个文件夹的每个级别建一个本机组（Q2 B）。** 会有很多没人起名的组；s1 已经有按团队划分的组。负责人否决。
- **只把个人直接写进文件夹的列表（Q2 C）。** 每改一个人都要重写文件夹下每个文件的权限。负责人否决；对个别人仍然可以这样做。
- **让监控文件夹的"完全控制"者修改它的 Windows 权限（Q5 B）。** 一次失误就可能把文件夹开放给所有人；负责人暂时否决。
- **由 Windows 的读取权限推出 TimeVault 的浏览权限（Q6 B）。** 需要展开组的成员，包括域组；留待以后。
- **让每个共享都给 Authenticated Users 完全控制。** 可能放宽现有共享的访问；只有新共享这样设置。
- **PowerShell 或 `icacls`。** 每次调用一个进程，要解析文本，而且安全软件会监视修改权限的脚本；直接调用 Windows 在本进程内就能做到同样的事。
- **在请求中等待写入完成。** 大文件夹需要的时间比反向代理等待的时间（300 秒）还长。

## 影响

- 管理员在每台服务器的一个页面上共享文件夹、给组和个人设置级别、修改组成员，每次修改都记入审计日志。
- 权限仍然保存在 Windows 里；资源管理器和 TimeVault 都可以用，过时的表单什么都不会写入。
- 修改大文件夹的权限会在后台进行几分钟；期间这台服务器不写入其他修改，服务也不会为更新而重启。被中断的修改（电脑停机）会让下面的文件保留旧权限；再保存一次同样的修改即可完成。
- 组成员的修改在对方重新连接服务器后生效；在那之前对方保留原有的权限。
- Windows 自带的组不在这里修改；Administrators 仍在计算机管理中修改。
- 每台服务器在自己的页面上管理；没有把所有服务器的共享放在一起的视图。
- 没有自动测试的部分：在真实 Windows 上新建和移除共享与本机组、修改成员；由负责人手动测试。
