# English

## Status

Accepted for 1.4.0 (2026-12-20). Extends [0002](./0002-content-addressed-repository.md), which stores one object per file: a large file can now be stored as a list of pieces. Used by the repositories of the clients on people's computers ([0021](./0021-clients-on-peoples-computers.md)); the repositories of the servers are not changed. It settles the "chunking" that the index of the decision records listed as not decided.

## Context

- A repository stores each version of a file whole, under the SHA-256 of its content (0002). A large file that changes a little, such as a mailbox file or a database of a program on a person's computer, is stored whole again with every change.
- For a computer the content goes over the network to the host, and every account has a limit of space. Storing large files in pieces was the owner's answer to the fourth question of the plan ("Large files? Storage in pieces first").

## Decision

- **Content-defined pieces.** `internal/chunk` cuts the content of a file into pieces whose borders follow from the content (the FastCDC way, with a gear hash): from 256 KiB to 4 MiB, 1 MiB on average. A change in the middle of a file changes the pieces around it only, also when bytes were inserted. The sizes and the table are part of what is stored: changing them stores every large file once more.
- **A list under the name of the file.** A file of 8 MiB or more (`ChunkThreshold`) is stored as a list under `lists/`, named like every object by the SHA-256 of the whole file, that names its pieces under `chunks/`, each by its own SHA-256. A smaller file stays one whole object. The catalog does not change: a version still names the SHA-256 of the file.
- **Readers do not need to know.** `Open`, `Stat`, `Check`, `Verify` and `Delete` take both forms; `Open` reads a list as one stream and can seek, so a restore of a large file can go on where it stopped.
- **Only a repository opened with `Options.Chunked`** stores in pieces: the repositories of the clients, on the host or in a shared folder of the computer. A repository that holds both forms works.
- **Deleting.** Deleting a list leaves its pieces; a marker (`chunks.dirty`) says that pieces may be there that no list names, and the sweep removes them while no backup of the repository runs. A piece that a list still names is never removed.
- **Over the network.** The computer asks which pieces the host lacks (`content/missing`), sends those (`content/piece`) and then the list (`content/list`); the host checks that every piece of a list is there before it takes it.

## Alternatives considered

- **Fixed-size pieces.** Simple, but one inserted byte moves every border after it, so nothing after a change is found again.
- **Packs (many small objects in one file).** Fewer files on the disk, but a pack has to be rewritten or compacted when objects go; not needed for the sizes of one computer.
- **Pieces for the servers too.** Their repositories hold terabytes in the current format; they would need a migration and gain little, since their large files change seldom.
- **Pieces from a smaller size.** More lists and more files on the disk for files that are cheap to store whole.

## Consequences

- A new version of a large file stores only the pieces that changed, and only those go over the network.
- A repository of a client has more files (one per piece); the sweep has to look for pieces that no list names.
- A file that is stored whole and later in pieces (or the other way) is still one object to the catalog; its content is found by the same name.

---

# 中文

## 状态

于 2026-12-20 在 1.4.0 中被接受。扩展 [0002](./0002-content-addressed-repository.md)：0002 为每个文件存储一个对象，现在大文件可以存储为分块的列表。由人们电脑上的客户端的仓库使用（[0021](./0021-clients-on-peoples-computers.md)）；服务器的仓库没有变化。它解决了决策记录索引中列为"尚未决定"的分块问题。

## 背景

- 仓库按内容的 SHA-256 完整地存储文件的每个版本（0002）。一个只改动一点的大文件，例如个人电脑上的邮箱文件或程序的数据库，每次改动都要再完整存储一次。
- 对电脑来说，内容要通过网络发送到主机，而且每个账号都有空间上限。大文件分块存储是负责人对计划中第四个问题（"大文件？先实现分块存储"）的回答。

## 决定

- **按内容切分的分块。** `internal/chunk` 把文件内容切成块，块的边界由内容本身决定（FastCDC 方式，使用 gear 哈希）：256 KiB 到 4 MiB，平均 1 MiB。文件中间的改动只会改变它附近的块，插入字节时也是如此。块的大小和哈希表是存储格式的一部分：修改它们会让每个大文件再存储一次。
- **以文件名称命名的列表。** 8 MiB 及以上的文件（`ChunkThreshold`）存储为 `lists/` 下的一个列表，它和每个对象一样以整个文件的 SHA-256 命名，并列出 `chunks/` 下的各个块，每个块以自己的 SHA-256 命名。较小的文件仍然是一个完整的对象。目录库没有变化：一个版本仍然记录文件的 SHA-256。
- **读取方不需要知道。** `Open`、`Stat`、`Check`、`Verify` 和 `Delete` 都能处理两种形式；`Open` 把列表作为一个流读取并支持定位，所以大文件的恢复可以从中断处继续。
- **只有以 `Options.Chunked` 打开的仓库**才分块存储：客户端的仓库，在主机上或在电脑的共享文件夹中。同时包含两种形式的仓库也能正常工作。
- **删除。** 删除列表时会留下它的块；一个标记（`chunks.dirty`）表示可能存在不再被任何列表引用的块，清扫会在该仓库没有备份运行时删除它们。仍被列表引用的块永远不会被删除。
- **通过网络。** 电脑先询问主机缺少哪些块（`content/missing`），发送这些块（`content/piece`），然后发送列表（`content/list`）；主机在接受列表之前会检查列表中的每个块都已存在。

## 考虑过的其他方案

- **固定大小的分块。** 简单，但插入一个字节会移动其后的所有边界，所以改动之后的内容都无法再找回。
- **打包（把许多小对象放进一个文件）。** 磁盘上的文件更少，但对象被删除时需要重写或压缩包文件；对一台电脑的数据量来说没有必要。
- **服务器也使用分块。** 它们的仓库以现有格式保存了数 TB 的数据；需要迁移，而收益很小，因为它们的大文件很少变化。
- **从更小的大小开始分块。** 对完整存储成本很低的文件，会产生更多列表和更多磁盘文件。

## 影响

- 大文件的新版本只存储改变了的块，也只有这些块通过网络发送。
- 客户端的仓库有更多文件（每个块一个）；清扫需要查找不再被任何列表引用的块。
- 一个先完整存储、后来分块存储的文件（或者反过来），在目录库看来仍然是同一个对象；它的内容用同一个名称找到。
