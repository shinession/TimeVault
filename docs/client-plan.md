# English

# The client for people's computers: plan and state of the work

## 1. State on 2026-12-20: 1.5.1, after a review on the first computer

**Newest:** version 1.5.1 repairs what a review of 1.5.0 found (section 3.9). It was made and tested on the first computer; what follows below is the state of 1.5.0 as it was written at the second one.

The work was paused on 2026-12-20 and goes on at another computer, because the security software of the first one ended the programs twice while tests ran (section 6). It starts from version 1.3.0 (commit `1d260ef`).

On the second computer (no Cortex XDR) the whole suite was run on the same day; the results are in section 4. Step 1 of section 5 is done, the test of step 2 for the restore that only plans is written, step 3, the register of the clients, is built (sections 3.2 and 4), and the first six parts of step 4: a client can sign in to its host, report that it is there, choose where its content is, keep the list of its folders, run its backup jobs while the host holds the lock of the folder and watches the job, write its recovery points through the catalog that the host keeps, and send its content to the host within the limit of space of its account; and the host deletes what the limits of the folders no longer keep and sweeps the content of its clients (section 3.4); then the rest of step 4 (single sign-on of a computer, the restore jobs that the computer runs, the cancel of a job from the pages) and step 5, the pages (section 3.3); then step 6, the program on the computer: its work (sync, jobs, schedule, update from the host), its settings, its sign-in, its rights, its icon and its window (section 3.7). At the level of the protocol a computer can make real backups and restores, with its content on the host or in its own shared folder; tests do it with the real engine and the real restore.

- **The client has not run on a real computer yet.** The program, its window and its work are built and tested against a real host in tests, but it needs administrator rights, and the computer it was written on runs nothing with them without a person saying yes; the window was tried in a browser with stand-ins (section 4). Versions 1.4.0 and 1.5.0 are complete in the code and the documents (step 7 and 3.8); the resource file of the program (the version in the file properties) was regenerated for 1.5.0 with `go generate ./cmd/timevault-server`, after the owner allowed the download of `go-winres` from the Go module proxy.
- **What exists is the ground floor:** storing large files in pieces, snapshots of a volume, an engine and a restore that no longer depend on a local database and a local repository, the register of the clients, at the host the sign-in, the presence, the setup, the folders, the jobs, the catalog and the content of a client, and the first part of the client (`internal/client`: the connection, the catalog and the repository over HTTP, the reports, the download). Section 4 lists it file by file, with what was tested.
- **A server behaves as before** unless `TIMEVAULT_CLIENT_ROOT` is set. A server applies the migration of the register version 3 when it starts (section 3.2); the migrations of a server's own schema are unchanged.
- Committed and pushed on the branch `client-wip`: the ground floor as `0c0a185`, the register of the clients as `dc5329a`, the first part of step 4 as `c50a324`, the second part (setup and folders) as `a39d38e`, the third part (the jobs) as `0c36811`, the fourth part (the catalog over HTTP) as `736516d`, the fifth part (the content) as `b864e88`, the sixth part (the maintenance) as `db58111`, the rest of step 4 and step 5 (the pages) as `f838622`, step 6 (the program on the computer) as `000b7b1`, step 7 (the run of the real programs, its fixes, the documents and version 1.4.0) as `84e3c44`, version 1.5.0 as `c563fa3`, then the resource file (`928545f`), the index on by default without snapshots (`9100387`) and the probe of the index; on 2026-12-20 the owner had the branch put on `main`, a fast-forward from 1.3.0 (`1d260ef`).

Everything in sections 2 and 3 is a decision or a plan, not a description of something that runs, unless section 4 says so.

## 2. What was decided

The wish: a client like the one of MailLens. The files of a person's computer are backed up to a server that can be chosen, people browse them on the pages of that server, the client is a member of the group of servers, and live data is asked over an API or a WebSocket.

| # | Question | Decision of the owner |
|---|---|---|
| 1 | May administrators see the files of a client? | **No.** They see the state and the space used, unless the person gives them access. |
| 2 | Where does a restore go? | To the **person's own computer**; the folder there can be chosen. A new computer can take over the backups of the old one. |
| 3 | With which rights does the client run? | As **local administrator, with VSS**, so that files in use are backed up. Without local administrator rights it ends with a message. **Changed on 2026-12-20:** no VSS snapshots for now; the NTFS index is enough, and it is on by default on the computers as on the servers. |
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

### 3.2 Register (schema `timevault_cluster`), migration `migrations/cluster/0003_clients.sql` (written, section 4)

- `servers` gets `kind` (`server` or `client`), `host`, `owner`, `owner_name`, `computer`, `machine` (a hash), `storage` (`server` or `folder`), `storage_path`, `used_bytes`.
- `client_accounts`: the allowed accounts and their limit. `client_tokens`: the SHA-256 of each sign-in, the client, the account, the computer, when it was made and last used.
- **The row of a client reports read contract 2.** Servers up to 1.3.0 know contract 1 only, show such a row as "version not compatible" and do not read it. With contract 1 they would show the files of the client to every administrator, against decision 1.

As built:

- **The register refuses a client row that a server of 1.3.0 would read:** the check `servers_client_ck` wants contract 2 or higher, a host, an owner and a machine hash (64 hex digits) for every row of kind `client`, and a shared folder exactly when `storage` is `folder`. One computer is one client (unique index on `machine`).
- **The limit of space is per account, for all of its computers together** (`client_accounts.quota_bytes`, 200 GiB by default, `cluster.DefaultQuota`); what is used is the sum of `used_bytes` of its clients. Taking an account out of `client_accounts` ends its sign-ins (foreign key with cascade) and leaves its clients and their history; taking a client out of `servers` (`timevault-server cluster remove <name>`) ends the sign-ins of that client.
- **In Go the clients are `PC`** (`internal/cluster/clients.go`), because `Client` is already the caller of the server-to-server API; their schemas are `tv_pc_<name>` too. The functions: `AddPC` (the name from the computer with `PCName`, then `-2` to `-99` when the name or the schema is taken), `PC`, `PCOfMachine`, `PCs`, `PCHeartbeat` (the host reports for a client), `AllowAccount`, `DisallowAccount`, `Account`, `Accounts`, `IssueToken`, `Authenticate` (writes the time of use at most once a minute), `RevokeToken`, `RevokePCTokens`, `TakeOver` (in one transaction: the sign-ins of the old computer end, the client gets the new computer, a new sign-in is made), and `MachineHash`.
- **`Registry.List` leaves the clients out** once the register has version 3, so the Servers page, the folder lists and the readers of this version do not show or read them. They come back in step 5, with the rules of 3.3. Even without that, a server of this version would show a client row as "version not compatible", because it reads contract 1 only.
- **A server applies the migration when it starts**, as it does with the other migrations of the register, if its account may change the register; otherwise `timevault-server cluster upgrade`. The migration only adds, so servers of 1.1.0 to 1.3.0 keep working with the register, and still register servers in it.
- **`host` is not a foreign key**, so that `cluster remove` of a server (also of 1.3.0) is never refused. Removing a host leaves its clients without a host; the host side (step 4) has to deal with that.
- **Seen from 1.3.0:** until those servers are updated, their Servers page and `cluster list` list each client by its name (made from the name of the computer) as "version not compatible". They do not read its schema.
- **What a host needs in the register**, besides the grants of a server (runbook): `GRANT SELECT, INSERT ON timevault_cluster.servers`; `GRANT UPDATE (version, contract, repository_id, repository_root, restore_root, restore_display_root, last_seen, api_url, public_key, api, computer, machine, used_bytes, storage, storage_path) ON timevault_cluster.servers`; `GRANT SELECT, INSERT, UPDATE, DELETE ON timevault_cluster.client_accounts, timevault_cluster.client_tokens`. A test acts with exactly these grants. They do not let a host change the owner, the host or the kind of a row, or delete a row. But `INSERT` cannot be limited to rows of clients without row-level security, as with the other rows of the register (ADR 0019).

### 3.3 Who sees what

- The folders of a client are private: the owner of the register has Full and sees the real paths; the grants of a folder work as before; being an administrator gives nothing. This concerns folders, jobs and the audit log, also in the API.
- Administrators get a list of the clients with computer, owner, state, version and space, and the list of allowed accounts.
- The places to change are `levelAt`, `restrictTo`, `physicalAt` and every use of `isAdmin` in `internal/server`.

As built (step 5):

- **The register gives the clients as entries of the group** (`cluster.Group.Clients`, with `Entry.Client`), and `Group.Reader` finds a client by its name, so the pages read its history from its schema through a read pool, as for another server. `Registry.List` and the Servers page stay with the servers.
- **`levelAt`** for a folder of a client: the owner (a company account with the employee ID of the owner) has `full`; the grants of the folder work as everywhere, with the administrator's reach taken away; the local administrator and a service without sign-in have nothing. **`physicalAt`** (the real folders, and the jobs and audit events that belong to no folder): the owner only. `restrictTo` and the viewer follow from that, so the Backups, job, Time Machine, versions and Audit pages and the API show the folders of a computer, its jobs and its audit events to its owner and to whom a folder is shared with, and nothing to anybody else.
- **A computer of which the visitor may see no folder is "not found"** wherever a page or the API is asked for it by name (`reachVisible`), and the folder selector lists the computers of which the visitor may see a folder, without a word about the others. A computer has a tab only on its own pages. Tests: the owner sees the folder with its real folder and full control; an administrator, another person, the local administrator and a guest get 404 and do not see the name; a grant to another person shows the folder with Browse and without the real folder, and still nothing to an administrator.
- **Working on the folders of a computer** from the pages and the API is done **on its host** (`actions.go`): back up now (`/backups/run`, `POST /api/v1/backups`), cancel (`/jobs/{id}/cancel`), restore preview and start (`/restore/preview`, `/restore/start`, `POST /api/v1/restores/preview`, `POST /api/v1/restores`), with the `server` parameter naming the computer. They go through `internal/host` (`StartBackupAs`, `CancelJob`, `PreviewRestore`, `StartRestore`) and reach the computer when it next asks. On another server the folders of a computer show their history only, as the folders of another server (`errOtherServer`). The Backups, Time Machine, versions, restore and job pages offer the buttons on the host (`Page.ScopeActs`) and carry the computer in their forms; a restore is offered once the computer said where its restores go.
- **The page of the administrators** `/clients` (`pages_clients.go`, in the navigation as **Computers** for administrators in a group whose register has the clients): the computers with their computer, owner, host, state, version, space and when they were last heard of, never their folders or paths; the allowed accounts with their computers, space, limit and who allowed them; a form to allow an account or change its limit (in GiB; empty keeps the limit, a new account gets 200), and a button to take one away (its sign-ins end, its computers and their backups stay). The employee ID must be an active account of the user directory. API: `GET /api/v1/clients`, `POST /api/v1/client-accounts` (`employee_id`, `quota_gib`), `DELETE /api/v1/client-accounts/{id}`. Each change is in the audit trail of the server as `client.account`.
- Not yet: changing the settings of a folder of a computer, and who it is shared with, from the pages (the computer does it, `sources/update`; sharing has no way in yet); a verification of the folders of a computer; the live view and the search of a computer (1.5.0). With separate database accounts, the account of every server needs the right to read the schemas `tv_pc_*` that a host makes; that is not set up by anything yet (with one account for all, as the owner chose, it is given).

### 3.4 Protocol (below `/api/client/v1/`)

- `hello`, `signin`, `sso/start`, `sso/poll`, `revoke`, `setup`, `sync`, `sources`, `jobs/start`, `jobs/{id}/claim`, `jobs/{id}/report`, `jobs/{id}/finish`, `jobs/{id}/catalog/{op}`, `jobs/{id}/content/...`, and the program for the update of the client.
- In 1.4.0 the client asks with `sync` every 10 to 20 seconds. That shows that it is there, and brings queued jobs, so a request made on the page reaches it within that time.
- **The host keeps the source lock and the gate of the sweep for a job of a client** while it runs. Without a report for 2 minutes the job is failed and its unfinished recovery point removed.
- `children` sends a part of the tree ahead, so that a scan of 100,000 folders does not need 100,000 requests. `walk` is a stream of lines.
- Content: ask what is missing, upload only that. Downloads take `Range`, so a broken restore of a large file goes on where it stopped. More than the limit is refused with `507` (`quota`), too little disk space with `507` (`no_space`).
- The requests of the client need to be outside the limit of 1 MiB that `Server.Handler` puts on every body, and downloads need a longer write deadline.

As built so far (first part of step 4):

- **A server is a host when `TIMEVAULT_CLIENT_ROOT` is set in `.env`** and it is in the register of the servers. It is a folder, like the repository and the restore folder, so it is in `.env` and not a Site setting; it must not be inside or contain either of them. Each client whose content is on the host gets a repository folder `<TIMEVAULT_CLIENT_ROOT>\<name>` (stored in pieces). Without the register, or with a register the account of the server cannot upgrade, the log says so and the server runs without clients.
- **The protocol is `internal/clientapi`**, shared by the host and the future client: `POST /api/client/v1/hello`, `signin`, `sync`, `revoke`, `setup`, `sources`, `sources/add`, `sources/update`, `jobs/start`, `jobs/claim`, `jobs/report`, `jobs/finish` and the calls of the catalog below `catalog/` and of the content below `content/`, JSON in and out (but the content itself), the error as `{"key", "message"}`. A body must be sent as `application/json`, so a web page cannot send one without the browser asking first; the host never answers that question. After the sign-in the client carries its token as `Authorization: Bearer`. The other calls of the list above are not built yet; the limit of 1 MiB is still the one of every request.
- **`signin`** checks the account and its password like the login page, with the same limits on attempts, and writes the same audit events (`auth.login`, `auth.login_failed`) with `"method": "client"`. The local administrator is refused: it is not a company account. Then `internal/host` decides:
  - The register knows the computer (by its machine hash): the same client again, with a new sign-in. A computer that is the client of another account is refused (`machine_taken`). A client of another host is refused (`other_host`); moving a client to another host is not part of 1.4.0.
  - `take_over` names a client of the same account: every folder of that client is switched off in its schema first, then the register gives the client to the new computer and the old sign-in ends (3.6). A name of another account's client, or one that does not exist, is answered the same way (`not_owner`), so that names cannot be tried out.
  - Otherwise a new client: its row in the register (`AddPC`), its schema `tv_pc_<name>` with the catalog of this version (the same migrations as a server), and its repository folder. All of that is made again when it is missing, at every sign-in.
- **`sync`** records that the client is there (version, name of the computer, restore folder) and answers the interval (15 seconds) and the limit of space of the account with what its clients use. **`revoke`** ends the sign-in it carries (audit event `auth.logout`).
- **`setup`** chooses where the content of the client is: `server` (its repository folder on the host, the default of a new client) or `folder` with a shared folder `\\server\share\folder` that the client writes and reads itself. It can change only while the schema of the client has no recovery point, of any state (`storage_fixed`); the register then names the new place as the repository of the client. The change is in the audit trail of the client as `site.update`.
- **`sources`, `sources/add`, `sources/update`** keep the folders of the client in its own schema, with the rules of a server's folders (name, exclude patterns, schedule, limits) through `backup.PrepareRemoteSource`. The host cannot look at the disk of the computer, so it checks the folder as a path only: an absolute path on a drive (no network share), not overlapping another folder of the computer or its restore folder (as `sync` reported it), compared as written; the client is to check on its disk that the folder is there and to follow its junctions. An update sends every setting, as the form of a server does: a limit or a schedule left out is none. The folder itself can change only before its first backup. **Lowering a limit** (a lower number, or a limit on a folder that had none) deletes versions, so it needs `confirm_prune` (`limit_lowered` otherwise), as a server asks for it; what the lower limit no longer keeps is deleted right after, in the background (see the maintenance below). There is no access list for a client's folder: the folders are the owner's (3.3). Creating and changing a folder are in the audit trail of the client (`source.create`, `source.update`), not in the one of the host.
- **The jobs** (`internal/host/jobs.go`). A job of a client is a row of `jobs` in the schema of the client, as on a server, so the pages can show it the same way; the computer runs it. Only backups for now: a restore and the verification of a client's own shared folder come with the catalog and the content.
  - `jobs/start` queues a backup of a folder that is on (`source_off` otherwise), with the parameters a server writes (`source_id`, `rehash`, `scheduled`); a folder that has one queued or running gets that one back. The audit trail of the client gets `backup.request`.
  - `sync` answers the queued jobs, oldest first (at most 20 at a time).
  - `jobs/claim` gives a queued job to the computer: the host takes the **source lock** of the folder in the schema of the client and, when the content is on the host, the shared side of the **gate of the sweep** of the client's repository (`backup.Gate`, the gate of the engine, now exported; `Host.SweepGate` is what a sweep of the client will take alone, which no code does yet). It never waits: a lock or a gate that is taken, or another job of the computer that runs, is `busy`, and the computer asks again with its next `sync`. **A computer runs one job at a time.** A job of a folder that was switched off meanwhile (for example by a take-over) is canceled. The answer has the folder and `report_within` (120 seconds).
  - `jobs/report` records the phase, the progress (which must be the `backup.Progress` of the engine) and at most 100 lines of the log, and that the computer is still there.
  - `jobs/finish` says how the job ended: `succeeded` with the recovery point it committed (a committed point of its folder, newer than the newest one when it was claimed), `unchanged` (nothing new: the job is forgotten, as on a server), `failed` with the reason, or `canceled`. A point that the job left unfinished is marked failed (aborted when canceled or unchanged) and what it wrote is removed, the run is recorded on the folder, the audit trail of the client gets `backup.finish` with the duration, and the lock and the gate are given back.
  - **A job that is not reported for 2 minutes** is ended as failed in the same way by the host (`Host.Run`, every 15 seconds), and the next report or finish is answered `job_not_running`, so the computer stops. A host that stops ends the jobs it runs. The time of the last report is kept in memory next to the lock, not in the database: both end with the process. **The first time a process of the host uses the schema of a client**, a job still marked running there belongs to a process that ended without a word: it is marked failed and its unfinished points are aborted.
  - Not yet: the deletion of old versions after a backup (the host does it with the daily maintenance), the cancel of a client's job from the pages (step 5), and the time limit for a job that stays queued.
  - The plan had `jobs/{id}/claim` and so on; the number of the job is in the body instead, like every other value of a call.
- **The catalog over HTTP** (`internal/host/catalog.go`, `internal/client`). The backup engine on the computer works on `backup.Catalog`; there it is `client.Catalog`, whose operations are the calls `catalog/source`, `latest`, `point`, `root`, `children`, `walk`, `begin`, `apply`, `commit`, `fail` and `discard`, each naming the job. The host runs them on the schema of the client with the source lock it holds for the job (`client.Catalog.LockSource` asks nothing: its `Unlock` does nothing), and answers only for the folder of that job.
  - **The host checks what the catalog of a process trusts:** a node is one of the folder of the job; `apply` writes into the point that the job builds and with the previous point that `begin` gave, and every name is usable and appears once, every changed or deleted entry is the open version of a node directly below the folder (and says rightly whether it was a folder), an added name has no open version there, a file that was read has its SHA-256, an object is a SHA-256 and a size; `commit`, `fail` and `discard` name the point the job builds, and a commit has its counts and a manifest of 32 bytes. One `begin` per job. `jobs/finish` with `succeeded` must name the point that `catalog/commit` committed.
  - **Every call of the catalog is a sign of life** for the limit of 2 minutes. The writes and the short reads hold the job's mutex while they run, so that a finish, the limit or another write never comes in between; `children` and `walk` only count themselves, and the end of the job waits for them before it gives the lock back.
  - **`walk` streams JSON lines**, ended by an `end` line; a walk without it was cut off, and the client says so. **`catalog/` calls may have bodies of 32 MiB**, the others keep 1 MiB; the client sends the changes of a folder in parts of at most 5,000, which is safe because nothing of a point is visible before its commit and a failed point is cleaned up whole.
  - The catalog's own structures (`catalog.Entry`, `Change`, `Point`, `Stats` and so on) travel as they are, as in the server-to-server API: both sides run this program, and a change to them that is not additive raises the version of the protocol.
  - **`client.JobReporter`** is the `backup.Reporter` of a job: it sends the phase, the progress and the lines of the log every 5 seconds, when 100 lines wait, and at the end; it makes control characters spaces and cuts long lines as the host wants them.
  - Not yet: `children` sending a part of the tree ahead (one call per folder for now, so a scan of 100,000 folders makes 100,000 calls), the verification of a recovery point whose content is in the client's own folder (it needs `ComputeManifest` and `SetVerification` over HTTP), and a check by the host that the manifest of a commit matches the catalog (a server does not check it at the commit either; a verification does).
- **The content** (`internal/host/content.go`, `client.Repository`), for a client whose content is on the host. The engine on the computer stores content through `backup.Repository`; there it is `client.Repository`, which does what `repository.Store.Put` of a repository with pieces does: a file smaller than 8 MiB is sent whole if the host does not have it (`content/missing`, then `content/object`); a larger one is cut by `internal/chunk`, its pieces are asked about 16 at a time and only the missing ones are sent (`content/piece`), then its list in the encoding of the repository (`content/list`). So a new version of a large file sends only the pieces that changed; a test changes a few bytes in a file of 9 MiB and sends less than 6 MiB.
  - The host stores with `PutBytes`, `PutChunk` and `PutList` of the repository of the client, which check every hash; a list needs all its pieces (`missing`). **Content is taken only for a job that the computer runs**, while the host holds the gate of the sweep; every upload is a sign of life, uploads run side by side (the engine reads several files at a time), and the end of the job waits for them. `content/object`, `piece` and `list` take the bytes as `application/octet-stream` with `job` and `hash` in the query string, bodies of up to 8 MiB, 4 MiB and 160 MiB, and 10 minutes to read them.
  - **The limit of space:** what is stored is added to `used_bytes` of the client at once, in the register (`cluster.AddPCUsage`, an increment, so two uploads at the same time are both counted); a report of the host no longer sets it (`PCReport.UsedBytes` became a pointer: nil keeps). New content beyond the limit of the account (all its computers together) is refused with `507` `quota`, and content that would leave the disk of the clients with less than 1 GiB free (`host.Options.MinFree`) with `507` `no_space`; content that is there already costs nothing. A backup that meets it fails and says so. `content/health` (the engine asks before a backup) is not OK when not one more byte fits.
  - `client.Repository` remembers what it stored or found during the job, so the check of the engine before the commit asks the host only for the rest (`content/stat`); that is safe because nothing is deleted while the host holds the gate. `content/barrier` makes the stored content durable before the commit.
  - **`content/download`** sends an object (a file stored in pieces is read as one) with `Range`, without a running job (the content is the computer's own); the write deadline is moved on with every write, so a large file is not cut off. `client.Conn.Download` reads from a given byte on.
  - Not yet: the restore jobs that will use the download.
- **The maintenance** (`internal/host/maintain.go`): retention runs on the host (3.5).
  - **After a backup** that committed its point, the version limit of the folder is applied to the files that the backup changed (`PruneVersions` with `SinceSeq`), under the lock the host still holds for the job, as `pruneAfterBackup` of a server does; when versions went, their content is swept in the background once the lock and the gate are given back.
  - **Every 6 hours** (the first time one minute after the start; `Host.Maintain`, from `Host.Run`) and **right after a lower limit** (in the background), for each client of this host and each of its folders: what was deleted longer ago than the folder keeps it (`ExpireDeleted`) and the versions beyond its limit (`PruneVersions` of the whole folder) are deleted, under the source lock; it looks first, without the lock (`PreviewExpired`, `PreviewPrune`), and does nothing when nothing is to go. A folder whose backup runs is left for the next time.
  - For a client whose content is on the host, the content that no version refers to any more is swept (`SweepObjects` and the loose pieces), with the gate of the client held alone, so that the computer cannot store anything meanwhile (a client that backs up is left for the next time; a long sweep gives the gate back between its rounds); then **the space of the client is counted again** from its repository (`Usage`) and written to the register, which takes back what was deleted.
  - Deletions and sweeps are in the audit trail of the client as `retention.prune` by `scheduler`, as on a server. `Host.Close` stops the work in the background.
  - Not yet: the deletion of the content of a client whose content is in its own shared folder (the host prunes its catalog, but only the computer reaches the folder: a job for the computer is needed), and a verification of the content of the clients.
- **Single sign-on of a computer:** `sso/start` gives the address of the sign-on page (the program opens it in the browser of the person), and `sso/poll` says how it went, with the checks of the login page (`ssoResolve`, shared with it: the addresses, the result, the account); when it succeeded the computer is signed in as with `signin`, and the audit trail says `client_sso`. Without single sign-on on the host: `sso_off`.
- **Restore jobs:** the pages plan a restore onto the computer from the catalog alone (`restore.Config.Remote`, with the restore folder that the computer reported) and queue it with the parameters a server writes; a restore that replaces files needs its confirmation whatever the plan says, because the plan cannot see the destination. `sync` offers it with its request, `jobs/claim` takes the source lock (no gate: a restore stores nothing), and the computer runs `restore.Manager.Execute` with `client.NewRestorer`: the catalog over HTTP (`catalog/resolve`, `catalog/sources` for the check of its restore folder) and the content from `client.Repository.Open`, which reads with `Range` and goes on where it stopped. It sends the outcome of the items (`jobs/items`, 1,000 at a time) and finishes with what it did; the audit trail gets `restore.finish`. A restore may only read the catalog and the content.
- **Cancel from the pages:** a queued job of a computer is canceled at once; a running one is marked, and the answer to the next `jobs/report` says `cancel` (`client.JobReporter.Canceled`), so the computer stops it and finishes it as canceled.
- **The host keeps a pool of at most 3 connections for each client used since it started** (one is held by the source lock while a job runs); pgxpool closes a connection that has been idle for 30 minutes. `max_connections` of the database has to allow for that.
- **The host needs the right to make schemas** in the database (`CREATE` on the database) besides the grants of 3.2.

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

As built (step 6; MailLens was not on the second computer, so nothing was taken over from it; the window library is `github.com/jchv/go-webview2`, which another program of the owner uses, pure Go):

- **Which program:** `timevault-server.exe` itself. `timevault-server client [--background]` runs the client, and so does the program started without a command when it finds no setting of a server at all (no `TIMEVAULT_*` variable, no `.env` in the working folder or next to it). A console that Windows opened for it alone is closed.
- **Rights:** started without administrator rights by a member of the local administrators, it asks Windows to start it again with them; for anybody else, a message in both languages and the end. A second start finds the running program by the window of its icon and asks it to open its window, without asking for rights (the icon accepts that message from a program without them). One program per computer (`Global\TimeVault-Client`); a program that replaced itself waits for the old one to end.
- **Data:** `%ProgramData%\TimeVault\Client`, which only the system and the administrators may open: `client.json` (the settings; keys it does not know are kept), `client.log` (kept as `client.log.old` from 5 MB on), and the data of WebView2. The sign-in is sealed with DPAPI for the Windows account of the person; the file never holds it as it is.
- **Work** (`client.Runner`): sync (with the restore folder and the version), the folders, the program of the host, the waiting jobs one at a time, then the folders whose schedule is due (the times are kept in `client.json`, so a restart neither forgets nor repeats them). A job is claimed, run with the engine or `restore.Manager`, reported every 5 seconds even when the engine is quiet, stopped when the pages cancel it or the host no longer runs it, and finished; when the program ends during a job, the job is finished as canceled if the host can still be told. The content goes to the host, or to the shared folder of the computer (`repository.OpenWith`, chunked). An ended sign-in makes the program ask for a new one.
- **Update from the host:** the sync says the version of the host and whether it offers its program (a host offers its own program, `server.Options.ClientProgram`). Between jobs, a program of another version asks `program` (version, SHA-256, size), downloads `program/download` with `update.Download`, puts it in place with `update.Swap` (the old one stays as `.old-<version>`), and starts again in the background. The same version is not put in place again for 6 hours, so a host whose program is not of the version it says does not make every computer download it again and again. The program is checked against the hash that the same host gives and then runs with administrator rights, so **a computer takes it only from a host reached with https**; over http the window says that the versions differ and the IT department installs the new program (found in the run of the real programs, step 7: the pages of TimeVault have no TLS). There is no signature yet.
- **No snapshots (VSS).** The owner decided on 2026-12-20 not to do them for now: the client backs the files up as they are, as the servers do (ADR 0003), and skips the files that a program keeps locked. `internal/vss` stays in the code, used by nothing; the engine keeps its `Snapshot` hook.
- **Start with Windows:** a scheduled task `TimeVault\Client` (at logon, highest rights, `client --background`), set up at the first sign-in and switched on and off in the window. The tests only look at its arguments.
- **The window** (`internal/clientui`, Windows only; the work behind it is `internal/clientapp`, which runs without it): an icon in the notification area (left click opens the window; the menu has the window, the backups on the server, and quit), and a WebView2 window that is made the first time it is opened and only hidden when it is closed. Its page (`internal/clientui/web/index.html`, English and Chinese, the language of Windows unless chosen) calls the program through bound functions, which start the actions in the background and return at once; the page asks for the state every 0.7 seconds and draws itself again only when it changed. It has: the server and the sign-in (Windows account or employee ID and password; "this computer replaces my old one" with the name of the old computer), the computer, the account, the connection and the space; the job that runs with its progress and a stop button; the folders (add with a folder picker, settings, on and off, back up now, the last job); the restore folder, where the backups are kept, the search, start with Windows; the backups on the server (the page of the host opens in the browser, where restores are started), refresh, sign out, close, quit. Without the WebView2 Runtime the program says so and goes on with its icon.
- Not yet: a signed program; a way to choose the version of the program for the computers other than the program of the host; the window tried on a real computer.

### 3.8 Version 1.5.0

The client opens a WebSocket to the host, because a person's computer has no fixed address and may have a firewall. Over it the host asks for the live listing, the search, the presence of content and the state of a restore destination, and wakes the client for a job. The client runs the NTFS index for search and folder sizes. Another server of the group asks through the host; it needs its cluster key for that.

As built (1.5.0):

- **A held request instead of a WebSocket.** The computer keeps a call open (`listen`) that the host answers as soon as it has something for it, after 25 seconds at the latest; the computer answers each request with a call of its own (`answer`). Same delay as a WebSocket, no new module (none was in the module cache of the second computer, and nothing is downloaded without asking), and nothing to change in nginx. `internal/host/listen.go` keeps a line per computer: pending requests (at most 64), the pages that wait (a request that a page gave up is taken back), and a wake-up. A computer counts as connected while it listens and for 10 seconds after.
- **Live view.** The host asks `live` (folder number and path); the computer reads the folder with `service.ReadLiveDir` (through `os.Root`, so a crafted path cannot leave the folder) and sends names, sizes and times, never content; the host marks them against the newest recovery point with `Reader.CompleteLive`, which also lists what was deleted. The Explorer, `GET /api/v1/files` and the folder sizes work for a computer as for a server. A computer that does not listen answers `503` `client_offline`, and the Explorer says that its history is in the Time Machine.
- **Search.** The host asks `search`; the computer searches with its NTFS index (`service.SearchIn`, hits relative to the folder). The index is **on by default**, as on the servers since 1.0.1 (the owner decided on 2026-12-20); the person can switch it off in the window ("Make my folders searchable on the server"), and then the search answers `search_unavailable` and folders have no size.
- **The index before a scheduled backup.** As the scheduler of a server does with `scheduler_probe`, a computer asks its index before a scheduled backup (`client.Runner.unchanged`) and skips the scan when the last complete scan of the folder is less than 24 hours old, ran with the present folder and excludes and captured every file, and the index sees nothing created, modified, renamed or moved since then (5 minutes of margin) and as many items as right before that scan (a deletion shows only in the number). The interval then starts again, and the window says that the index saw no change. The scans are kept in `client.json` (`walks`). Anything else, an index that does not answer included, means a normal scan. Added on 2026-12-20 at the owner's request.
- **Back up now at once.** Queuing a backup or a restore of a computer on the pages wakes it up: the listen ends with `wake`, and the computer syncs and starts the job within a second instead of within 15 seconds.
- **Through the host.** Another server of the group asks the host with the signed server-to-server API, with the operations `client-live` and `client-search` (not a field of `live`: a 1.4.0 host would ignore the field and answer with a folder of its own of the same number). The host decides about the person of the call itself (`loadSourceAt`). Both servers need their cluster key.
- Not built: the presence of the content of a computer whose content is in its own shared folder, and the state of a restore destination (the preview still plans from the catalog alone).

### 3.9 Version 1.5.1

On 2026-12-20 the owner had 1.5.0 reviewed on the first computer, against the seven decisions, before it was given to anybody. What was found was repaired there (the owner's word: not on another computer any more, and without VSS). The faults themselves are in [changelog.md](./changelog.md); this is how the design changed:

- **Decision 1, "unless the person gives them access":** nothing could give it. The owner does now, on the pages of the host (`internal/server/pages_share.go`, `host.SetAccess`): Browse or Back up for a folder, to accounts or to everybody who is signed in, never to guests, and never Full. A restore onto the computer needs Back up there (`actions.restoreLevel`). `Page.ShowPhysical` shows the real folders of a computer to its owner only.
- **Decision 2:** a restore runs from a folder that is switched off (`Host.ClaimCall`), because that is what a take-over leaves.
- **Decision 6:** the content in a computer's own shared folder is cleaned (`Host.queueSweep`, a job `prune` for the computer) and verified there; the content on the host is verified by the host (`internal/host/verify.go`).
- **The network comes and goes.** `client.Conn` tries the calls of a job again (`RetryFor`, two thirds of `ReportWithin`, which went from 2 to 30 minutes). Writes of the catalog, claims, items and finishes are recognised when they are sent again. Streams (`client.stream`) have no limit for the whole, only for silence. The walk of a restore is read to its end before the first file is written. `Runner.tryAgain` tries a failed scheduled backup again soon.
- **A computer that starts again says that it runs nothing** (`SyncRequest.Idle`), so its lost job ends at once; a job canceled on the pages ends at once when the computer is silent.
- **What an interrupted backup stored stays for a week** (`sweepView`); without room (`quota`, `no_space`) it is given back at once, and the next try waits a day.
- **Updates:** signed releases instead of https only ([ADR 0023](./adr/0023-signed-releases.md)).
- **The held request** (`listen`) stays instead of a WebSocket: the owner was told, and the delay is the same.
- **Files that are only in the cloud** are left out by `backup.Config.SkipCloudOnly`, not only with a snapshot. A server reads every file, as before.

Not done: the settings of a folder of a computer from the pages (only who may see it), `children` sending a part of the tree ahead, and the backup of a whole user profile while the restore folder is inside it (the host refuses the overlap; the restore folder has to be moved first).

## 4. What is done

Every test needs PostgreSQL except those of `internal/chunk`, `internal/repository` and `internal/vss`.

| Part | Files | State |
|---|---|---|
| Cutting files into pieces by their content (256 KiB to 4 MiB, 1 MiB on average) | `internal/chunk/` (new) | Written. About 2 GB/s on the first computer. All tests passed, on the second computer also the one that pins the borders, whose expected value was filled in from a run on the first. |
| Repository with pieces: files from 8 MiB on are stored as a list and pieces; `Open`, `Stat`, `Check`, `Verify` and `Delete` take both forms; `SweepChunks` removes pieces no list names; `Usage` | `internal/repository/chunks.go`, `chunks_test.go` (new), `repository.go` | Written, tests passed. Only used with `repository.OpenWith(root, Options{Chunked: true})`; the servers use `Open` and store files whole as before. |
| Engine on interfaces instead of the local stores; a hook for snapshots; cloud files (OneDrive) that a snapshot cannot show are read live; a point read from a snapshot says `vss` | `internal/backup/ports.go` (new), `engine.go`, `scan.go`, `capture.go`, `verify.go`, `retention.go` | Written. The tests that existed passed. The three new tests in `snapshot_test.go` were ended twice on the first computer and **passed on the second** (`TestABackupReadsTheSnapshot`, `TestWhatTheSnapshotCannotShowIsReadLive`, `TestABackupIntoPieces`). They use a folder that stands in for the snapshot, not a real one. |
| A source lock that is held elsewhere; the consistency of a point set when it is committed | `internal/catalog/points.go`, `types.go` | Written, the tests that existed passed. |
| Restore on interfaces; a mode that only plans, for a destination on another computer | `internal/restore/restore.go`, `execute.go`, `restore_test.go` | Written, the tests that existed passed. The new mode is tested by `TestARemoteManagerOnlyPlans` (passed): the plan does not look at the destination or ask a repository, `Confirm` works, and `Execute` refuses and writes nothing. |
| Snapshot of a volume through the interface of Windows (`IVssBackupComponents`) | `internal/vss/` (new) | Written. On the first computer a locked file was read from a real snapshot, several times, 1.5 to 6 seconds each. **Not connected to the engine yet.** The tests that make a real snapshot run only with `TIMEVAULT_TEST_VSS=1` (section 6). |
| The register of the clients: migration of the register version 3, read contract 2, accounts, sign-ins, taking over (section 3.2) | `migrations/cluster/0003_clients.sql`, `internal/cluster/clients.go`, `pcs_test.go` (new), `registry.go`, `group.go` | Written on the second computer, tests passed: the name of a client, a client row is refused with contract 1 and is not read as a server (also as 1.3.0 reads), the space of an account, the sign-ins and their end, taking over, the upgrade of a register of version 2, and a host role with only the grants of 3.2. Used by the host since the first part of step 4. |
| The host, first part: the protocol, the sign-in and the presence of a client (section 3.4) | `internal/clientapi/` (new), `internal/host/` (new), `internal/server/client_api.go` (new), `server.go`, `internal/config/config.go` (`TIMEVAULT_CLIENT_ROOT`), `cmd/timevault-server/main.go`, `configs/timevault.example.env` | Written on the second computer, tests passed: a new client gets its row, its schema with the catalog and its repository folder; the same computer again; another account on it; a take-over switches the folders off and ends the old sign-in; a client of another host; `sync` and `revoke`; and over HTTP the refusals (wrong password, an account that is not allowed, the local administrator, a bad body, `text/plain`), the audit events, and a server without clients. **Not tried with the real program**: there is no client program yet. |
| The host, second part: where the content is (`setup`) and the folders of a client (`sources`) (section 3.4) | `internal/host/sources.go` (new), `host.go` (a pool for each client), `internal/backup/source.go` (`PrepareRemoteSource`, the checks of a folder split from the disk), `remote_source_test.go` (new), `internal/cluster/clients.go` (`SetPCStorage`), `internal/clientapi`, `internal/server/client_api.go` | Written on the second computer, tests passed: a folder of another computer checked as a path (a relative path, a share, an overlap with another folder or the restore folder, the same folder again); the choice of a shared folder and back, refused once there is a backup; adding, listing and changing folders, a limit raised, lowering refused, the folder fixed after a backup, the audit trail of the client; the same over HTTP with the error keys; and the grants of 3.2 with `storage` and `storage_path`. |
| The host, third part: the jobs of a client (section 3.4) | `internal/host/jobs.go` (new), `jobs_test.go` (new), `host.go` (the recovery on first use, a pool of 3), `internal/jobs/jobs.go` (`Enqueue` and `Queued` as functions), `internal/backup/gate.go` (`Gate` exported, `TryEnter`), `internal/clientapi`, `internal/server/client_api.go`, `cmd/timevault-server/main.go` (`Host.Run`) | Written on the second computer, tests passed: start, a second start, a folder that is off or does not exist; the claim with the lock and the gate held, one job at a time; reports and their checks; the ends succeeded, unchanged, failed and canceled with the unfinished point removed and the lock and the gate given back; the 2-minute limit with a clock of the test; the recovery after a host that ended and the end of the jobs when a host stops; a queued job of a folder switched off by a take-over; and the same over HTTP. **The race detector was not run** (it needs a C compiler, which the second computer does not have). |
| The host, fourth part: the catalog over HTTP, and the first part of the client (section 3.4) | `internal/host/catalog.go` (new), `jobs.go` (the point of the job, the reads waited for), `internal/client/` (new: `client.go`, `catalog.go`, `report.go`, `client_test.go`), `internal/clientapi` (the calls of the catalog), `internal/server/client_api.go` (with the streamed walk), `server.go` (32 MiB for the catalog), `client_backup_test.go` (new) | Written on the second computer, tests passed: **the real engine of `internal/backup` backs up a folder of the test through `client.Catalog` and the HTTP of the host**, into a repository of its own as with a shared folder: a first point with 3 files and 2 folders, a second with a file changed, one added and a folder deleted (kept at the first point), and a scheduled run without changes that records nothing; the refusals of the catalog (no running job, a second begin, another point or previous point, a node of no folder, a version not below the folder, an added name that is there, a file without its SHA-256, a name that is not one, a bad manifest, a success without a commit); a call of the catalog above 1 MiB read, another call of that size refused; and in `internal/client` the parts of a large folder, the end line of a walk, not found as `catalog.ErrNotFound`, and the reporter. **The race detector was not run.** |
| The host, fifth part: the content of the clients (section 3.4) | `internal/host/content.go` (new), `content_test.go` (new), `host.go` (repositories, `MinFree`), `internal/client/repository.go` (new), `client.go` (`Download`), `internal/cluster/clients.go` (`AddPCUsage`, `PCReport.UsedBytes` a pointer), `internal/clientapi`, `internal/server/client_api.go`, `server.go` (the limits of the content) | Written on the second computer, tests passed: **the real engine backs up through `client.Repository` with the content on the host**: four files, one of 9 MiB stored in pieces; a few bytes of it changed and less than 6 MiB sent; the download from the middle of the large file; a backup beyond the limit of the account failed with `507` `quota`. In `internal/host`: objects, pieces and lists with their hashes checked, a list before its pieces refused, reading from the middle of a file in pieces, the space counted, the limit of the account and the free space of the disk, content only for a running job, and none for a client with its own shared folder; the limits of the protocol are those of the repository. **The race detector was not run.** |
| The host, sixth part: the maintenance of the clients (section 3.4) | `internal/host/maintain.go` (new), `maintain_test.go` (new), `jobs.go` (the limit after a backup, the maintenance in `Run`), `sources.go` (a lower limit with `confirm_prune`), `host.go` (the work in the background), `internal/clientapi` (`confirm_prune`), `internal/server/client_api.go` | Written on the second computer, tests passed: a lower limit refused without its confirmation, then applied in the background, the content of the version that went swept and only that, the space counted again to the bytes of the repository; deleted files expired after their days, with their content, but not while the folder backs up (the folder and the sweep skipped), and a second pass doing nothing; over HTTP, a limit of one version applied right after a backup of the computer and the content of the replaced version gone from the host. **The race detector was not run.** |
| The rest of step 4: single sign-on, restore jobs, cancel (section 3.4) | `internal/server/sso.go` (`ssoResolve`), `client_api.go`, `internal/host/restore.go` (new), `jobs.go`, `catalog.go`, `content.go`, `internal/client/restore.go` (new), `repository.go` (`Open`), `report.go`, `internal/clientapi` | Written on the second computer, tests passed: the single sign-on of a computer (pending, ok with a sign-in that works, the result used up, an account that is not allowed, no single sign-on on the host), and the tests of the login page unchanged; **a restore planned on the host and run by the real `restore.Manager` of the computer** from content on the host, with a file of 9 MiB read in pieces, the items and the audit event recorded, a wrong confirmation and an unconfirmed overwrite refused. **The race detector was not run.** |
| The pages (step 5, section 3.3) | `internal/cluster/group.go` (`Clients`, `Entry.Client`), `internal/server/reach.go`, `access.go`, `actions.go` (new), `pages_clients.go` (new), `i18n_clients.go` (new), `pages_backup.go`, `pages_browse.go`, `pages_restore.go`, `api.go`, `render.go`, `scope.go`, `server.go`, `internal/audit` (`client.account`), `web/templates/clients.html` (new) and the forms of `backups`, `history`, `versions`, `restore_preview`, `job` and `layout` | Written on the second computer, tests passed: the privacy of the folders of a computer (3.3); on the host, back up now, the job page, cancel of a queued and of a running job, the restore form of the Time Machine and a restore through the API by the owner, and an administrator refused; the page and the API of the computers and the accounts, without a folder, allowing, changing and taking away an account, an unknown employee ID refused, and nothing for a person who is not an administrator; every text in both languages. **Not tried in a browser**, and the race detector was not run. |
| The program on the computer (step 6, section 3.7) | `internal/client/runner.go` (new), `program.go` (new), `report.go` (`Shown`), `internal/clientapp/` (new: `app.go`, `settings.go`, `update.go`), `internal/clientui/` (new, Windows: `run_windows.go`, `system_windows.go`, `winapi_windows.go`, `web/index.html`), `internal/clientapi` (`program`, `program/download`; the sync says the storage and the version of the host), `internal/server/client_program.go` (new), `client_api.go`, `server.go`, `cmd/timevault-server/client*.go` (new), `main.go`, `go.mod` (`github.com/jchv/go-webview2`, from the module cache) | Written on the second computer, tests passed: **the program against a real host**: the address, a wrong password, the sign-in (not in the settings file as it is), a folder backed up at once by its schedule, back up now, a restore asked for on the pages and written by the program into its restore folder, the sign-in ended by the host and a new one refused, then allowed again (the same client) and signed out; single sign-on with the Windows account through the browser, and a host without it; the program replaced with the one of its host (checked, the old one kept, started again) and not again for the same version; the settings keep keys they do not know and refuse a broken file; the start of the client only without the settings of a server; DPAPI; the arguments of the scheduled task; a text for every message in both languages. The page of the window was tried in the browser of the development tool with stand-ins for the program: the states, both languages, the folder form and an error. **The real program was not started** (it needs administrator rights), no window on a real computer, and the race detector was not run. |
| Step 7: the real programs, the documents, version 1.4.0 | `internal/server/peer.go`, `pages_browse.go`, `server.go`, `i18n_clients.go` (`errClientLive`), `web/templates/backups.html` (no verification for a computer), `internal/clientapp/app.go` (`InsecureUpdates`, `UpdateBlocked`), `internal/clientui/web/index.html`, `cmd/timevault-server/main.go` and `winres/winres.json` (1.4.0), `docs/adr/0021`, `0022` (new), `docs/api.md`, `architecture.md`, `runbook.md`, `security.md`, `changelog.md`, `mvp-status.md`, `README.md`, `adr/README.md` | The server program against a scratch database, with a stand-in for the user directory, and the client's work against it, in the browser of the development tool (`mvp-status.md`, version 1.4.0). Found and fixed: a verification offered for a computer's folder, which would have verified this server's folder of the same number; a wrong message for the current files of a computer; **an update of the computers from a host reached with http**, now refused (the program runs with administrator rights and the hash comes from the same host). Tests for each; the whole suite passed (29 packages). Not run: the client program itself (administrator rights). |
| Version 1.5.0 (3.8) | `internal/host/listen.go` (new), `jobs.go` and `restore.go` (the wake-up), `internal/clientapi` (`listen`, `answer`, the requests), `internal/client/listener.go` (new), `internal/clientapp` (the listener with the runner, `Searchable`, `Index`), `internal/clientui` (the NTFS index, the switch), `internal/service/live.go` (`ReadLiveDir`, `CompleteLive`, `FillFolderSizes`) and `service.go` (`SearchIn`), `internal/server/client_live.go` (new), `peer.go`, `client_api.go`, `server.go`, `internal/cluster/peer.go` (`client-live`, `client-search`) | Written on the second computer, tests passed: the channel of the host (a request reaches a listening computer, only that computer can answer, a refusal, a request given up is taken back, a wake-up ends a listen at once, no listen without a sign-in); the live view of a computer on its host from its disk (changed, new, protected, deleted, a subfolder, a missing folder, a path out of the folder), its search with its index and without, an administrator refused, a computer that does not listen; a backup asked for on the pages started at once; **the live view and the search of a computer from another server through its host**, an administrator refused there, the host refusing a signed call for him, and a server without computers not knowing the call. The page of the window with the new switch looked at in the browser. **Not run on a real computer** (administrator rights), the NTFS index of a person's computer not run, the race detector not run. |

The last run of the packages `backup`, `restore`, `catalog`, `repository` and `service` before `internal/vss` was written passed.

**The whole suite on the second computer** (Go 1.27.4, the private PostgreSQL 18 of `dev-db.ps1`, a window without administrator rights, `go vet ./...` clean): `go test ./... -count=1` was run five times. Four times every package passed. Once `TestBackupFinishIsAuditedWithItsDuration` in `internal/service` failed; it passed alone five times and in the four other full runs. It failed once more in a later full run, and that time its message showed the cause: a backup of a folder that is gone fails at once, and on Windows the clock of Go can move in steps of up to about 16 ms, so the backup measured a duration of zero, which the audit trail takes for "not timed". It was there before this branch. Fixed in `internal/service/service.go`: `recordTimed` records at least 1 ms for a timed operation, and `record` (events without a duration) no longer goes through it. The test then passed 20 times in a row. Skipped there: the tests that make symbolic links (no right to make them), the live test of the NTFS index (needs administrator rights), and the two tests of `internal/vss` that make a real snapshot (`TIMEVAULT_TEST_VSS` not set, and they need administrator rights too).

Choices that are in the code and worth knowing:

- **The snapshot is made without the writers** (`VSS_CTX_FILE_SHARE_BACKUP`): with them it took 13 seconds, without them 1.5 to 6. The files are as they would be after a power failure at that moment.
- **Snapshots are never deleted through `vssadmin` or WMI.** They are of the kind that Windows removes when the program lets go of them. One test program that crashed left its snapshot behind for at least a few minutes; whether it goes before the next restart of the computer was not found out.
- **Pieces that no list names stay for 7 days**, so that an interrupted first backup of a large file goes on instead of starting again.
- A damaged list stops `SweepChunks` before anything is removed.

## 5. What comes next

1. ~~On the new computer: run `go test ./internal/chunk ./internal/repository`, then the packages of section 4, then everything.~~ Done on 2026-12-20 (section 4).
2. ~~A test for the restore that only plans~~ (done); ~~connect `internal/vss` to `backup.Config.Snapshot`~~: not done for now, decided by the owner on 2026-12-20 (decision 3).
3. ~~The register: migration `0003_clients.sql`, read contract 2, the functions of `internal/cluster`.~~ Done on 2026-12-20 (sections 3.2 and 4).
4. The host: protocol package, hosted clients, jobs, catalog, content, limit of space, daily maintenance. **Done** on 2026-12-20, but for: `children` sending a part of the tree ahead, the deletion of the content of a client with its own shared folder (a job for the computer), and a verification of the folders of a computer. The pages work on the folders of a computer through `internal/host` instead of a `service.Service` of each client (3.3).
5. The pages: private folders, work on the folders of a client, the list of clients and allowed accounts. **Done** on 2026-12-20, but for the settings and the sharing of a folder of a computer from the pages, and a check in a browser (3.3).
6. The client: catalog and repository over HTTP, runner, rights, window, update. **Done** on 2026-12-20 (3.7), but for a signed program and a run of the real program on a real computer, which needs a person to give it administrator rights.
7. Run the real programs against a scratch database; the documents (decision records 0021 for the client and 0022 for the pieces, `api.md`, `architecture.md`, `runbook.md`, `security.md`, `changelog.md`); version 1.4.0. **Done** on 2026-12-20 (section 4, and `mvp-status.md`), but for the run of the client program itself with administrator rights (the resource file of the program was regenerated with 1.5.0). Then 1.5.0 (3.8).
8. Version 1.5.0: the live view, the search and an immediate backup of a computer, also from another server of the group. **Done** on 2026-12-20 (3.8), but for the presence of content in a computer's own shared folder and the state of a restore destination.

## 6. The security software: read this before running tests

On the first computer **Cortex XDR ended the terminal and everything started from it, twice**, on 2026-12-20:

| | First time, 10:40 | Second time, after 12:33 |
|---|---|---|
| What was running | `go test ./internal/backup -run 'Snapshot\|Pieces\|ReadLive'` | the same command |
| What had happened shortly before | several real snapshots by test programs, and three questions for the list of snapshots through PowerShell | nothing of that kind; the tests of real snapshots were switched off already |

On the second computer, which has no Cortex XDR, the same command and the whole suite ran without anything being ended (section 4), so the tests themselves do not stop. That does not tell which rule of Cortex it was.

**The reason is not known.** Nothing about it was in the event log of the computer; the agent or its console would have to say which rule it was. The real snapshots cannot be the only reason, because the second time there were none. Candidates in that command: the test that makes junctions with `mklink` from a test program; test programs that are not signed and are built anew each time; the writing and deleting of many files with random content; the names of the snapshot interface inside a program.

What to do:

- **Ask whoever looks after Cortex** which rule it was, and for an exception for development, before these tests run again. Do not look for a way around it.
- Until then do not set `TIMEVAULT_TEST_VSS`, and do not ask for the list of snapshots through WMI or PowerShell.
- **It concerns the product too.** The client runs with administrator rights, makes snapshots, reads all documents of a person and sends them to a server. Security software can stop that on every computer. Before the client is given to others it needs the agreement of the people responsible, probably a signed program. Without it, decision 3 has to be looked at again: the engine already goes on without a snapshot, reads the files as they are and skips the locked ones. **On 2026-12-20 the owner decided: no snapshots for now** (decision 3); the NTFS index is on by default, as on the servers.

## 7. Setting up the new computer

- Go 1.25 or newer (1.27.4 was used), and PostgreSQL for the tests. Never point the tests at a database that is in use.
- PostgreSQL does not start directly from an elevated window; `pg_ctl` starts it.
- `TIMEVAULT_TEST_DATABASE_URL` has to be set in the same window as `go test`. **Without it the tests that need the database are skipped and the package still says `ok`.** Use `-v` when in doubt.
- See [runbook.md](./runbook.md#tests) for the rest.

---

# 中文

# 个人电脑客户端：计划与进展

## 1. 2026-12-20 的状态：1.5.1，在第一台电脑上检查之后

**最新：** 1.5.1 版修复了检查 1.5.0 时发现的问题（见第 3.9 节）。它是在第一台电脑上完成并测试的；下面是在第二台电脑上写下的 1.5.0 的状态。

这项工作于 2026-12-20 暂停，将换一台电脑继续，因为第一台电脑的安全软件在运行测试时两次结束了相关程序（见第 6 节）。起点是 1.3.0 版（提交 `1d260ef`）。

同一天在第二台电脑（没有 Cortex XDR）上运行了全部测试，结果见第 4 节。第 5 节的第 1 步已完成，第 2 步中"只做计划的恢复模式"的测试已经写好，第 3 步（客户端的登记表）已建成（见第 3.2 节和第 4 节），第 4 步的前六部分也已完成：客户端可以登录到它的主机、报告自己在线、选择内容存放的位置、维护它的文件夹列表，在主机持有文件夹锁并监视任务的情况下运行它的备份任务，通过主机保存的目录库写入它的恢复点，并在账号空间上限之内把内容发送到主机；主机会删除文件夹上限不再保留的内容，并清扫它的客户端的内容（见第 3.4 节）；随后完成了第 4 步的其余部分（电脑的单点登录、由电脑执行的恢复任务、从页面取消任务）以及第 5 步页面（见第 3.3 节）；随后完成了第 6 步，即电脑上的程序：它的工作（同步、任务、计划、从主机更新）、设置、登录、权限、通知区域图标和窗口（见第 3.7 节）。在协议层面，电脑已经可以完成真正的备份和恢复，内容放在主机上或放在它自己的共享文件夹中都可以；测试用真实的引擎和真实的恢复验证了这一点。

- **客户端还没有在真实的电脑上运行过。** 程序、窗口和它的工作都已建成，并在测试中对真实的主机做过验证；但它需要管理员权限，而编写它的电脑不会在没有人确认的情况下以管理员权限运行任何程序；窗口是在浏览器中用替代函数试过的（见第 4 节）。1.4.0 版和 1.5.0 版在代码和文档中已经完成（第 7 步和 3.8）；负责人同意从 Go 模块代理下载 `go-winres` 之后，程序的资源文件（文件属性中的版本）已用 `go generate ./cmd/timevault-server` 为 1.5.0 重新生成。
- **已有的是底层部分：** 大文件分块存储、卷的快照、不再依赖本机数据库和本机仓库的备份引擎与恢复功能、客户端的登记表，主机上客户端的登录、在线报告、设置、文件夹、任务、目录库和内容，以及客户端的第一部分（`internal/client`：连接、通过 HTTP 访问的目录库和仓库、报告、下载）。第 4 节按文件列出，并说明测试到什么程度。
- **只要没有设置 `TIMEVAULT_CLIENT_ROOT`，服务器的行为就和以前一样。** 服务器启动时会应用登记表第 3 版的迁移（见第 3.2 节）；服务器自身 schema 的迁移没有变化。
- 已在 `client-wip` 分支上提交并推送：底层部分为 `0c0a185`，客户端的登记表为 `dc5329a`，第 4 步的第一部分为 `c50a324`，第二部分（设置和文件夹）为 `a39d38e`，第三部分（任务）为 `0c36811`，第四部分（通过 HTTP 访问的目录库）为 `736516d`，第五部分（内容）为 `b864e88`，第六部分（维护）为 `db58111`，第 4 步的其余部分和第 5 步（页面）为 `f838622`，第 6 步（电脑上的程序）为 `000b7b1`，第 7 步（运行真实程序、由此做的修复、文档和 1.4.0 版）为 `84e3c44`，1.5.0 版为 `c563fa3`，随后是资源文件（`928545f`）、默认开启索引并去掉快照（`9100387`）以及索引探测；2026-12-20 负责人决定把该分支放到 `main` 上，从 1.3.0（`1d260ef`）快进。

除非第 4 节另有说明，第 2、3 节的内容都是决定或计划，不是已经能运行的功能。

## 2. 已经决定的事项

需求：做一个类似 MailLens 的客户端。个人电脑上的文件备份到可以选择的服务器，人们在该服务器的页面上浏览；客户端加入服务器组；需要实时数据时通过 API 或 WebSocket 询问。

| # | 问题 | 负责人的决定 |
|---|---|---|
| 1 | 管理员能看到客户端的文件吗？ | **不能。** 只能看到状态和占用的空间，除非本人授权。 |
| 2 | 恢复到哪里？ | 恢复到**本人的电脑**，可以指定电脑上的文件夹。新电脑可以接管旧电脑的备份。 |
| 3 | 客户端用什么权限运行？ | 以**本机管理员运行并使用 VSS**，这样正在使用的文件也能备份。没有本机管理员权限时，提示后直接退出。**2026-12-20 修改：** 暂不使用 VSS 快照；有 NTFS 索引就够了，它在电脑上和在服务器上一样默认开启。 |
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

### 3.2 登记表（schema `timevault_cluster`），迁移 `migrations/cluster/0003_clients.sql`（已编写，见第 4 节）

- `servers` 增加 `kind`（`server` 或 `client`）、`host`、`owner`、`owner_name`、`computer`、`machine`（哈希）、`storage`（`server` 或 `folder`）、`storage_path`、`used_bytes`。
- `client_accounts`：已开通的账号及其空间上限。`client_tokens`：每个登录凭据的 SHA-256、客户端、账号、电脑，以及创建时间和最后使用时间。
- **客户端的行报告读取契约 2。** 1.3.0 及更早的服务器只认识契约 1，会把这样的行显示为"版本不兼容"并且不读取它。如果用契约 1，它们会把客户端的文件显示给每个管理员，违反第 1 项决定。

实际建成的情况：

- **登记表拒绝 1.3.0 服务器会去读取的客户端行：** 检查约束 `servers_client_ck` 要求每个 `kind` 为 `client` 的行契约为 2 或更高，有主机、所有者和电脑哈希（64 位十六进制），并且当且仅当 `storage` 为 `folder` 时有共享文件夹。一台电脑只能是一个客户端（`machine` 上的唯一索引）。
- **空间上限按账号计算，是它所有电脑的合计**（`client_accounts.quota_bytes`，默认 200 GiB，即 `cluster.DefaultQuota`）；已用空间是它各客户端 `used_bytes` 之和。把账号从 `client_accounts` 中移除，会结束它的所有登录（带级联的外键），它的客户端及其历史保留；把客户端从 `servers` 中移除（`timevault-server cluster remove <name>`），会结束该客户端的所有登录。
- **在 Go 代码中客户端叫 `PC`**（`internal/cluster/clients.go`），因为 `Client` 已经是服务器间 API 的调用方；它们的 schema 也是 `tv_pc_<name>`。函数有：`AddPC`（名称由 `PCName` 根据电脑名生成，名称或 schema 已被占用时依次加 `-2` 到 `-99`）、`PC`、`PCOfMachine`、`PCs`、`PCHeartbeat`（主机替客户端报告）、`AllowAccount`、`DisallowAccount`、`Account`、`Accounts`、`IssueToken`、`Authenticate`（最多每分钟写一次使用时间）、`RevokeToken`、`RevokePCTokens`、`TakeOver`（在一个事务中：旧电脑的登录结束，客户端换成新电脑，并生成新的登录凭据），以及 `MachineHash`。
- **登记表有第 3 版之后，`Registry.List` 不再返回客户端**，所以这个版本的服务器列表页、文件夹列表和读取器既不显示也不读取它们。它们会在第 5 步按 3.3 的规则重新出现。即使没有这一点，这个版本的服务器也会把客户端的行显示为"版本不兼容"，因为它只读取契约 1。
- **服务器启动时会应用这个迁移**，和登记表的其他迁移一样，前提是它的账号可以修改登记表；否则运行 `timevault-server cluster upgrade`。这个迁移只做增加，所以 1.1.0 到 1.3.0 的服务器仍能使用这个登记表，也仍能在其中登记服务器。
- **`host` 不是外键**，这样对某台服务器执行 `cluster remove`（包括 1.3.0 的）永远不会被拒绝。移除一台主机后，它的客户端就没有主机了；主机端（第 4 步）需要处理这种情况。
- **从 1.3.0 看到的情况：** 在这些服务器更新之前，它们的服务器列表页和 `cluster list` 会按名称（由电脑名生成）把每个客户端列为"版本不兼容"，但不读取它的 schema。
- **主机在登记表上需要的权限**，在服务器本身的授权（见 runbook）之外还有：`GRANT SELECT, INSERT ON timevault_cluster.servers`；`GRANT UPDATE (version, contract, repository_id, repository_root, restore_root, restore_display_root, last_seen, api_url, public_key, api, computer, machine, used_bytes, storage, storage_path) ON timevault_cluster.servers`；`GRANT SELECT, INSERT, UPDATE, DELETE ON timevault_cluster.client_accounts, timevault_cluster.client_tokens`。有一个测试正好只用这些权限运行。这些权限不允许主机修改某一行的所有者、主机或类型，也不允许删除行。但和登记表的其他行一样（ADR 0019），没有行级安全时，`INSERT` 无法限定为只能插入客户端的行。

### 3.3 谁能看到什么

- 客户端的文件夹是私有的：登记表中的所有者拥有"完全"权限，并能看到真实路径；文件夹的授权照常有效；管理员身份不带来任何权限。这适用于文件夹、任务和审计日志，API 也一样。
- 管理员可以看到客户端列表（电脑、所有者、状态、版本和空间），以及已开通账号的列表。
- 需要修改的地方是 `internal/server` 中的 `levelAt`、`restrictTo`、`physicalAt`，以及每一处使用 `isAdmin` 的代码。

实际建成的情况（第 5 步）：

- **登记表把客户端作为组的成员给出**（`cluster.Group.Clients`，带 `Entry.Client`），`Group.Reader` 可以按名称找到客户端，所以页面和读取其他服务器一样，通过只读连接池从客户端的 schema 读取它的历史。`Registry.List` 和服务器列表页仍然只包含服务器。
- **对客户端文件夹的 `levelAt`**：所有者（工号与所有者相同的公司账号）拥有 `full`；文件夹的授权照常有效，但去掉了管理员的权限；本机管理员和关闭登录的服务没有任何权限。**`physicalAt`**（真实文件夹，以及不属于任何文件夹的任务和审计事件）：只有所有者。`restrictTo` 和 viewer 都由此得出，所以"备份"、任务、时光机、版本和审计页面以及 API，只把电脑的文件夹、任务和审计事件显示给它的所有者和被授权的人，其他人什么都看不到。
- **访问者看不到任何文件夹的电脑，在页面或 API 按名称请求时都是"未找到"**（`reachVisible`）；文件夹选择器只列出访问者能看到其文件夹的电脑，对其他电脑只字不提。电脑只在它自己的页面上有标签页。测试：所有者看到带真实路径和完全控制权限的文件夹；管理员、其他人、本机管理员和访客得到 404，也看不到电脑名；授权给另一个人后，此人以"浏览"权限看到文件夹且看不到真实路径，管理员仍然什么都看不到。
- **在页面和 API 上处理电脑的文件夹**是**在它的主机上**进行的（`actions.go`）：立即备份（`/backups/run`、`POST /api/v1/backups`）、取消（`/jobs/{id}/cancel`）、恢复预览和启动（`/restore/preview`、`/restore/start`、`POST /api/v1/restores/preview`、`POST /api/v1/restores`），用 `server` 参数指明电脑。这些操作通过 `internal/host`（`StartBackupAs`、`CancelJob`、`PreviewRestore`、`StartRestore`）完成，在电脑下一次询问时到达电脑。在其他服务器上，电脑的文件夹只显示历史，和其他服务器的文件夹一样（`errOtherServer`）。"备份"、时光机、版本、恢复和任务页面在主机上提供这些按钮（`Page.ScopeActs`），并在表单中带上电脑；电脑报告了恢复文件夹之后才提供恢复。
- **管理员页面** `/clients`（`pages_clients.go`，在组的登记表有客户端时，作为**个人电脑**显示在管理员的导航中）：列出电脑的电脑名、所有者、主机、状态、版本、空间和最后联系时间，绝不显示文件夹或路径；列出已开通的账号及其电脑数、空间、上限和开通人；有开通账号或修改上限的表单（以 GiB 为单位；留空保持原上限，新账号为 200），以及取消开通的按钮（其登录失效，电脑和备份保留）。工号必须是用户目录中的有效账号。API：`GET /api/v1/clients`、`POST /api/v1/client-accounts`（`employee_id`、`quota_gib`）、`DELETE /api/v1/client-accounts/{id}`。每次修改都以 `client.account` 记入该服务器的审计记录。
- 尚未实现：从页面修改电脑文件夹的设置以及共享对象（由电脑通过 `sources/update` 修改；共享目前还没有入口）；电脑文件夹的校验；电脑的实时浏览和搜索（1.5.0）。使用不同的数据库账号时，每台服务器的账号都需要有读取主机创建的 `tv_pc_*` schema 的权限，目前还没有任何机制来设置（按负责人的选择全部使用同一个账号时，本来就有这个权限）。

### 3.4 协议（位于 `/api/client/v1/` 之下）

- `hello`、`signin`、`sso/start`、`sso/poll`、`revoke`、`setup`、`sync`、`sources`、`jobs/start`、`jobs/{id}/claim`、`jobs/{id}/report`、`jobs/{id}/finish`、`jobs/{id}/catalog/{op}`、`jobs/{id}/content/...`，以及供客户端更新用的程序。
- 在 1.4.0 中，客户端每 10 到 20 秒用 `sync` 询问一次。这既表明它在线，也会带回排队的任务，所以在页面上提出的请求会在这段时间内到达客户端。
- **客户端的任务运行期间，由主机持有备份源的锁和清扫的闸门。** 2 分钟没有报告，任务就记为失败，并删除未完成的恢复点。
- `children` 会提前发送一部分目录树，这样扫描 10 万个文件夹不需要 10 万次请求。`walk` 是逐行的流。
- 内容：先询问缺少什么，只上传缺少的部分。下载支持 `Range`，所以大文件的恢复中断后可以从断点继续。超过上限时返回 `507`（`quota`），磁盘空间不足时返回 `507`（`no_space`）。
- 客户端的请求不能受 `Server.Handler` 对每个请求体 1 MiB 的限制，下载也需要更长的写入期限。

目前实际建成的部分（第 4 步的第一部分）：

- **在 `.env` 中设置了 `TIMEVAULT_CLIENT_ROOT`、并且在服务器登记表中的服务器就是主机。** 它和仓库、恢复文件夹一样是一个文件夹，所以放在 `.env` 里，而不是站点设置；它不得位于这两者之内，也不得包含它们。内容放在主机上的每个客户端都会得到仓库文件夹 `<TIMEVAULT_CLIENT_ROOT>\<name>`（分块存储）。没有登记表，或者服务器的账号无法升级登记表时，日志会说明，服务器在没有客户端的情况下运行。
- **协议是 `internal/clientapi`**，由主机和将来的客户端共用：`POST /api/client/v1/hello`、`signin`、`sync`、`revoke`、`setup`、`sources`、`sources/add`、`sources/update`、`jobs/start`、`jobs/claim`、`jobs/report`、`jobs/finish`，以及 `catalog/` 下的目录库调用和 `content/` 下的内容调用，输入输出都是 JSON（内容本身除外），错误为 `{"key", "message"}`。请求体必须以 `application/json` 发送，所以网页在浏览器没有先询问的情况下无法发送；而主机从不回答这种询问。登录之后，客户端以 `Authorization: Bearer` 携带它的凭据。上面列表中的其他调用还没有建成；1 MiB 的限制目前仍和其他请求一样。
- **`signin`** 像登录页一样检查账号和密码，适用同样的尝试次数限制，并写入同样的审计事件（`auth.login`、`auth.login_failed`），带有 `"method": "client"`。本机管理员会被拒绝：它不是公司账号。之后由 `internal/host` 决定：
  - 登记表认识这台电脑（按电脑哈希）：还是同一个客户端，生成新的登录凭据。这台电脑已是另一个账号的客户端时拒绝（`machine_taken`）。另一台主机的客户端会被拒绝（`other_host`）；把客户端移到另一台主机不在 1.4.0 的范围内。
  - `take_over` 指定同一账号的某个客户端：先在它的 schema 中停用它的全部文件夹，然后登记表把这个客户端交给新电脑，旧的登录随之失效（见 3.6）。指定的是另一个账号的客户端或不存在的客户端时，回答完全相同（`not_owner`），这样就无法试探客户端的名称。
  - 否则就是新客户端：它在登记表中的行（`AddPC`）、它的 schema `tv_pc_<name>`（其中是这个版本的目录库，迁移和服务器相同），以及它的仓库文件夹。这些在每次登录时如果缺失都会重新创建。
- **`sync`** 记录客户端在线（版本、电脑名、恢复文件夹），并返回间隔（15 秒）以及账号的空间上限和它各客户端已用的空间。**`revoke`** 结束它所携带的登录凭据（审计事件 `auth.logout`）。
- **`setup`** 选择客户端内容存放的位置：`server`（主机上它自己的仓库文件夹，新客户端的默认值），或者 `folder` 加上一个由客户端自己读写的共享文件夹 `\\server\share\folder`。只有在客户端的 schema 中还没有任何恢复点（无论状态）时才能更改（否则为 `storage_fixed`）；之后登记表会把新位置记为客户端的仓库。这次更改以 `site.update` 记入客户端的审计记录。
- **`sources`、`sources/add`、`sources/update`** 在客户端自己的 schema 中维护它的文件夹，通过 `backup.PrepareRemoteSource` 适用和服务器文件夹相同的规则（名称、排除规则、计划、上限）。主机看不到那台电脑的磁盘，所以只把文件夹当作路径检查：必须是某个驱动器上的绝对路径（不能是网络共享），不得与这台电脑的其他文件夹或它的恢复文件夹（以 `sync` 报告的为准）重叠，按写法比较；文件夹是否存在、联接如何解析，由客户端在自己的磁盘上检查。更新时要发送全部设置，和服务器的表单一样：没有发送的上限或计划就表示没有。文件夹本身只能在第一次备份之前更改。**降低上限**（更小的数字，或者给原来没有上限的文件夹加上上限）会删除版本，所以和服务器一样需要 `confirm_prune`（否则为 `limit_lowered`）；新上限不再保留的内容会随即在后台删除（见下面的维护）。客户端的文件夹没有访问列表：文件夹属于所有者（见 3.3）。文件夹的创建和更改记入客户端的审计记录（`source.create`、`source.update`），而不是主机的审计记录。
- **任务**（`internal/host/jobs.go`）。客户端的任务和服务器一样，是客户端 schema 中 `jobs` 表的一行，所以页面可以用同样的方式显示它；由电脑来执行。目前只有备份：恢复以及客户端自己共享文件夹的校验，要等目录库和内容部分建成。
  - `jobs/start` 为一个已启用的文件夹排队一次备份（否则为 `source_off`），参数与服务器写入的相同（`source_id`、`rehash`、`scheduled`）；文件夹已有排队中或运行中的备份时，返回那一个。客户端的审计记录写入 `backup.request`。
  - `sync` 返回排队中的任务，最早的在前（每次最多 20 个）。
  - `jobs/claim` 把排队中的任务交给电脑：主机在客户端的 schema 中取得该文件夹的**备份源锁**；内容在主机上时，还取得该客户端仓库的**清扫闸门**的共享一侧（`backup.Gate`，即引擎的闸门，现已导出；`Host.SweepGate` 是以后清扫客户端仓库时要独占的闸门，目前还没有代码这样做）。它从不等待：锁或闸门已被占用，或者这台电脑正在运行另一个任务时，返回 `busy`，电脑在下一次 `sync` 时再试。**一台电脑一次只运行一个任务。** 如果文件夹在排队期间被停用（例如因为接管），这个任务会被取消。返回内容包括文件夹和 `report_within`（120 秒）。
  - `jobs/report` 记录阶段、进度（必须是引擎的 `backup.Progress`）和最多 100 行日志，同时表明电脑仍然在线。
  - `jobs/finish` 说明任务如何结束：`succeeded` 并给出它提交的恢复点（必须是该文件夹已提交的恢复点，且比领取任务时最新的那个更新）、`unchanged`（没有新内容：任务被删除，和服务器一样）、`failed` 并说明原因，或者 `canceled`。任务留下的未完成恢复点会被标为失败（取消或无变化时标为中止），它写入的内容被清除；运行记录写到文件夹上，客户端的审计记录写入带时长的 `backup.finish`，锁和闸门随之释放。
  - **2 分钟没有报告的任务**会由主机以同样的方式结束为失败（`Host.Run`，每 15 秒检查一次），之后的报告或结束请求都会得到 `job_not_running`，电脑随即停止。正常停止的主机会结束它正在运行的任务。最后一次报告的时间保存在内存中、和锁放在一起，而不是存在数据库里：两者都随进程结束。**主机的进程第一次使用某个客户端的 schema 时**，那里仍标为运行中的任务属于一个没有正常退出的进程：这些任务被标为失败，它们未完成的恢复点被中止。
  - 尚未实现：备份之后删除旧版本（主机将在每日维护中进行）、从页面取消客户端的任务（第 5 步），以及一直处于排队状态的任务的期限。
  - 计划中写的是 `jobs/{id}/claim` 等形式；现在任务编号放在请求体中，和调用中的其他值一样。
- **通过 HTTP 访问的目录库**（`internal/host/catalog.go`、`internal/client`）。电脑上的备份引擎使用 `backup.Catalog`；在电脑上它就是 `client.Catalog`，其操作对应 `catalog/source`、`latest`、`point`、`root`、`children`、`walk`、`begin`、`apply`、`commit`、`fail` 和 `discard` 这些调用，每个调用都指明任务。主机用它为该任务持有的备份源锁，在客户端的 schema 上执行这些操作（`client.Catalog.LockSource` 不发出任何请求，它的 `Unlock` 也什么都不做），并且只回答该任务的文件夹。
  - **主机会检查本进程目录库默认信任的内容：** 节点必须属于该任务的文件夹；`apply` 只能写入任务正在构建的恢复点，并使用 `begin` 给出的前一个恢复点；每个名称都必须可用且只出现一次；每个被修改或删除的条目必须是该文件夹下直接子节点的当前版本（并正确说明它原来是否是文件夹）；新增的名称在那里不能已有当前版本；读取过的文件必须有 SHA-256；对象必须是一个 SHA-256 加大小。`commit`、`fail` 和 `discard` 必须指明任务正在构建的恢复点，提交时要有各项计数和 32 字节的清单。每个任务只能 `begin` 一次。`jobs/finish` 以 `succeeded` 结束时，必须指明 `catalog/commit` 提交的那个恢复点。
  - **每次目录库调用都算作一次在线信号**，计入 2 分钟的期限。写操作和短的读操作在运行期间持有任务的互斥锁，这样结束、期限或另一个写操作都不会插到中间；`children` 和 `walk` 只登记自己，任务结束时会先等它们完成，再释放锁。
  - **`walk` 以 JSON 行的形式流式返回**，最后一行是 `end`；没有这一行的遍历是被截断的，客户端会报告错误。**`catalog/` 下调用的请求体最大可达 32 MiB**，其他调用仍为 1 MiB；客户端把一个文件夹的变更按每次最多 5,000 条分批发送，这样做是安全的，因为恢复点在提交之前什么都不可见，失败的恢复点会被整体清理。
  - 目录库自己的结构（`catalog.Entry`、`Change`、`Point`、`Stats` 等）原样传输，和服务器之间的 API 一样：两端运行的是同一个程序，这些结构若有非增量的变化，协议版本号要随之提高。
  - **`client.JobReporter`** 是任务的 `backup.Reporter`：每 5 秒、积攒到 100 行日志时以及结束时，发送阶段、进度和日志行；它会把控制字符换成空格，并按主机的要求截断过长的行。
  - 尚未实现：`children` 预先发送一部分目录树（目前每个文件夹一次调用，扫描 10 万个文件夹就要 10 万次调用）；内容在客户端自己文件夹中时的恢复点校验（需要通过 HTTP 访问 `ComputeManifest` 和 `SetVerification`）；以及主机在提交时检查清单与目录库是否一致（服务器在提交时也不检查，由校验来做）。
- **内容**（`internal/host/content.go`、`client.Repository`），用于内容放在主机上的客户端。电脑上的引擎通过 `backup.Repository` 存储内容；在电脑上它就是 `client.Repository`，做的事情与分块仓库的 `repository.Store.Put` 相同：小于 8 MiB 的文件，如果主机没有，就整个发送（先 `content/missing`，再 `content/object`）；更大的文件由 `internal/chunk` 切块，每次询问 16 块，只发送缺少的块（`content/piece`），最后以仓库的编码发送它的块列表（`content/list`）。这样，大文件的新版本只发送有变化的块；有一个测试修改了一个 9 MiB 文件中的几个字节，发送的数据少于 6 MiB。
  - 主机用客户端仓库的 `PutBytes`、`PutChunk` 和 `PutList` 存储，它们会检查每个哈希；块列表要求它的所有块都已存在（否则为 `missing`）。**只有电脑正在运行的任务才会接收内容**，此时主机持有清扫闸门；每次上传都算一次在线信号，上传可以并行（引擎会同时读取多个文件），任务结束时会等它们完成。`content/object`、`piece` 和 `list` 以 `application/octet-stream` 发送字节，`job` 和 `hash` 放在查询字符串中，请求体最大分别为 8 MiB、4 MiB 和 160 MiB，读取时限为 10 分钟。
  - **空间上限：** 存储的内容会立即加到登记表中该客户端的 `used_bytes` 上（`cluster.AddPCUsage`，以增量方式，所以同时进行的两次上传都会被计入）；主机的报告不再设置它（`PCReport.UsedBytes` 改为指针：nil 表示保持不变）。超出账号上限（所有电脑合计）的新内容以 `507` `quota` 拒绝；会让客户端磁盘剩余空间少于 1 GiB（`host.Options.MinFree`）的内容以 `507` `no_space` 拒绝；已经存在的内容不占空间。遇到这种情况的备份会失败并说明原因。`content/health`（引擎在备份之前询问）在连一个字节都放不下时为不可用。
  - `client.Repository` 会记住任务期间它存储过或确认已存在的内容，所以引擎在提交前的检查只就其余部分询问主机（`content/stat`）；这是安全的，因为主机持有闸门期间不会删除任何内容。`content/barrier` 在提交前让已存储的内容持久化。
  - **`content/download`** 发送一个对象（分块存储的文件会作为一个整体读取），支持 `Range`，不需要正在运行的任务（内容属于这台电脑自己）；每次写入都会延长写入期限，所以大文件不会被中途截断。`client.Conn.Download` 从指定的字节开始读取。
  - 尚未实现：将使用下载功能的恢复任务。
- **维护**（`internal/host/maintain.go`）：保留规则在主机上执行（见 3.5）。
  - **备份提交恢复点之后**，在主机仍为该任务持有的锁之下，对这次备份改动过的文件应用文件夹的版本上限（带 `SinceSeq` 的 `PruneVersions`），和服务器的 `pruneAfterBackup` 一样；如果删除了版本，在锁和闸门释放后，会在后台清扫它们的内容。
  - **每 6 小时一次**（启动后一分钟第一次；由 `Host.Run` 调用 `Host.Maintain`），以及**降低上限后立即**（在后台），对本主机的每个客户端及其每个文件夹：在备份源锁之下，删除超过文件夹保留天数的已删除文件（`ExpireDeleted`）和超出上限的版本（对整个文件夹执行 `PruneVersions`）；先在不加锁的情况下查看（`PreviewExpired`、`PreviewPrune`），没有要删除的内容就什么都不做。正在备份的文件夹留到下一次。
  - 对内容放在主机上的客户端，会清扫不再被任何版本引用的内容（`SweepObjects` 以及零散的块），期间独占该客户端的闸门，这样电脑在此期间无法存储任何内容（正在备份的客户端留到下一次；耗时较长的清扫会在各轮之间释放闸门）；然后**根据仓库重新统计该客户端的空间**（`Usage`）并写入登记表，从而扣除已删除的部分。
  - 删除和清扫和服务器一样，以 `scheduler` 的名义作为 `retention.prune` 记入客户端的审计记录。`Host.Close` 会停止后台的工作。
  - 尚未实现：删除使用自己共享文件夹的客户端的内容（主机会清理它的目录库，但只有电脑能访问那个文件夹：需要一个由电脑执行的任务），以及客户端内容的校验。
- **电脑的单点登录：** `sso/start` 给出单点登录页面的地址（程序在本人的浏览器中打开它），`sso/poll` 说明结果，检查与登录页相同（与登录页共用 `ssoResolve`：地址、结果、账号）；成功时电脑就像用 `signin` 一样登录，审计记录写为 `client_sso`。主机没有配置单点登录时：`sso_off`。
- **恢复任务：** 页面只根据目录库规划恢复到电脑上的操作（`restore.Config.Remote`，使用电脑报告的恢复文件夹），并以服务器写入的参数排队；由于规划看不到目标位置，会替换文件的恢复无论规划结果如何都需要确认。`sync` 连同请求一起提供它，`jobs/claim` 取得备份源锁（不取闸门：恢复不存储内容），电脑用 `client.NewRestorer` 执行 `restore.Manager.Execute`：通过 HTTP 访问目录库（`catalog/resolve`，以及用于检查其恢复文件夹的 `catalog/sources`），内容来自 `client.Repository.Open`，它用 `Range` 读取并能从中断处继续。电脑发送各项的结果（`jobs/items`，每次 1,000 项），并以它完成的结果结束任务；审计记录写入 `restore.finish`。恢复只能读取目录库和内容。
- **从页面取消：** 电脑排队中的任务立即取消；运行中的任务会被标记，下一次 `jobs/report` 的回答中带有 `cancel`（`client.JobReporter.Canceled`），电脑随即停止并以"已取消"结束任务。
- **主机为自启动以来用过的每个客户端保留一个最多 3 个连接的连接池**（任务运行期间，备份源锁占用其中一个）；pgxpool 会关闭空闲 30 分钟的连接。数据库的 `max_connections` 需要为此留出余量。
- **主机需要在数据库中创建 schema 的权限**（数据库上的 `CREATE`），以及 3.2 所列的权限。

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

实际建成的情况（第 6 步；第二台电脑上没有 MailLens，所以没有从它那里接手任何代码；窗口库是 `github.com/jchv/go-webview2`，负责人的另一个程序也在用它，纯 Go 实现）：

- **哪个程序：** 就是 `timevault-server.exe` 本身。`timevault-server client [--background]` 运行客户端；程序在没有命令的情况下启动，并且找不到任何服务器设置时（没有 `TIMEVAULT_*` 变量，工作文件夹和程序旁边都没有 `.env`），也作为客户端运行。Windows 专门为它打开的控制台窗口会被关闭。
- **权限：** 本机管理员组的成员在没有管理员权限的情况下启动它时，它会请 Windows 以管理员权限重新启动自己；其他人会看到一条中英文消息，然后程序结束。第二次启动时，它通过图标的窗口找到正在运行的程序，请它打开窗口，而不会请求权限（图标接受来自无管理员权限程序的这条消息）。每台电脑只运行一个程序（`Global\TimeVault-Client`）；替换了自己的程序会等待旧程序结束。
- **数据：** `%ProgramData%\TimeVault\Client`，只有系统和管理员可以打开：`client.json`（设置；不认识的键会保留）、`client.log`（超过 5 MB 后保留为 `client.log.old`），以及 WebView2 的数据。登录凭据用 DPAPI 按本人的 Windows 账号加密；文件中从不保存其原文。
- **工作**（`client.Runner`）：同步（带上恢复文件夹和版本）、文件夹、主机的程序、逐个运行等待中的任务，然后运行计划已到期的文件夹（时间保存在 `client.json` 中，所以重启后既不会遗忘也不会重复）。任务会被领取，用备份引擎或 `restore.Manager` 运行，即使引擎没有输出也每 5 秒报告一次，在页面取消或主机不再运行它时停止，最后结束；程序在任务进行中结束时，只要还能通知主机，任务就以"已取消"结束。内容发送到主机，或写入电脑自己的共享文件夹（`repository.OpenWith`，分块）。登录失效后，程序会请求重新登录。
- **从主机更新：** 同步会说明主机的版本以及它是否提供自己的程序（主机提供的是它自己的程序，`server.Options.ClientProgram`）。版本不同的程序会在任务之间调用 `program`（版本、SHA-256、大小），用 `update.Download` 下载 `program/download`，用 `update.Swap` 替换自己（旧程序保留为 `.old-<版本>`），然后在后台重新启动。同一个版本在 6 小时内不会再次替换，所以程序与所称版本不符的主机不会让每台电脑一遍又一遍地下载。程序依据同一台主机给出的哈希进行检查，之后以管理员权限运行，所以**电脑只从通过 https 访问的主机接受它**；通过 http 时，窗口会显示版本不同，由 IT 部门安装新程序（这是在第 7 步运行真实程序时发现的：TimeVault 的页面没有 TLS）。目前还没有签名。
- **没有快照（VSS）。** 负责人于 2026-12-20 决定暂不做：客户端和服务器一样直接备份文件当前的状态（ADR 0003），并跳过被程序锁定的文件。`internal/vss` 仍留在代码中，但没有任何地方使用；备份引擎保留它的 `Snapshot` 接口。
- **随 Windows 启动：** 计划任务 `TimeVault\Client`（登录时、最高权限、`client --background`），在第一次登录时设置，可在窗口中打开或关闭。测试只检查它的参数。
- **窗口**（`internal/clientui`，仅限 Windows；它背后的工作是 `internal/clientapp`，没有窗口也能运行）：通知区域中的图标（左键单击打开窗口；菜单中有窗口、服务器上的备份和退出），以及一个 WebView2 窗口，它在第一次打开时创建，关闭时只是隐藏。窗口页面（`internal/clientui/web/index.html`，中英文，除非另选，否则使用 Windows 的语言）通过绑定的函数调用程序，这些函数在后台启动操作并立即返回；页面每 0.7 秒查询一次状态，只有状态变化时才重新绘制。页面包括：服务器和登录（Windows 账号，或工号和密码；"这台电脑替换我的旧电脑"，并填写旧电脑的名称）、电脑、账号、连接状态和空间；正在运行的任务及其进度和停止按钮；文件夹（用文件夹选择器添加、设置、打开和关闭、立即备份、上一次任务）；恢复文件夹、备份保存位置、搜索、随 Windows 启动；服务器上的备份（在浏览器中打开主机的页面，在那里启动恢复）、刷新、退出登录、关闭、退出程序。没有 WebView2 Runtime 时，程序会说明这一点，并只以图标继续运行。
- 尚未实现：签名的程序；除主机自身程序以外，为电脑选择程序版本的方式；在真实电脑上试用窗口。

### 3.8 1.5.0 版

由于个人电脑没有固定地址，还可能有防火墙，所以由客户端向主机建立 WebSocket 连接。主机通过它请求实时列表、搜索、内容是否存在以及恢复目标位置的状态，并在有任务时唤醒客户端。客户端运行 NTFS 索引，用于搜索和文件夹大小。组内的其他服务器通过主机发出请求；为此它需要自己的集群密钥。

实际建成的情况（1.5.0）：

- **用挂起的请求代替 WebSocket。** 电脑保持一个调用（`listen`）处于打开状态，主机一有事情就回答它，最迟在 25 秒后回答；电脑对每个请求再发一个调用（`answer`）作答。延迟与 WebSocket 相同，不需要新模块（第二台电脑的模块缓存里没有，而未经询问不会下载任何东西），也不需要修改 nginx。`internal/host/listen.go` 为每台电脑保存一条通道：等待中的请求（最多 64 个）、正在等待的页面（页面放弃的请求会被撤回），以及唤醒标记。电脑在监听期间以及之后 10 秒内算作已连接。
- **实时浏览。** 主机请求 `live`（文件夹编号和路径）；电脑用 `service.ReadLiveDir` 读取该文件夹（通过 `os.Root`，所以构造的路径无法离开该文件夹），只发送名称、大小和时间，绝不发送内容；主机用 `Reader.CompleteLive` 把它们与最新的恢复点对照标记，并列出已删除的内容。资源浏览器、`GET /api/v1/files` 和文件夹大小对电脑和对服务器一样可用。没有在监听的电脑回答 `503` `client_offline`，资源浏览器会说明它的历史在时光机中。
- **搜索。** 主机请求 `search`；电脑用它的 NTFS 索引搜索（`service.SearchIn`，结果相对于该文件夹）。索引**默认开启**，和服务器自 1.0.1 起一样（负责人于 2026-12-20 决定）；本人可以在窗口中关闭它（"让服务器可以搜索我的文件夹"），关闭后搜索回答 `search_unavailable`，文件夹没有大小。
- **按计划备份前先问索引。** 和服务器的调度器使用 `scheduler_probe` 时一样，电脑在按计划备份前先询问它的索引（`client.Runner.unchanged`），满足以下条件时跳过扫描：该文件夹上一次完整扫描不到 24 小时、使用的是现在的文件夹和排除规则、并且采集了每个文件，而索引看到此后没有任何创建、修改、重命名或移动（留 5 分钟余量），项目数也和那次扫描之前一样（删除只体现在数量上）。这时间隔重新开始计时，窗口会说明索引没有发现变化。扫描记录保存在 `client.json` 中（`walks`）。其他任何情况，包括索引没有回答，都照常扫描。于 2026-12-20 应负责人要求加入。
- **立即备份。** 在页面上为电脑排队备份或恢复时会唤醒它：监听以 `wake` 结束，电脑立即同步，并在一秒内开始任务，而不是在 15 秒之内。
- **通过主机。** 组内的其他服务器用带签名的服务器间 API 询问主机，使用操作 `client-live` 和 `client-search`（而不是 `live` 的一个字段：1.4.0 的主机会忽略该字段，并以它自己编号相同的文件夹作答）。主机自行判断调用中的人员（`loadSourceAt`）。两台服务器都需要自己的集群密钥。
- 尚未实现：内容存放在自己共享文件夹中的电脑的内容是否存在，以及恢复目标位置的状态（预览仍然只根据目录库规划）。

### 3.9 1.5.1 版

2026-12-20，负责人让人在第一台电脑上对照七个决定检查了 1.5.0，当时它还没有交给任何人使用。发现的问题都在那台电脑上修复（负责人的决定：不再去别的电脑上做，也不启用 VSS）。错误本身列在 [changelog.md](./changelog.md) 中；设计上的变化如下：

- **决定 1 中的"除非本人授权"：** 原来没有任何地方可以授权。现在所有者可以在主机的页面上授权（`internal/server/pages_share.go`、`host.SetAccess`）：为某个文件夹授予"浏览"或"备份"，对象是账号或所有已登录的人，不能是访客，也不能授予"完全控制"。恢复到这台电脑需要"备份"权限（`actions.restoreLevel`）。`Page.ShowPhysical` 只向所有者显示电脑的真实文件夹。
- **决定 2：** 已关闭的文件夹也可以恢复（`Host.ClaimCall`），因为接管之后文件夹就是关闭的。
- **决定 6：** 电脑自己共享文件夹中的内容由电脑清理（`Host.queueSweep`，给电脑的 `prune` 任务）和校验；主机上的内容由主机校验（`internal/host/verify.go`）。
- **网络时断时续。** `client.Conn` 会重发任务的调用（`RetryFor`，`ReportWithin` 的三分之二，后者从 2 分钟改为 30 分钟）。重发的目录库写操作、领取、恢复项和结束都能被识别。流（`client.stream`）没有整体时限，只限制沉默的时间。恢复所用的目录清单会先完整读取，再写第一个文件。`Runner.tryAgain` 会尽快重试失败的计划备份。
- **重新启动的电脑会说明自己没有在运行任务**（`SyncRequest.Idle`），所以它丢失的任务会立即结束；在页面上取消的任务，如果电脑没有应答，也会立即结束。
- **被中断的备份已存的内容保留一周**（`sweepView`）；空间不足（`quota`、`no_space`）时会立即归还，下一次重试在一天之后。
- **更新：** 用带签名的发布版本代替"仅限 https"（[ADR 0023](./adr/0023-signed-releases.md)）。
- **挂起的请求**（`listen`）继续代替 WebSocket：已告知负责人，延迟相同。
- **仅在云端的文件**由 `backup.Config.SkipCloudOnly` 跳过，不再只在使用快照时跳过。服务器仍像以前一样读取每个文件。

尚未完成：在页面上修改电脑文件夹的设置（只能设置谁可以看到它）、`children` 预先发送一部分目录树，以及恢复文件夹位于用户配置文件夹之内时备份整个用户配置文件夹（主机会拒绝这种重叠，需要先移动恢复文件夹）。

## 4. 已完成的部分

除 `internal/chunk`、`internal/repository` 和 `internal/vss` 之外，所有测试都需要 PostgreSQL。

| 部分 | 文件 | 状态 |
|---|---|---|
| 按内容把文件切成块（256 KiB 到 4 MiB，平均 1 MiB） | `internal/chunk/`（新增） | 已编写。在第一台电脑上约 2 GB/s。全部测试通过；固定切分边界的那个测试的预期值取自第一台电脑上的一次运行，在第二台电脑上也通过了。 |
| 支持分块的仓库：8 MiB 及以上的文件存为一个清单和若干块；`Open`、`Stat`、`Check`、`Verify`、`Delete` 同时支持两种形式；`SweepChunks` 删除没有清单引用的块；`Usage` | `internal/repository/chunks.go`、`chunks_test.go`（新增）、`repository.go` | 已编写，测试通过。只有使用 `repository.OpenWith(root, Options{Chunked: true})` 时才启用；服务器使用 `Open`，仍像以前一样整个存储文件。 |
| 引擎改用接口，不再直接依赖本机存储；快照接入点；快照中无法显示的云端文件（OneDrive）改为从实时文件系统读取；从快照读取的恢复点标记为 `vss` | `internal/backup/ports.go`（新增）、`engine.go`、`scan.go`、`capture.go`、`verify.go`、`retention.go` | 已编写。原有的测试通过。`snapshot_test.go` 中的三个新测试在第一台电脑上两次被结束，**在第二台电脑上通过了**（`TestABackupReadsTheSnapshot`、`TestWhatTheSnapshotCannotShowIsReadLive`、`TestABackupIntoPieces`）。它们用一个文件夹代替快照，不是真实的快照。 |
| 由别处持有的备份源锁；提交恢复点时设置其一致性 | `internal/catalog/points.go`、`types.go` | 已编写，原有的测试通过。 |
| 恢复改用接口；只做计划的模式，用于目标在另一台电脑上的情况 | `internal/restore/restore.go`、`execute.go`、`restore_test.go` | 已编写，原有的测试通过。新模式由 `TestARemoteManagerOnlyPlans` 测试（已通过）：计划既不查看目标位置，也不询问仓库；`Confirm` 正常；`Execute` 拒绝执行，不写入任何内容。 |
| 通过 Windows 接口（`IVssBackupComponents`）创建卷快照 | `internal/vss/`（新增） | 已编写。在第一台电脑上多次从真实快照中读取了被锁定的文件，每次 1.5 到 6 秒。**尚未接入引擎。** 创建真实快照的测试只有在 `TIMEVAULT_TEST_VSS=1` 时才运行（见第 6 节）。 |
| 客户端的登记表：登记表第 3 版的迁移、读取契约 2、账号、登录凭据、接管（见第 3.2 节） | `migrations/cluster/0003_clients.sql`、`internal/cluster/clients.go`、`pcs_test.go`（新增）、`registry.go`、`group.go` | 在第二台电脑上编写，测试通过：客户端的命名；契约为 1 的客户端行被拒绝，客户端也不会被当作服务器读取（按 1.3.0 的读法也一样）；账号的空间；登录凭据及其失效；接管；第 2 版登记表的升级；以及只有 3.2 所列权限的主机角色。从第 4 步的第一部分起由主机使用。 |
| 主机第一部分：协议、客户端的登录和在线报告（见第 3.4 节） | `internal/clientapi/`（新增）、`internal/host/`（新增）、`internal/server/client_api.go`（新增）、`server.go`、`internal/config/config.go`（`TIMEVAULT_CLIENT_ROOT`）、`cmd/timevault-server/main.go`、`configs/timevault.example.env` | 在第二台电脑上编写，测试通过：新客户端得到它的行、带目录库的 schema 和仓库文件夹；同一台电脑再次登录；另一个账号用这台电脑；接管时停用文件夹并结束旧的登录；另一台主机的客户端；`sync` 和 `revoke`；以及通过 HTTP 的各种拒绝（密码错误、未开通的账号、本机管理员、错误的请求体、`text/plain`）、审计事件，和不保存客户端的服务器。**没有用真实程序试过：** 还没有客户端程序。 |
| 主机第二部分：内容存放位置（`setup`）和客户端的文件夹（`sources`）（见第 3.4 节） | `internal/host/sources.go`（新增）、`host.go`（每个客户端一个连接池）、`internal/backup/source.go`（`PrepareRemoteSource`，把文件夹的检查从磁盘检查中分离出来）、`remote_source_test.go`（新增）、`internal/cluster/clients.go`（`SetPCStorage`）、`internal/clientapi`、`internal/server/client_api.go` | 在第二台电脑上编写，测试通过：把另一台电脑的文件夹当作路径检查（相对路径、共享、与其他文件夹或恢复文件夹重叠、同一个文件夹再次添加）；选择共享文件夹再改回，已有备份后被拒绝；添加、列出和更改文件夹，提高上限，拒绝降低，备份后文件夹固定，客户端的审计记录；通过 HTTP 的相同流程和错误键；以及加上 `storage` 和 `storage_path` 后的 3.2 权限。 |
| 主机第三部分：客户端的任务（见第 3.4 节） | `internal/host/jobs.go`（新增）、`jobs_test.go`（新增）、`host.go`（首次使用时的恢复、3 个连接的连接池）、`internal/jobs/jobs.go`（`Enqueue` 和 `Queued` 改为函数）、`internal/backup/gate.go`（导出 `Gate`，新增 `TryEnter`）、`internal/clientapi`、`internal/server/client_api.go`、`cmd/timevault-server/main.go`（`Host.Run`） | 在第二台电脑上编写，测试通过：启动、重复启动、已停用或不存在的文件夹；领取时持有锁和闸门，一次只运行一个任务；报告及其检查；succeeded、unchanged、failed 和 canceled 四种结束方式，未完成的恢复点被清除，锁和闸门被释放；用测试时钟验证的 2 分钟期限；主机异常结束后的恢复，以及主机停止时结束任务；被接管停用的文件夹中排队的任务；以及通过 HTTP 的相同流程。**没有运行竞态检测**（它需要 C 编译器，第二台电脑上没有）。 |
| 主机第四部分：通过 HTTP 访问的目录库，以及客户端的第一部分（见第 3.4 节） | `internal/host/catalog.go`（新增）、`jobs.go`（任务的恢复点、等待读操作完成）、`internal/client/`（新增：`client.go`、`catalog.go`、`report.go`、`client_test.go`）、`internal/clientapi`（目录库调用）、`internal/server/client_api.go`（含流式遍历）、`server.go`（目录库调用 32 MiB）、`client_backup_test.go`（新增） | 在第二台电脑上编写，测试通过：**`internal/backup` 的真实引擎通过 `client.Catalog` 和主机的 HTTP 备份测试中的一个文件夹**，内容写入它自己的仓库（相当于共享文件夹）：第一个恢复点有 3 个文件和 2 个文件夹；第二个恢复点有一个文件被修改、一个新增、一个文件夹被删除（在第一个恢复点中保留）；以及一次没有变化的计划备份，不记录任何内容。目录库的各种拒绝（没有运行中的任务、第二次 begin、其他恢复点或前一个恢复点、不属于任何文件夹的节点、不在该文件夹下的版本、已存在的新增名称、没有 SHA-256 的文件、无效的名称、错误的清单、没有提交就报告成功）；超过 1 MiB 的目录库调用被读取，同样大小的其他调用被拒绝；以及 `internal/client` 中大文件夹的分批、遍历的结束行、not found 对应 `catalog.ErrNotFound`、报告器。**没有运行竞态检测。** |
| 主机第五部分：客户端的内容（见第 3.4 节） | `internal/host/content.go`（新增）、`content_test.go`（新增）、`host.go`（仓库、`MinFree`）、`internal/client/repository.go`（新增）、`client.go`（`Download`）、`internal/cluster/clients.go`（`AddPCUsage`，`PCReport.UsedBytes` 改为指针）、`internal/clientapi`、`internal/server/client_api.go`、`server.go`（内容的大小限制） | 在第二台电脑上编写，测试通过：**真实引擎通过 `client.Repository` 把内容存到主机上完成备份**：四个文件，其中一个 9 MiB 的文件分块存储；修改其中几个字节后发送的数据少于 6 MiB；从大文件中间开始下载；超出账号上限的备份以 `507` `quota` 失败。在 `internal/host` 中：对象、块和块列表的哈希检查，块列表先于块到达时被拒绝，从分块文件的中间读取，空间计数，账号上限和磁盘剩余空间，只为正在运行的任务接收内容，以及不接收使用自己共享文件夹的客户端的内容；协议的各项限制与仓库一致。**没有运行竞态检测。** |
| 主机第六部分：客户端的维护（见第 3.4 节） | `internal/host/maintain.go`（新增）、`maintain_test.go`（新增）、`jobs.go`（备份后的上限、`Run` 中的维护）、`sources.go`（带 `confirm_prune` 的降低上限）、`host.go`（后台工作）、`internal/clientapi`（`confirm_prune`）、`internal/server/client_api.go` | 在第二台电脑上编写，测试通过：未确认的降低上限被拒绝，确认后在后台执行，被删除版本的内容被清扫且只清扫它，空间重新统计为仓库的实际字节数；已删除文件在保留天数后连同内容过期，但文件夹正在备份时不会（跳过该文件夹和清扫），第二次执行什么都不做；通过 HTTP，电脑备份之后立即应用一个版本的上限，被替换版本的内容从主机上消失。**没有运行竞态检测。** |
| 第 4 步的其余部分：单点登录、恢复任务、取消（见第 3.4 节） | `internal/server/sso.go`（`ssoResolve`）、`client_api.go`、`internal/host/restore.go`（新增）、`jobs.go`、`catalog.go`、`content.go`、`internal/client/restore.go`（新增）、`repository.go`（`Open`）、`report.go`、`internal/clientapi` | 在第二台电脑上编写，测试通过：电脑的单点登录（等待中；成功且登录凭据可用；结果用过即失效；未开通的账号；主机没有单点登录），登录页的测试没有变化；**在主机上规划、由电脑上真实的 `restore.Manager` 执行的恢复**，内容在主机上，其中一个 9 MiB 的文件按块读取，各项结果和审计事件都已记录，错误的确认和未确认的覆盖都被拒绝。**没有运行竞态检测。** |
| 页面（第 5 步，见第 3.3 节） | `internal/cluster/group.go`（`Clients`、`Entry.Client`）、`internal/server/reach.go`、`access.go`、`actions.go`（新增）、`pages_clients.go`（新增）、`i18n_clients.go`（新增）、`pages_backup.go`、`pages_browse.go`、`pages_restore.go`、`api.go`、`render.go`、`scope.go`、`server.go`、`internal/audit`（`client.account`）、`web/templates/clients.html`（新增），以及 `backups`、`history`、`versions`、`restore_preview`、`job` 和 `layout` 中的表单 | 在第二台电脑上编写，测试通过：电脑文件夹的私密性（见 3.3）；在主机上，所有者立即备份、任务页面、取消排队中和运行中的任务、时光机中的恢复表单以及通过 API 恢复，管理员被拒绝；电脑和账号的页面与 API 不显示任何文件夹，开通、修改和取消账号，未知工号被拒绝，非管理员什么都得不到；所有文字都有两种语言。**没有在浏览器中试过**，也没有运行竞态检测。 |
| 电脑上的程序（第 6 步，见第 3.7 节） | `internal/client/runner.go`（新增）、`program.go`（新增）、`report.go`（`Shown`）、`internal/clientapp/`（新增：`app.go`、`settings.go`、`update.go`）、`internal/clientui/`（新增，Windows：`run_windows.go`、`system_windows.go`、`winapi_windows.go`、`web/index.html`）、`internal/clientapi`（`program`、`program/download`；同步会说明存放位置和主机的版本）、`internal/server/client_program.go`（新增）、`client_api.go`、`server.go`、`cmd/timevault-server/client*.go`（新增）、`main.go`、`go.mod`（`github.com/jchv/go-webview2`，来自模块缓存） | 在第二台电脑上编写，测试通过：**程序对真实主机的测试**：地址、错误的密码、登录（设置文件中没有其原文）、按计划立即备份的文件夹、立即备份、在页面上请求并由程序写入其恢复文件夹的恢复、主机结束登录后再次登录被拒绝、重新开通后（同一个客户端）再登录并退出登录；通过浏览器用 Windows 账号单点登录，以及没有单点登录的主机；程序被替换为主机的程序（经过检查、保留旧程序、重新启动），同一版本不再重复替换；设置会保留不认识的键并拒绝损坏的文件；只有在没有服务器设置时才作为客户端启动；DPAPI；计划任务的参数；每条消息都有两种语言的文字。窗口页面在开发工具的浏览器中用替代函数试过：各种状态、两种语言、文件夹表单和一条错误。**没有启动真实的程序**（它需要管理员权限），没有在真实电脑上打开窗口，也没有运行竞态检测。 |
| 第 7 步：真实程序、文档、1.4.0 版 | `internal/server/peer.go`、`pages_browse.go`、`server.go`、`i18n_clients.go`（`errClientLive`）、`web/templates/backups.html`（电脑不提供校验）、`internal/clientapp/app.go`（`InsecureUpdates`、`UpdateBlocked`）、`internal/clientui/web/index.html`、`cmd/timevault-server/main.go` 和 `winres/winres.json`（1.4.0）、`docs/adr/0021`、`0022`（新增）、`docs/api.md`、`architecture.md`、`runbook.md`、`security.md`、`changelog.md`、`mvp-status.md`、`README.md`、`adr/README.md` | 服务器程序对临时数据库运行，用替代程序代替用户目录，客户端的工作部分对它运行，在开发工具的浏览器中查看（见 `mvp-status.md` 的 1.4.0 版）。发现并修复：对电脑的文件夹提供校验，而这会校验本服务器上编号相同的文件夹；电脑当前文件的提示错误；**电脑从通过 http 访问的主机更新**，现在会被拒绝（程序以管理员权限运行，而哈希来自同一台主机）。每一项都有测试；全部测试通过（29 个包）。没有运行：客户端程序本身（需要管理员权限）。 |
| 1.5.0 版（见 3.8） | `internal/host/listen.go`（新增）、`jobs.go` 和 `restore.go`（唤醒）、`internal/clientapi`（`listen`、`answer`、各种请求）、`internal/client/listener.go`（新增）、`internal/clientapp`（与运行器一起启动的监听器、`Searchable`、`Index`）、`internal/clientui`（NTFS 索引、开关）、`internal/service/live.go`（`ReadLiveDir`、`CompleteLive`、`FillFolderSizes`）和 `service.go`（`SearchIn`）、`internal/server/client_live.go`（新增）、`peer.go`、`client_api.go`、`server.go`、`internal/cluster/peer.go`（`client-live`、`client-search`） | 在第二台电脑上编写，测试通过：主机的通道（请求到达正在监听的电脑、只有该电脑能作答、拒绝、页面放弃的请求被撤回、唤醒立即结束监听、没有登录凭据不能监听）；主机上来自电脑磁盘的实时浏览（修改、新增、已保护、已删除、子文件夹、不存在的文件夹、离开文件夹的路径）、使用和不使用索引的搜索、管理员被拒绝、没有在监听的电脑；在页面上请求的备份立即开始；**其他服务器通过主机实时浏览和搜索电脑**，在那里管理员被拒绝，主机拒绝为管理员发出的签名调用，以及不保存电脑的服务器不认识该调用。带新开关的窗口页面在浏览器中查看过。**没有在真实电脑上运行**（需要管理员权限），没有运行个人电脑上的 NTFS 索引，也没有运行竞态检测。 |

在编写 `internal/vss` 之前，`backup`、`restore`、`catalog`、`repository` 和 `service` 这几个包的最后一次测试是通过的。

**第二台电脑上的全部测试**（Go 1.27.4，`dev-db.ps1` 的私有 PostgreSQL 18，没有管理员权限的窗口，`go vet ./...` 没有问题）：`go test ./... -count=1` 运行了五次。四次所有包都通过。有一次 `internal/service` 中的 `TestBackupFinishIsAuditedWithItsDuration` 失败；它单独运行五次都通过，在另外四次全部测试中也通过。之后的一次全部测试中它又失败了一次，这次的错误信息说明了原因：对已不存在的文件夹的备份会立即失败，而在 Windows 上 Go 的时钟可能以最多约 16 ms 的步长前进，所以这次备份测得的时长为零，审计记录把它当成"没有计时"。这个问题在本分支之前就存在。已在 `internal/service/service.go` 中修复：`recordTimed` 对计时的操作至少记录 1 ms，而 `record`（没有时长的事件）不再经过它。之后该测试连续通过了 20 次。在那里被跳过的有：创建符号链接的测试（没有创建符号链接的权限）、NTFS 索引的实时测试（需要管理员权限），以及 `internal/vss` 中创建真实快照的两个测试（没有设置 `TIMEVAULT_TEST_VSS`，而且同样需要管理员权限）。

代码中已经作出、值得了解的选择：

- **创建快照时不通知写入程序**（`VSS_CTX_FILE_SHARE_BACKUP`）：通知时需要 13 秒，不通知时为 1.5 到 6 秒。文件的状态相当于那一刻突然断电。
- **绝不通过 `vssadmin` 或 WMI 删除快照。** 使用的是程序释放后由 Windows 自动删除的类型。有一个崩溃的测试程序留下了快照，至少保留了几分钟；没有查明它是否会在电脑下次重启之前消失。
- **没有清单引用的块会保留 7 天**，这样大文件的首次备份中断后可以接着做，而不是从头开始。
- 遇到损坏的清单时，`SweepChunks` 会在删除任何内容之前停止。

## 5. 接下来的步骤

1. ~~在新电脑上：先运行 `go test ./internal/chunk ./internal/repository`，再运行第 4 节涉及的包，最后运行全部测试。~~ 已于 2026-12-20 完成（见第 4 节）。
2. ~~为只做计划的恢复模式补充测试~~（已完成）；~~把 `internal/vss` 接入 `backup.Config.Snapshot`~~：暂不做，由负责人于 2026-12-20 决定（决定 3）。
3. ~~登记表：迁移 `0003_clients.sql`、读取契约 2、`internal/cluster` 中的函数。~~ 已于 2026-12-20 完成（见第 3.2 节和第 4 节）。
4. 主机：协议包、托管的客户端、任务、目录库、内容、空间上限、每日维护。**已于 2026-12-20 完成**，但以下各项除外：`children` 预先发送一部分目录树、删除使用自己共享文件夹的客户端的内容（由电脑执行的任务），以及电脑文件夹的校验。页面通过 `internal/host` 处理电脑的文件夹，而不是为每个客户端建一个 `service.Service`（见 3.3）。
5. 页面：私有文件夹、处理客户端的文件夹、客户端列表和已开通账号列表。**已于 2026-12-20 完成**，但不包括从页面修改电脑文件夹的设置和共享，也还没有在浏览器中检查过（见 3.3）。
6. 客户端：通过 HTTP 访问的目录库和仓库、运行器、权限、窗口、更新。**已于 2026-12-20 完成**（见 3.7），但不包括签名的程序，以及在真实电脑上运行真实的程序（这需要有人给它管理员权限）。
7. 用真实程序对临时数据库运行一遍；文档（决策记录 0021 对应客户端、0022 对应分块，以及 `api.md`、`architecture.md`、`runbook.md`、`security.md`、`changelog.md`）；1.4.0 版。**已于 2026-12-20 完成**（见第 4 节和 `mvp-status.md`），但不包括以管理员权限运行客户端程序本身（程序的资源文件已随 1.5.0 重新生成）。然后是 1.5.0（见 3.8）。
8. 1.5.0 版：电脑的实时浏览、搜索和立即备份，组内的其他服务器也可以使用。**已于 2026-12-20 完成**（见 3.8），但不包括电脑自己共享文件夹中内容是否存在，以及恢复目标位置的状态。

## 6. 安全软件：运行测试之前请先阅读

2026-12-20，在第一台电脑上，**Cortex XDR 两次结束了终端以及从中启动的所有程序**：

| | 第一次，10:40 | 第二次，12:33 之后 |
|---|---|---|
| 当时正在运行 | `go test ./internal/backup -run 'Snapshot\|Pieces\|ReadLive'` | 同一条命令 |
| 之前不久发生过 | 测试程序创建了几次真实快照，并通过 PowerShell 查询了三次快照列表 | 没有这类操作；创建真实快照的测试当时已经关闭 |

在没有 Cortex XDR 的第二台电脑上，同一条命令和全部测试都运行完毕，没有被结束（见第 4 节），所以测试本身不会中途停止。但这并不能说明 Cortex 触发的是哪条规则。

**原因尚不清楚。** 电脑的事件日志里没有相关记录；要知道是哪条规则，需要查看该软件本身或它的控制台。真实快照不可能是唯一的原因，因为第二次并没有创建快照。这条命令中可能的原因有：由测试程序用 `mklink` 创建联接的那个测试；没有签名、每次重新编译的测试程序；写入并删除大量随机内容的文件；程序中含有快照接口的名称。

应该怎么做：

- **向负责 Cortex 的人**询问是哪条规则，并申请开发用途的例外，之后再运行这些测试。不要想办法绕过它。
- 在此之前不要设置 `TIMEVAULT_TEST_VSS`，也不要通过 WMI 或 PowerShell 查询快照列表。
- **这也关系到产品本身。** 客户端以管理员权限运行、创建快照、读取一个人的全部文档并发送到服务器。安全软件可能在每台电脑上拦截它。把客户端交给其他人之前，需要得到负责部门的同意，程序很可能还需要签名。如果得不到同意，就要重新考虑第 3 项决定：引擎已经支持在没有快照时继续，按文件当前的状态读取，并跳过被锁定的文件。**负责人于 2026-12-20 决定：暂不使用快照**（决定 3）；NTFS 索引和服务器上一样默认开启。

## 7. 准备新电脑

- Go 1.25 或更新的版本（之前用的是 1.27.4），以及供测试使用的 PostgreSQL。绝不要让测试连接正在使用的数据库。
- PostgreSQL 不能从管理员权限的窗口直接启动，要用 `pg_ctl` 启动。
- `TIMEVAULT_TEST_DATABASE_URL` 必须在运行 `go test` 的同一个窗口中设置。**没有它时，需要数据库的测试会被跳过，而该包仍显示 `ok`。** 拿不准时加上 `-v`。
- 其余内容见 [runbook.md](./runbook.md#测试)。
