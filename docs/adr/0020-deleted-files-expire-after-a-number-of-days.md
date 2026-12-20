# English

## Status

Accepted for 1.3.0 (2026-12-20). Extends [0010](./0010-version-limit-and-garbage-collection.md): it adds a second limit, by time, next to the limit of versions per file, and uses the same cleanup job, confirmation, sweep and audit record.

## Context

- The limit of versions per file (0010) never removes the newest versions of a file. A file that was deleted from the monitored folder gets no new version, so its backups stayed for good.
- On the two production servers every folder has a limit of 100 versions per file, and after one to five weeks the content that only deleted files needed was 13 GB on one and 373 GB on the other (most of it one folder that was put there and removed again).
- The owner wants the backups of files that were deleted more than half a year ago to be cleaned up automatically. Three questions were asked and answered: it is a setting of each monitored folder; the time counts from the deletion, not from the last backup of the file; and the folders that exist get 180 days with the upgrade.

## Decision

- **A setting per monitored folder: "Days deleted files are kept".** Stored in `sources.keep_deleted_days`, from 1 to 3650; empty (`NULL`) keeps them for good, and in the form and the API the value 0 means the same. Migration `0007` gives every folder that exists 180 days; the form for a new folder proposes 180; a folder that is added through the API without the field keeps deleted files for good, as it keeps every version.
- **When a file counts as deleted, and since when.** TimeVault does not know the moment at which somebody deleted a file, only the recovery point that no longer found it. The days count from the time of that point. The rule is applied with one sequence number: the newest committed recovery point that is older than the days (`expiryPointSQL`). What was already gone at that point, and has not come back since, goes.
- **What goes.** Every version of the file, also the ones that were only recorded as "not captured"; a deleted folder with everything in it; and the path itself (the row in `nodes`), so its name does not stay in the database. A file that came back keeps its whole history. The recovery points that showed a deleted version are marked `partial` in the same transaction.
- **What never goes.** Anything that was still there at that point: so every recovery point of the days that are kept stays exactly as it is. What a backup that has not finished wrote or closed counts as still there.
- **A wrong clock must not delete anything.** Both times come from the clock of the database. Only the recovery points before the first one that is not old enough count, so a single point that was dated years ago by a wrong clock does not make the points before it look old.
- **When it runs.** The scheduler looks when the service starts and then every 24 hours (after 10 minutes when a look failed), and queues a **version cleanup** job (`jobs.kind = 'prune'`) for each folder that has something to delete. A folder without anything gets no job. The job applies both limits of the folder: first the deleted files, then the versions per file. It takes turns with the other jobs of the folder as before. The cleanup inside a backup leaves deleted files alone. A folder that is switched off is cleaned up too.
- **Lowering the days needs confirmation** when that would delete backups at once, with the same tick and the same field (`confirm_prune`, HTTP 409 `prune_not_confirmed`) as lowering the versions; the message says how many deleted files and versions would go. Setting or lowering the days queues the cleanup at once. The preview and the deletion share the same SQL. While a cleanup of the folder runs the days cannot change (`prune_running`).
- **Audit.** The record `retention.prune` has `keep_deleted_days`, `expired_files`, `expired_versions` and `expired_folders`; `files`, `versions` and `points_partial` count both limits together. The actor of the daily cleanup is `scheduler`.
- **Servers of a group with different versions.** A server reads the folders of another one from that server's schema, which may not have the new column yet. The column is read through the row as JSON (`to_jsonb(sources) ->> 'keep_deleted_days'`), which gives NULL when there is no such column. The read contract stays 1.

## Alternatives considered

- **Count from the last backup of the file.** A file that had not changed for a year and was deleted by mistake yesterday would lose its backup at once.
- **One setting for the whole server.** Simpler, but a folder of temporary exports needs weeks and a folder of documents half a year.
- **Delete whole recovery points that are older than half a year.** It would also thin out the history of files that still exist, which nobody asked for, and a file that never changes has its only version in the oldest point.
- **Keep the last version of a deleted file for good.** The space of a deleted file is mostly that one version.
- **Do it inside each backup.** How long ago a file was deleted has nothing to do with the backup that just ran, and a folder without a schedule would never be cleaned up.
- **A trash from which an expired file can be brought back.** The days are that trash: until they are over the file can be restored from the Time Machine.

## Consequences

- After the days are over a deleted file cannot be restored, and the older recovery points of a busy folder all become **Partial** in time.
- A file that was moved or renamed is a deleted file at its old place, so its history under the old name goes after the days; its content stays as long as the file at the new place needs it. A file that a new exclude pattern leaves out counts as deleted too, because the backups no longer see it.
- A file that was replaced by a folder of the same name is not deleted in this sense: the path is still there. Its old versions fall under the limit of versions per file only.
- If a folder is emptied by mistake and nobody notices it within the days, its backups go.
- After the upgrade nothing is deleted until a deletion is 180 days old.

---

# 中文

## 状态

于 2026-12-20 在 1.3.0 中被接受。扩展 [0010](./0010-version-limit-and-garbage-collection.md)：在每个文件的版本数上限之外，增加第二个按时间的上限，并使用相同的清理任务、确认、清扫和审计记录。

## 背景

- 每个文件的版本数上限（0010）从不删除文件最新的那些版本。已从监控文件夹中删除的文件不会再有新版本，所以它的备份会永久保留。
- 两台生产服务器上的每个文件夹都设了每个文件 100 个版本的上限；运行一到五周之后，只有已删除文件还需要的内容，一台有 13 GB，另一台有 373 GB（大部分来自一个放进来又被删掉的文件夹）。
- 负责人希望自动清理删除已超过半年的文件的备份。提出的三个问题得到了答复：它是每个监控文件夹各自的设置；时间从删除时算起，而不是从该文件最后一次备份时算起；现有的文件夹在升级时设为 180 天。

## 决定

- **每个监控文件夹一项设置："已删除文件保留的天数"。** 存放在 `sources.keep_deleted_days` 中，为 1 到 3650；为空（`NULL`）表示永久保留，在表单和 API 中填 0 也是这个意思。迁移 `0007` 把现有的每个文件夹设为 180 天；添加新文件夹的表单默认填 180；通过 API 添加文件夹时如果没有这个字段，则永久保留已删除的文件，就像它保留每个版本一样。
- **文件何时算作已删除，从何时算起。** TimeVault 不知道某人删除文件的时刻，只知道哪个恢复点不再找到它。天数从那个恢复点的时间算起。这条规则归结为一个序号：早于这些天数的最新一个已提交恢复点（`expiryPointSQL`）。在那个恢复点时已经不在、此后也没有回来的内容会被删除。
- **会删除什么。** 该文件的每个版本，包括只记录为"未采集"的版本；已删除的文件夹及其中的全部内容；以及路径本身（`nodes` 中的行），所以它的名称不会留在数据库里。又回来的文件保留全部历史。曾经显示被删除版本的恢复点，会在同一个事务中被标记为 `partial`。
- **绝不删除什么。** 在那个恢复点时仍然存在的任何内容：因此保留天数以内的每个恢复点都原样不变。尚未完成的备份写入或关闭的内容，都按仍然存在处理。
- **时钟出错时不能误删。** 两个时间都取自数据库的时钟。只有在第一个"还不够旧"的恢复点之前的恢复点才算数，所以单独一个被错误时钟写成多年以前的恢复点，不会让它之前的恢复点看起来很旧。
- **何时运行。** 调度器在服务启动时检查一次，之后每 24 小时检查一次（检查失败时 10 分钟后再试），并为每个有内容要删除的文件夹排入一个**版本清理**任务（`jobs.kind = 'prune'`）。没有内容要删除的文件夹不会产生任务。该任务执行文件夹的两个上限：先处理已删除的文件，再处理每个文件的版本数。它和以前一样与该文件夹的其他任务轮流执行。备份内部的清理不处理已删除的文件。已停用的文件夹也会被清理。
- **调低天数需要确认**，只要它会立即删除备份；使用与调低版本数相同的勾选框和字段（`confirm_prune`，HTTP 409 `prune_not_confirmed`），提示会说明将删除多少个已删除的文件和多少个版本。设置或调低天数会立即排入清理任务。预览和删除使用同一段 SQL。该文件夹的清理正在运行时不能更改天数（`prune_running`）。
- **审计。** `retention.prune` 记录带有 `keep_deleted_days`、`expired_files`、`expired_versions` 和 `expired_folders`；`files`、`versions` 和 `points_partial` 是两个上限合计的数字。每天的清理以 `scheduler` 作为操作者。
- **组内服务器版本不同时。** 一台服务器从另一台服务器的 schema 中读取它的文件夹，而那个 schema 可能还没有这个新列。该列通过把整行转成 JSON 来读取（`to_jsonb(sources) ->> 'keep_deleted_days'`），没有这个列时得到 NULL。读取契约仍为 1。

## 考虑过的备选方案

- **从该文件最后一次备份时算起。** 一个一年没有变化、昨天被误删的文件，会立即失去它的备份。
- **整台服务器一个设置。** 更简单，但存放临时导出的文件夹只需要几周，而存放文档的文件夹需要半年。
- **删除早于半年的整个恢复点。** 这还会削减仍然存在的文件的历史，没有人提出这个要求；而且从不变化的文件，它唯一的版本就在最早的恢复点里。
- **永久保留已删除文件的最后一个版本。** 已删除文件占用的空间，大部分就是这一个版本。
- **在每次备份内部执行。** 文件是多久以前删除的，与刚刚运行的备份无关；而且没有计划的文件夹永远不会被清理。
- **设一个可以找回到期文件的回收站。** 这些天数就是回收站：到期之前，都可以从时间机器恢复该文件。

## 影响

- 天数到期之后，已删除的文件无法再恢复；变化频繁的文件夹，较早的恢复点久而久之都会变为**不完整**。
- 移动或改名的文件，在原来的位置是一个已删除的文件，所以它在旧名称下的历史会在到期后删除；只要新位置的文件还需要，它的内容就会保留。被新的排除规则排除的文件也算作已删除，因为备份不再看到它。
- 被同名文件夹取代的文件不属于这里所说的已删除：该路径仍然存在。它的旧版本只受每个文件的版本数上限约束。
- 如果某个文件夹被误清空，而且在这些天数内没有人发现，它的备份会被删除。
- 升级之后，在某次删除满 180 天之前，不会删除任何内容。
