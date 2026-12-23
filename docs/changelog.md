# English

## Overview

What changed in each version of TimeVault, and what to do when upgrading. The newest comes first.

## 1.5.5

The theme, the language and Sign out are buttons of the header again ([ADR 0026](./adr/0026-theme-language-and-sign-out-back-in-the-header.md)).

### Changed

- **The header:** a signed-in account has the sun/moon button, EN / 中文 and Sign out directly in the header, as before 1.5.4; the name only shows who is signed in and no longer opens a menu. The menu **Manage** and the button **Aa** stay.
- **Large text or a narrow window:** the header gives way in steps (the name becomes the picture, the word TimeVault its mark, the tabs their icons, then the tabs get a line of their own). The steps follow the text size, so the buttons stay in the window, for example at 200 % on a 1920 screen.

### Fixed

- On a narrow window the header hid the picture of the account together with the name and left an empty pill; the picture stays now.

### Upgrading

Nothing to do.

## 1.5.4

The pages use the whole screen, the header is shorter, the text can be made larger or smaller, and the details of the audit log can be read ([ADR 0025](./adr/0025-full-width-header-menus-text-size-audit-details.md)).

### Changed

- **The whole width of the window:** tables and lists grow with the screen (1920 and 4K); forms, number fields and running text keep a width that reads well, and the user guide stays in the middle.
- **The header:** Explorer, Time Machine, Backups and Servers stay tabs; Audit, Settings and Status (and for administrators Computers and Permissions) are in the menu **Manage**; the theme, the language and Sign out are in the menu that opens with your name. Visitors keep the theme, the language and Sign in in the header.
- **Text size:** the button **Aa** makes all text 50 % to 200 % of its size; the browser remembers the choice.
- **Audit log:** the details of an event are on a line of their own under it, one line per fact and per entry of a list, the long ones folded behind their first line; the column Target names the kind of thing (Folder, Job, Share ...). The API is unchanged.
- Smaller fixes found on 1920 and 4K screens: number fields no longer stretch across the form, the buttons of the Permissions and Computers forms keep their size, a long target or detail wraps instead of widening the table.

### Upgrading

Nothing to do. A link or bookmark to `/audit`, `/settings` or `/status` keeps working; only the place of their buttons changed.

## 1.5.3

Shares, local groups and NTFS permissions of the server are set in TimeVault instead of Explorer ([ADR 0024](./adr/0024-windows-shares-and-permissions.md)). It also carries 1.5.2, which was not released.

### Added

- **The Permissions page** (administrators, on Windows): the shares of the server (with the monitored folders in each) and its local groups, read from Windows each time. Share a folder (it lets Authenticated Users connect; the NTFS permissions decide the rest), change a share's remark and share permissions, stop sharing it.
- **NTFS permissions of a shared folder and of every folder in it:** Read, Modify and Full control for local groups, domain groups and people (an employee ID stands for `<domain>\<ID>`); entries of another kind are kept as they are; "take the permissions of the folder above" can be switched off (the entries are copied). SYSTEM and Administrators always keep full control. A change is written in the background, one at a time; the page tells while it runs and how it ended.
- **Local groups:** make and delete them and change their members; the groups of Windows itself are shown only.
- **Audit:** eight new actions (`share.create`, `share.update`, `share.delete`, `permission.request`, `permission.finish`, `group.create`, `group.delete`, `group.member`) with the lists before and after; only administrators see them.

### Not included

- Shares of Windows itself, junctions, the top of a drive and the Windows folder; renaming shares or groups; a JSON API for these pages (see the ADR).

### Upgrading

- Nothing to migrate: the database does not change. TimeVault must run with administrator rights, as it does for the NTFS index; otherwise the page says so.
- Making and removing shares and groups and changing members were not run by the automatic tests; test them once by hand on s3 ([runbook.md](./runbook.md#windows-shares-and-permissions)).
- The update **to** 1.5.3 is made by the program that runs now: close folder windows on the folder of the program while it happens, and restart the service if it fails.

## 1.5.2

An update that was downloaded and examined could stay undone: on 2026-12-20 one of two servers did not put 1.5.1 in place.

### Fixed

- **A new program that something holds is put in place all the same.** A virus scanner, or a folder window that shows the folder of the program (also over a share), may hold `timevault.new.exe`, and Windows does not let a held file be renamed. A copy of the examined program, `timevault.next`, takes the place of the running one now ([ADR 0014](./adr/0014-self-update-from-a-release-manifest.md)).
- **An installation that fails is tried again at the next look,** without a new download, and is logged and audited once. Until 1.5.1 the release was given up until the service was restarted.
- **The client on people's computers** uses the same code. When something is in the way it tries again after 10 minutes and keeps the download, instead of downloading the program again with every sync.

### Upgrading

The update **to** 1.5.2 is still made by the program that runs now. Close the folder windows on the folder of the program while it happens; when it fails, restart the service, and it is tried again.

## 1.5.1

Faults of the client for people's computers that a review of 1.5.0 found before it was given to anybody, and what was missing from the decisions (client-plan.md, 3.9).

### Fixed

- **After a take-over nothing could be restored:** the folders are switched off then, and a restore of a folder that is off was canceled. Only backups are now.
- **A restore of more than ten minutes was cut off,** and so was a single file that took longer; nothing went on where it stopped. There is no limit for the whole any more, and a download goes on after a break.
- **One lost call ended a backup,** a notebook that slept for two minutes lost its job, and the next try came only after the whole interval. Calls are made again for about 20 minutes, a job may be silent for 30, and a scheduled backup that failed is tried again after 5 minutes, then 15, 30, 60 and so on.
- **What an interrupted backup had stored was deleted within 6 hours,** so a first backup that was interrupted began anew. It stays for a week now; content that the catalog never heard of is found and swept too.
- **The program did not start on battery, ended when the power was unplugged, and ended after three days,** because of the defaults of the Task Scheduler.
- **The form of a folder** saved the old limit when a lower one was confirmed, and lost what was typed when the state changed. A folder that is gone can be switched off.
- **The Computers page** showed a computer as offline while it ran a long backup, and as just heard of after each maintenance although it was off; the maintenance also made the host forget the restore folder of the computer.
- **The real folders of a computer** were shown to an administrator with whom a folder was shared, and not to its owner.
- **Files that are only in the cloud (OneDrive)** were to be left out only with a snapshot, which the client does not make: a backup would have downloaded them.

### Added

- **Sharing a folder of a computer:** its owner says on the host's Backups page (**Share**) who else may see it, administrators included; `PUT /api/v1/client-sources/{id}/access`. A restore writes to the owner's computer, so it needs **Back up** there.
- **Signed releases** ([ADR 0023](./adr/0023-signed-releases.md)): the computers update themselves over http too, and take only a newer program with the signature of a release. `scripts\release.ps1` signs with the release key (`TIMEVAULT_RELEASE_KEY`).
- **Verify** for the recovery points of a computer, and the **cleanup of a computer's own shared folder (NAS)**, where the content of deleted versions stayed for good before.
- A new folder is proposed with a backup a day, 180 days for deleted files and the excludes of the servers. An address without `http://` or `https://` is tried with both.

### Upgrading

1. Put the line `TIMEVAULT_RELEASE_KEY=<file>` into `.env` of the build computer (runbook.md, **Making a release**) and release as before. The servers of 1.2.1 and later take the release; there is no migration besides those of 1.3.0 and 1.4.0.
2. A program of 1.4.0 or 1.5.0 on a person's computer is replaced by hand once. Switch **Start with Windows** off and on again in its window, so that the scheduled task is made anew.

## 1.5.0

The live view, the search and an immediate "Back up now" of people's computers (client-plan.md, 3.8).

### Added

- **The current files of a computer** on the Explorer and in `GET /api/v1/files`, read from the computer's disk while it is connected, marked against its newest recovery point, with what was deleted since. The host asks the computer over a call that the computer keeps open (`listen`, `answer`); a computer that is not connected answers `503` `client_offline`.
- **The search of a computer** with its own NTFS index, as on the servers: on by default, and the person can switch it off in the window (**Make my folders searchable on the server**); with it the folders also show the sizes of their subfolders.
- **Scheduled backups ask the index first:** a computer does not scan a folder in which its index sees no change since the last complete scan (at least one complete scan a day), as a server does with `scheduler_probe`.
- **Back up now at once:** a backup or a restore queued on the pages wakes the computer up, and it starts within a second instead of within 15 seconds.
- **Another server of the group** shows the current files and the search of a computer through its host, with the new server-to-server operations `client-live` and `client-search`.

### Changed

- The client makes no snapshots (VSS) for now; the switch for them is gone from its window (decided on 2026-12-20).
- The version number is 1.5.0, also in the file properties of the program (its resource file was regenerated), which now describe it as "TimeVault (server and client)".

### Upgrading

1. Update the hosts and the other servers (their order does not matter; a server that does not know the new operations answers `404`, and the pages say that the computer cannot be asked), then the computers: from a host reached with https they update themselves.
2. For the live view through another server, both servers need their cluster key (`TIMEVAULT_CLUSTER_KEY`), as for the live view of another server's folders.
3. The computers keep the NTFS index of their monitored folders unless their owner switches it off. They make no snapshots (VSS): the option of 1.4.0 is gone, and a backup reads the files as they are, as on the servers.

## 1.4.0

People's computers can be backed up to a server of the group, with the client that is the server's own program ([ADR 0021](./adr/0021-clients-on-peoples-computers.md)), and large files of the computers are stored in pieces ([ADR 0022](./adr/0022-large-files-are-stored-in-pieces.md)). Live view, search and an immediate "Back up now" of a computer follow in 1.5.0.

### Added

- **The client.** `timevault-server.exe` started without a command and without any setting of a server, or with `timevault-server client`, is the program on a person's computer: an icon in the notification area and a window in English and Chinese (it needs the Microsoft Edge WebView2 Runtime). It needs administrator rights (a member of the local administrators is asked by Windows; anybody else gets a message), starts with Windows by the scheduled task `TimeVault\Client`, signs in with the Windows account or the employee ID and password, keeps a list of folders with their schedule and limits, backs them up, runs the restores asked for on the pages into its restore folder, and can take over the backups of an old computer of the same person. Its data is in `%ProgramData%\TimeVault\Client`, with the sign-in sealed by DPAPI.
- **Hosts.** A server in the register with `TIMEVAULT_CLIENT_ROOT` keeps clients: for each computer a schema `tv_pc_<name>`, a repository folder (or the computer's own shared folder for the content), its jobs, its catalog, its content within the limit of space of the account, and a maintenance every 6 hours (old versions, deleted files, sweep, space). The protocol is below `/api/client/v1/` (see api.md).
- **The Computers page** for administrators (`/clients`, `GET /api/v1/clients`): the computers with owner, host, state, version, space and when they were last heard of, never their folders; the accounts that may use the client, allowed one by one with a limit of space (200 GiB unless set), changed and taken away on the page or with `POST` and `DELETE /api/v1/client-accounts`, audited as `client.account`.
- **The folders of a computer on the pages.** Its owner sees them with full control on the Backups, Time Machine, versions, job and Audit pages, and on its host backs them up now, cancels their jobs and restores them onto the computer; administrators and everybody without a grant see nothing of them. Another server of the group shows their history only.
- **Updates of the computers from their host.** A host offers its own program; a computer that reaches its host with https takes the host's version by itself. Over http the window says that the versions differ.
- **Large files in pieces** (`internal/chunk`): files of 8 MiB and more in the repositories of the computers are stored as lists of pieces, so a new version stores only what changed.
- The register gets version 3 (migration `migrations/cluster/0003_clients.sql`, read contract 2 for the computers): the kind of a member, the owner, host and storage of a computer, the allowed accounts and the sign-ins of the computers.

### Changed

- On the Backups page a verification is offered for the folders of this server only.
- The version number is 1.4.0.

### Upgrading

1. Replace the program on the servers, or release it for the automatic update. A server applies the migration of the register when it starts; the migrations of its own schema are unchanged. A server without `TIMEVAULT_CLIENT_ROOT` behaves as before. The servers of a group can be updated one after another.
2. To back up people's computers: read **Computers of people** in runbook.md first. Get the agreement of the people responsible for security software, serve the host with https, set `TIMEVAULT_CLIENT_ROOT` on the host, allow the accounts on the Computers page, and give people the program.
3. The resource of the program (its version in Explorer) is rebuilt with `go generate ./cmd/timevault-server`, which needs the tool `go-winres` from the Go module proxy; until then the program says 1.4.0 but its file properties say 1.3.0. (Done with 1.5.0.)

## 1.3.0

The backups of files that were deleted from a monitored folder no longer stay for good: each folder says for how many days they are kept, and a daily cleanup deletes the ones whose days are over ([ADR 0020](./adr/0020-deleted-files-expire-after-a-number-of-days.md)).

### Added

- **Days deleted files are kept**, a setting of each monitored folder (Settings page; `keep_deleted_days` in `GET`, `POST` and `PATCH /api/v1/sources`): 1 to 3650, 0 keeps them for good. The days count from the recovery point that found the file gone. Until they are over the file can be restored from the Time Machine; then every version of it is deleted for good, the recovery points that showed it become **Partial**, and content that nothing needs any more is freed. The recovery points of the days that are kept are never touched.
- **A daily look** by the scheduler, also when the service starts. A folder that holds something whose days are over gets a **Version cleanup** job, requested by `scheduler`; the others get none. The job log and the audit record `retention.prune` (`keep_deleted_days`, `expired_files`, `expired_versions`, `expired_folders`) say what went.
- Migration `0007_keep_deleted_days.sql` adds `sources.keep_deleted_days` and gives the folders that exist 180 days.

### Changed

- The version cleanup applies both limits of a folder. The confirmation before a limit is lowered (`confirm_prune`) covers the days too, and says how many deleted files and versions would go. While a cleanup runs, the days cannot be changed (`prune_running`).
- The explanation of **Partial** names both reasons.
- A server reads the folders of another server of the group also when the schema of that server does not have the newest settings yet, so the servers can still be updated one after another.
- The version number is 1.3.0.

### Upgrading

1. Replace the program, or release it for the automatic update. Migration `0007` is applied by `timevault-server migrate`, or at the start with `TIMEVAULT_AUTO_MIGRATE=true`. The order of the servers of a group does not matter.
2. Every folder that exists keeps deleted files for 180 days from now on. **Before a deletion is 180 days old nothing is deleted**; look through the folders on the Settings page until then, and set 0 where deleted files have to stay for good, or fewer days where they need not.
3. A moved or renamed file counts as deleted at its old place, and so does a file that a new exclude pattern leaves out.
4. Version 1.2.1 can be started again on the migrated database: it does not know the setting and deletes nothing by age.

## 1.2.1

Single sign-on can ask the company sign-on service itself for the result of a sign-in, with a key that belongs to TimeVault alone, instead of reading it from the shared Redis.

### Added

- **`TIMEVAULT_SSO_KEY`** in `.env`: the key of TimeVault at the sign-on service (version 0.1.3 or later of that service). With it the server asks `POST <sso_host>/sso/api/result` (`internal/ssoclient`); without it nothing changes. The start-up log says whether the service takes the key, and shows only whether a key is set (`sso_key`).
- A result that the sign-on service gives out only once is kept with the sign-in in memory until the sign-in ends, so that accounts that cannot be read for a moment still do not use up a sign-in.

### Changed

- The log line of a single sign-in whose result cannot be asked for is `single sign-on failed: the result of the sign-on service cannot be asked for`; it named the user directory before.
- The version number is 1.2.1.

### Upgrading

1. Replace the program, or release it for the automatic update. No migration, and no setting has to change.
2. To use a key: see [runbook.md](./runbook.md#single-sign-on), step 2. The sign-on service has to be updated first. `check-config` refuses a value that cannot be a key, but does not ask the sign-on service.

## 1.2.0

The **live part of another server's folders** now works in the pages of any server of a group: the Explorer, the search and the check of a version's content ([ADR 0019](./adr/0019-several-servers-one-database-one-schema-each.md), step 2 of 3). The server that a person is on asks the server that owns the folder, through a signed server-to-server API, for that person; the owner applies its own permissions and answers from its own disk, index and repository. Also: display folders may be on a hidden share (`\\server\Programs$\...`), and `timevault.exe` has an icon.

### Added

- **The server-to-server API** `POST /api/cluster/v1/{live,search,present}` (`internal/cluster/peer.go`, `internal/server/peer.go`). A call is signed with the Ed25519 key of the caller over the method, the path, the SHA-256 of the body, the time, a one-time number, the caller, the server it is for and the person. The owner checks the signature against the public key in the register, refuses a call that is more than 5 minutes from its clock or that it has seen before, refuses a server that does not report the API of this version, looks the person up in the user directory itself (an unknown or deactivated account is refused, never taken for a guest) and applies that person's level on the folder. It serves at most 4 calls of other servers at once (a fifth waits up to 2 seconds, then is told the owner is busy). It never returns file content. The traffic is not encrypted, like the pages: it carries names, sizes, times and employee IDs.
- **Version 2 of the register** (`migrations/cluster/0002_peer_api.sql`): the columns `api_url`, `public_key` and `api`, which each server reports with its other columns. A server of this version applies it when it starts, if its account may change the register; otherwise `timevault-server cluster upgrade` does it. Until then it reads and reports the columns of version 1, and a server of 1.1.0 keeps working with an upgraded register.
- **`TIMEVAULT_CLUSTER_KEY`** in `.env`: the private key of the server (the 32-byte seed in base64). **`timevault-server cluster keygen`** prints a new one; the service reports the public key itself. Without a key a server neither calls nor answers, and the folders of other servers show only their history.
- **The Site setting `cluster_url`**: the address at which the other servers call this one, the address of its pages such as `http://10.0.0.5/tv`. Empty means `http://<server_host><base_path>`. It goes through the reverse proxy like the pages (the path `…/api/cluster/v1/` below it).
- **`timevault-server cluster upgrade`**, and a **CALLED AT** column in `cluster list`.
- **The Explorer of another server's folder** (`/explorer?server=<name>&source=<number>`): the folder selector is grouped by server as in the Time Machine; the live listing with its markers, the folder sizes and the deleted items, and the search, come from the owner; the chip *Server …* says where the folder is. When the owner cannot be asked, the page says why (offline, an earlier version or no key or address, no answer, busy, the call not accepted, the local administrator) and links to the history. The *Now* point of the Time Machine links to it.
- **`GET /api/v1/files` and `GET /api/v1/search` take `server=<name>`** and answer with `"server"`; when the owner cannot be asked they answer `503` with the codes `peer_offline`, `peer_not_callable`, `peer_no_key`, `peer_unreachable`, `peer_busy` or `peer_refused`, and `403 peer_local_admin` for the local administrator.
- **The content of another server's versions is checked by that server**: the versions page shows *Available* or *Content missing* as for this server's folders, and `GET /api/v1/history/versions` says `content_checked: true`. When the owner cannot answer, it says *Recorded* as before.
- **The Servers page** has an *Explorer* button for every server, and the chip *History only* for an online server that cannot be called.
- **Hidden shares in display folders.** A display folder (and `restore_display_root`) may be on a share whose name ends with `$`, such as `\\server\Programs$\dash`, so that the copied address opens the folder. `IPC$` and a share that is only `$` are still refused.
- **An icon and version information for `timevault.exe`**: the logo of the pages, from 16 to 256 pixels (`cmd/timevault-server/winres/`, `go generate ./cmd/timevault-server` with go-winres, linked in as `rsrc_windows_amd64.syso`).
- **Tests.** `internal/cluster` (signing and verifying: every part of the signed text, a call for another server or from the server itself, the clock window, a repeated call, another key, the bounded memory of the numbers; the client's answers; a register of version 1 and its upgrade; the live state of a server); `internal/server` (two complete servers with their own HTTP servers and keys: the live listing, the search, the permissions of the owner for the person, the content check, offline, an earlier version, no answer, an unsigned call, a call the owner does not trust); `internal/config` (the key and `cluster_url`); `internal/pathutil`, `internal/backup` and `internal/service` (hidden shares).

### Changed

- **The live view, the search and the content check of another server's folders are no longer refused** with `501 other_server`; the actions still are (back up now, verify, cancel, restore, the settings of a folder: step 3).
- **The local administrator is never forwarded** to another server (ADR 0019): it sees the history of their folders, and a note on the Explorer.
- The version number is 1.2.0.

### Upgrade notes

1. **A server that is not in a group needs nothing**: no setting, and nothing changes for it except the display folders on hidden shares and the icon.
2. **In a group, update all the servers.** A server of 1.1.0 is shown with *History only* until it runs 1.2.0, and the history keeps working in both directions in between.
3. **On every server of the group:** run `timevault-server cluster keygen`, put the line it prints into `.env`; set the Site setting `cluster_url` to an address of its pages that the other servers can reach (an IP address where they have no DNS), for example `timevault-server settings set cluster_url http://10.0.0.5/tv`; restart the service. `timevault-server cluster list` then shows that address under CALLED AT.
4. **The reverse proxy** must pass `POST <base_path>/api/cluster/v1/*` to the service like the pages (a `location` for the whole prefix does). Calls between the servers go directly from one server to the address of the other, never through the proxy of the environment.
5. **The clocks of the servers must agree within 5 minutes** (NTP): a call outside that window is refused.
6. **With one database account per server,** the account that owns the register applies version 2 (`timevault-server cluster upgrade`), and the `GRANT UPDATE` of the register in the runbook now names the columns `api_url, public_key, api` too.
7. **To release:** the version in `cmd\timevault-server\main.go` and `cmd\timevault-server\winres\winres.json` is already 1.2.0, so run `.\scripts\release.ps1` and copy `timevault.exe`, then `timevault.json`, to the release folder.

### Known limits

- **The actions on another server's folders** (back up now, verify, cancel, restore and its preview, the settings and permissions of a folder) are still made on the server that owns the folder (step 3).
- **The search is the search of one folder**, as on this server; a search of all the folders of all the servers at once (the plan of ADR 0019) is not built.
- **The traffic between the servers is signed, not encrypted.** It carries the names, sizes and times of files and employee IDs, never their content; the pages of TimeVault have no TLS either.
- **With one database account for all the servers**, any server can change the register, the public keys of the others included; that is the price of the shared account (see the runbook).
- **Not verified:** two servers on separate computers through their real nginx, the company's Redis user directory as the owner's source of the person, and a scheduled task with administrator rights as the service. The tests use two complete servers in one process with a fake user directory, and the real program was run twice on one computer against a scratch database.

## 1.1.0

Several servers that run TimeVault can now **share one database, each in a schema of its own**, and show each other's history ([ADR 0019](./adr/0019-several-servers-one-database-one-schema-each.md), step 1 of 3). This version is the read-only part: from the pages of one server, people look at the Time Machine, the file versions, the Backups page, the jobs and the Audit log of the folders of the other servers. Their live view, their search and every action (back up, verify, cancel, restore, the settings of a folder) are still done on the server that owns the folder, and come to the pages of the other servers in the next versions. A server that is not put in a group runs exactly as before, and nothing changes in the schema of a server (there is no new migration of a server).

### Added

- **The register of the servers.** The schema `timevault_cluster` with the table `servers` (`migrations/cluster/0001_registry.sql`, applied by `timevault-server cluster register` and kept apart from the migrations of a server). For each server it holds the `name` (short, lower case), the `schema`, the `version` and the read `contract` of the program that last reported, the id of its repository, its repository and restore folders and the network path of its restore folder (they are there to hide the real folders in the texts that another server shows, and only administrators are shown them), when it was registered and by whom, and `last_seen` (by the clock of the database).
- **`timevault-server cluster register <name>`, `list` and `remove <name>`.** `register` puts the server that `TIMEVAULT_DATABASE_URL` names (its schema is the first one of the search path of that URL) in the register, and makes the register when it does not exist; it refuses a schema that holds no TimeVault catalog yet. `list` shows the servers, how they look and when they were last heard of.
- **A server in the register joins the group when it starts.** It reports every 30 seconds (its version, the read contract it speaks and its folders; the time is the clock of the database), and its pages show the history of the other servers. A server that is not in the register, or a database without a register, runs on its own and asks for nothing; a register that cannot be read is told in the log and the server runs on its own.
- **The Servers page** (`GET /servers`, in the header when there is a group) and **`GET /api/v1/servers`**: every server of the group; whether it is online, offline (no report for 2 minutes), not reported yet, or not compatible (another read contract); its version; how many of its folders the visitor may browse; the newest recovery point among them; and when it was last heard of. Administrators also see its schema and read contract (in the API also its repository and restore folders).
- **The history of the other servers' folders, in the pages and in the API.** The **Time Machine** folder selector lists the folders of every server, grouped by server. A folder of another server is addressed by its server and its number there (`server` and `source`, or `source=<server>:<number>`; the number alone is a folder of this server). The **versions**, **Backups** (a card for each folder, its recovery points, the jobs), **job** and **Audit** pages take the `server` parameter, and the Backups and Audit pages have tabs that switch between the servers. In the API `server` is accepted by `GET /api/v1/sources`, `/recovery-points`, `/history/tree`, `/history/versions`, `/jobs/{id}` and `/audit`, and the answer says which server it is about. What a visitor sees of another server is decided by the grants of that server's folders, which are stored in its schema, and by the account the visitor is in the user directory: a folder that may not be browsed is "not found", as on its own server. The history is read from the schema of the other server in the database, so it is there while that server is offline.
- **The texts of another server hide its real folders.** Error texts, job logs, audit details and the reasons files were not captured are shown with the display folder instead of the real folder, using the folders that the other server reported. Administrators of the user directory see the real folders; the local administrator of this server does not (it is not known on the other server).
- **Versions are "recorded", not "checked".** On the versions page of a folder of another server the content is shown as **Recorded** (what the catalog says) instead of Available or Content missing, and `GET /api/v1/history/versions` says `content_checked: false`: the repository is on the other server's disk and is not looked at from here.
- **`timevault-server move-schema --to <schema> [--from <schema>] [--apply]`.** Moves the tables of a server (the 12 tables of the migrations with their indexes, identity sequences, constraints and the audit trigger, and the function of the audit log) into another schema of the database, in one transaction, with `ALTER TABLE ... SET SCHEMA`. It takes milliseconds whatever the size of the tables, the same command with the two names swapped moves everything back, and without `--apply` it only says what it would do. It refuses to run while a service holds the lock of the schema, when the schema moved from does not hold a whole catalog, when the target already holds a table of TimeVault, when the account does not own the tables or may not create the schema, and when the owner of the tables could not use the target (the foreign keys would fail); the messages say what the database administrator has to run. If the server is in the register, the register is changed to name the new schema. A test keeps the list of what it moves equal to what the migrations create.
- **Tests.** `internal/db` (the move: preview, move and back, every refusal, the rights of a role, the list of objects against the migrations, the read-only pool and its statement timeout), `internal/cluster` (the register, the reports, offline, not reported, another read contract, the readers of the other servers, the hiding of their folders, and that the **grants of the runbook are enough** for every read of the pages and give nothing more), `cmd/timevault-server` (the commands) and `internal/server` (the pages and the API of a group, the permissions on the other server, what is refused, the states, and a server that is on its own).

### Changed

- **The reads of the catalog, the jobs and the audit trail are a `service.Reader`** that `Service` embeds; a server reads the schema of another server with a Reader on a read-only pool. `internal/db` pools can be read-only (`default_transaction_read_only`) and have a statement timeout.
- **Everything that changes something, and the live view and the search, refuse a request that names another server:** `501` with the code `other_server` ("not available for the folders of other servers in this version") in the API, an error page on the pages. The name that this server has in the register is this server. So the number of a folder of another server is never taken for the folder of this server that has the same number.
- **On the pages of another server's folders:** the "Now" point of the timeline is not a link (there is no live view of them here), the restore buttons are not offered and a note says that a restore is made on the server that owns the folder, the Explorer says where their history is, and the job page of another server's job offers no Cancel button.
- **The audit log of another server** leaves out what was done to its Site settings, which only the local administrator of that server sees.
- The version number is 1.1.0.

### Upgrade notes

1. **A server that is not registered needs nothing.** No setting, no migration of its schema, and nothing is asked of the database that it did not ask before. Update it like any other version.
2. **To make a group,** follow [Several servers on one database](./runbook.md#several-servers-on-one-database): a schema for each server, `search_path` in the URL of the other servers, `timevault-server cluster register <name>` on every server, and a restart.
3. **Update all the servers of a group together.** A server reports the read contract it speaks (1 in this version); a server that reports another one is shown as "version not compatible" and its history is not read, until the others have the same version.
4. **Rights.** With one database account for all the servers the group works, but any server can then change the tables of the others. The runbook gives the grants for an account of each server: write its own schema, read nine tables of the others (the grants are checked by a test), and report in the register.
5. **To release:** the version in `cmd\timevault-server\main.go` is already 1.1.0, so run `.\scripts\release.ps1` and copy `timevault.exe`, then `timevault.json`, to the release folder.

### Known limits

- **Only reading.** Another server's live view, its search, and every action on its folders (back up now, verify, cancel, restore, the settings of a folder) are not offered from this server in this version; they come in steps 2 and 3 of [ADR 0019](./adr/0019-several-servers-one-database-one-schema-each.md). The comparison of folders across servers is not there either.
- **The register is not protected row by row.** With the grants of the runbook a server can change the report columns of every row of the register, not only its own (PostgreSQL cannot say otherwise without row-level security). Nothing in the register is a key or a secret in this version; the keys of the server-to-server API of step 2 will need more care.
- **The content of another server's versions is not checked** from here: the page says "recorded".
- **A page that lists the folders of other servers** asks each server's schema several queries per folder (a read-only pool of at most 3 connections each, 15 seconds per statement). That is fine for tens of folders per server and has not been measured for thousands.
- **Not verified:** a group of more than two servers on separate computers, with separate database accounts, against the company's PostgreSQL and Redis. The tests use two schemas of one test database, a fake user directory and the grants of the runbook with a role made for the test.

## 1.0.1

Two changes of how TimeVault is built and run, and nothing new in the pages that people use: TimeVault builds its own **NTFS index** instead of asking Everything ([ADR 0018](./adr/0018-native-ntfs-index-replaces-everything.md)), and the operating settings move from `.env` into the **database**, where only the local administrator edits them on a **Site settings** page ([ADR 0017](./adr/0017-site-settings-in-the-database.md)). The limits of [mvp-status.md](./mvp-status.md) stand otherwise (backups read the live disk, no VSS, no TLS of its own). **This is not a drop-in upgrade:** the settings that were in `.env` are not carried over, and the service has to run with administrator rights for search. Read the upgrade notes before a server is updated. Migration `0006_site_settings` creates one table.

### Added

- **The NTFS index.** `internal/ntfsindex` builds, for every drive letter that has monitored folders, an in-memory tree of the files and folders below them from the file records of the NTFS volume (`FSCTL_ENUM_USN_DATA` for the folders, `FSCTL_QUERY_FILE_LAYOUT` for names, sizes and times; names are decoded only for what is inside the monitored folders), and keeps it current from the change journal (`FSCTL_READ_USN_JOURNAL`, read every 10 seconds and before a question when it was not read in the last 2 seconds). It answers a search below a folder (a name that contains every term, ignoring case; folders first, then by name; pages of at most 200), the folders directly inside a folder with the size of everything below each, and a probe for the scheduler (how many entries are below a folder, and whether anything below it changed since a time, which a time from before the index began to watch counts as). `search.NTFS` makes it the `Provider`, `FolderLister` and `ChangeProber` of the service. A journal that was replaced or overwritten, a folder that was moved into a monitored folder from outside, and a change of the monitored folders of a volume make the volume be built again (the second at most once a minute); a volume that could not be indexed is tried again after 30 seconds. Measured on the development computer: 2.0 million entries in 13 seconds, about 230 bytes of memory per entry, a search below a tree of 1.75 million entries in about 0.13 seconds. See [Search index](./runbook.md#search-index).
- **Site settings.** A page, `/settings/site` (**Settings → Site settings**), the endpoints `GET` and `PATCH /api/v1/site-settings` and `POST /api/v1/site-settings/restart`, and the command `timevault-server settings list|get|set|reset`. 26 settings in seven groups (address and display, sign-in, performance, scheduler, search index, automatic updates, logging) are stored in the table `site_settings` and read and changed only by the local administrator: anybody else who is signed in is told that there is no such page (`404`) and the attempt is audited. A value that equals its default is not stored. The values are checked together with the settings of `.env` that they depend on before they are saved. A saved setting is used after a restart: the page says which settings are not in use yet and offers **Restart now** (the restart of an automatic update; refused while a job runs). A change is audited as `site.update` and a restart as `site.restart`, with the names of the settings and never their values, and only the local administrator sees those events. See [Site settings](./runbook.md#site-settings).
- **Why the search is not available.** The Status page and `GET /api/v1/health` say why: the service has no administrator rights, the index of a volume is being built, a volume has no change journal (with the command that creates one), a volume is not NTFS, or another failure that the log names. `search_index` can switch the index off.
- **Migration `0006_site_settings`:** the table `site_settings` (`key`, `value`, `updated_at`, `updated_by`).
- **Tests.** `internal/ntfsindex` is tested with a model of a volume (building, searching, sizes, the probe and the journal: create, write, rename, move, delete, a journal that is applied twice, a lost journal, a folder moved in) and, on Windows from an elevated shell, against a real volume (`TestWindowsVolumeMatchesAWalkAndFollowsTheJournal`); `internal/search` tests the provider; `internal/config`, `internal/sitesettings`, `internal/auth` and `internal/server` test the Site settings (the registry, the lookup that ignores the environment, the checks, who may open the page, saving, the API, the restart, the translations); `cmd/timevault-server` tests the command line.

### Changed

- **Search and folder sizes come from the index, not from Everything.** Search is plain text (no operators; `*` and `?` separate terms), the results come folders first and then by name, and the same order on every page. The size of a folder is the sum of the lengths of the files below it. The sizes of folders are cached for 10 seconds as before.
- **The scheduler's change probe asks the index.** `scheduler_probe` (it was `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE`) is off by default. A folder is also scanned when the index has not been watching the volume since 5 minutes before the last scan, so a start or a rebuild costs one more scan of each folder before skipping resumes (more for an interval under 5 minutes).
- **`.env` holds only what the service needs before it reaches its database, and the secrets:** the database URL, `TIMEVAULT_AUTO_MIGRATE`, the listen address, the backup and restore folders, `TIMEVAULT_AUTH_DISABLED`, the local administrator, the session key and the Redis of the user directory. Every other setting is a Site setting (the table below). A Site setting that is still in `.env` or in the environment is ignored, and the start-up log names it. `configs/timevault.example.env` and the development scripts follow (`dev-run.ps1` says that the index needs an elevated shell).
- **The service starts in two steps:** the bootstrap settings, a small database pool, the migrations, the Site settings, the validation of everything together and then the real pool. Stored settings that are not valid together stop it with a message that names the problems.
- **The Settings page** shows the version (and, for the local administrator, a link to the Site settings page) where it showed the whole running configuration; the configuration moved to the Site settings page. `GET /api/v1/settings` gives everybody the version, `server_host`, `restore_display_root` and `update`, and the rest to the local administrator (`search` is now `search_index`).
- **`check-config` checks the bootstrap settings only,** so that the check that a service runs before it replaces itself does not depend on the database.
- **The service runs with administrator rights** for the index. Without them it still runs: search is unavailable, folder sizes show "-" and the scheduler scans as before.
- **The Status page no longer lists USN as disabled** (the change journal is used now); VSS is still listed as disabled.
- The version number is 1.0.1 (the footer of every page, the Settings page, `GET /api/v1/settings`, `timevault-server version`). `golang.org/x/sys` became a direct dependency of `go.mod` (it was indirect).

### Removed

- The Everything adapter, its settings `TIMEVAULT_EVERYTHING_URL`, `TIMEVAULT_EVERYTHING_USERNAME`, `TIMEVAULT_EVERYTHING_PASSWORD` and `TIMEVAULT_EVERYTHING_TIMEOUT`, the setting `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE`, `scripts\dev-everything.ps1`, the settings `TIMEVAULT_EVERYTHING_EXE` and `TIMEVAULT_TEST_EVERYTHING_*` of the scripts and live tests, and the live tests against Everything. Nothing of Everything is used or needed any more.

### Upgrade notes

1. **Write down the Site settings of `.env` before you update.** The new program ignores them from its first start, and nothing is copied. These are the old names and the new keys:

   | `.env` of 1.0.0 | Site setting of 1.0.1 |
   |---|---|
   | `TIMEVAULT_SERVER_HOST`, `TIMEVAULT_RESTORE_DISPLAY_ROOT`, `TIMEVAULT_AVATAR_URL`, `TIMEVAULT_BASE_PATH`, `TIMEVAULT_TRUSTED_PROXIES` | `server_host`, `restore_display_root`, `avatar_url`, `base_path`, `trusted_proxies` |
   | `TIMEVAULT_SESSION_TTL`, `TIMEVAULT_COOKIE_SECURE`, `TIMEVAULT_SSO_HOST`, `TIMEVAULT_SSO_REQUIRE_SAME_IP` | `session_ttl`, `cookie_secure`, `sso_host`, `sso_require_same_ip` |
   | `TIMEVAULT_JOB_WORKERS`, `TIMEVAULT_HASH_WORKERS`, `TIMEVAULT_PROCESS_PRIORITY` | `job_workers`, `hash_workers`, `process_priority` |
   | `TIMEVAULT_SCHEDULER_PARALLEL`, `_GAP`, `_REST`, `_FULL_SCAN_EVERY` | `scheduler_parallel`, `scheduler_gap`, `scheduler_rest`, `scheduler_full_scan_every` |
   | `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE` | `scheduler_probe` (needs the index; see note 4) |
   | `TIMEVAULT_EVERYTHING_URL`, `_USERNAME`, `_PASSWORD`, `_TIMEOUT` | gone; the new `search_index` is `auto` or `off` |
   | `TIMEVAULT_UPDATE_URL`, `TIMEVAULT_UPDATE_INTERVAL`, `TIMEVAULT_UPDATE_RESTART` | `update_url`, `update_interval`, `update_restart` |
   | `TIMEVAULT_LOG_LEVEL`, `TIMEVAULT_LOG_FORMAT` | `log_level`, `log_format` |
   | `TIMEVAULT_WEB_LOG`, `TIMEVAULT_WEB_LOG_KEY`, `TIMEVAULT_WEB_LOG_HOST` | `web_log`, `web_log_key`, `web_log_host` |

   These stay in `.env`: `TIMEVAULT_DATABASE_URL`, `TIMEVAULT_AUTO_MIGRATE`, `TIMEVAULT_LISTEN_ADDR`, `TIMEVAULT_ALLOW_NON_LOOPBACK`, `TIMEVAULT_REPOSITORY_PATH`, `TIMEVAULT_RESTORE_ROOT`, `TIMEVAULT_AUTH_DISABLED`, `TIMEVAULT_ADMIN_USER`, `TIMEVAULT_ADMIN_PASSWORD_HASH`, `TIMEVAULT_SESSION_KEY`, `TIMEVAULT_REDIS_URL`, `TIMEVAULT_REDIS_KEY_PREFIX`, `TIMEVAULT_REDIS_TIMEOUT`.
2. **After the update, enter the values** on **Settings → Site settings** as the local administrator (`TIMEVAULT_ADMIN_USER` with the password whose hash is in `TIMEVAULT_ADMIN_PASSWORD_HASH`; a server without a local administrator can only be changed with `timevault-server settings`), then press **Restart now** or restart the service. Delete the old lines from `.env`: the start-up log names every one that is still there.
3. **Two settings matter at once.** A server that updates itself loses `update_url`, so **the update that brings 1.0.1 is the last one it installs by itself until `update_url` is entered again** (and `update_interval` and `update_restart` return to their defaults, 10 minutes and `supervise`). A site that is served under a path behind a reverse proxy (`base_path`, for example `/tv`) has broken links until `base_path` is entered again; open the Site settings page on the server's own address (`http://127.0.0.1:8660/settings/site`, which needs no prefix) or run `timevault-server settings set base_path /tv` and restart. `trusted_proxies`, `sso_host` and `cookie_secure` are lost the same way.
4. **Run the service with administrator rights for search,** for the sizes of folders and for skipping scans of unchanged folders: from an elevated PowerShell, or, not tried, as a scheduled task that runs with the highest privileges or as the account SYSTEM. Without them the Status page says "The service has no administrator rights, so it cannot read the volumes to index them", search is unavailable, folder sizes show "-", and every due folder is scanned as before. The monitored folders must be on local NTFS drive letters; a folder on a share is not indexed. `scheduler_probe` is off by default: switch it on (and restart) when the index runs. Read [security.md](./security.md): the whole service, its web server included, runs elevated.
5. **Migration `0006`** is applied at start when `TIMEVAULT_AUTO_MIGRATE=true` (a service that updates itself has it) or by `timevault-server migrate`. It only adds a table. Going back to 1.0.0 on the migrated database should work (the older program looks only for the migrations it knows, and ignores the table; this was not tried), but then its `.env` has to hold the settings again: keep a copy of the old `.env`.
6. **Everything is no longer needed.** Stop and uninstall the Everything instance if nothing else uses it.
7. **To release:** the version in `cmd\timevault-server\main.go` is already 1.0.1, so run `.\scripts\release.ps1` and copy `timevault.exe`, then `timevault.json`, to the release folder (the servers that update themselves find it; see note 3 about what they lose).

## 1.0.0

The first official release. It is still the vertical slice that [mvp-status.md](./mvp-status.md) describes, and its limits stand (the live disk, no VSS or NTFS USN journal, no TLS of its own). Three things are new: the console log names the user and the address of every request; the service writes a **web log** to the Redis list that the company's other applications share, which is the first time TimeVault writes to Redis ([ADR 0016](./adr/0016-web-log-in-the-shared-redis-list.md)); and every page but the sign-in page has a **Documentation** button (the user guide) and a **Guide** button (a step-by-step tour of the page). No migration and no setting is required. Nobody has published 1.0.0 yet: `.\scripts\release.ps1` builds the release, and publishing it to the folder that the servers read is the administrator's decision.

### Added

- **The web log in Redis.** With `TIMEVAULT_REDIS_URL` set, the service appends lines to the list `web_log` of that Redis (the same database), the list that the company's other applications write their web log to. A line is `ip | YYYY-MM-DD HH:MM:SS.ffffff | message | status | level | host`, for example `10.0.0.5 | 2026-11-18 14:05:12.250431 | TimeVault: /explorer user=E123456 0.112(s) | 200 | info | sgmeslt595`, and an element of the list is `zlib.compress(pickle.dumps(line, protocol=4))`, written the way Python writes it, so what reads the lines of the other applications reads these too. TimeVault never adds a field: the account is in the message as `user=<employee ID>` (`guest` for a visitor who has not signed in). The address is that of the browser (`127.0.0.1` for what the service does on its own), the time is the local time of the server, and the last field is `TIMEVAULT_WEB_LOG_HOST` or, by default, the computer name in lower case. What is written:
  - **A page that somebody opened:** `TimeVault: <route> user=<employee ID or guest> <seconds>(s)`: the route that matched (`/explorer`, `/jobs/12`; never the address as it was typed: no query, no path, no search text, and `(not found)` for an address that matched nothing), the user and how long the page took to build. `info`, or `warning` for a `4xx`. Not written: static files, `/healthz`, API calls, redirects, and the reloads that the page script makes by itself while a job that the page shows runs or when it has finished (the request header `X-TV-Auto: 1`).
  - **A request that failed on the server** (any `5xx`, the API too, and a panic): `TimeVault: error <route> user=<employee ID> ref=<reference>`, `error`. `ref` is the reference that the error page shows and that the console log holds as `id=` together with the error text; the error text itself is never written to Redis.
  - **Every audit event,** once it is stored in the database: what people do, and what the scheduler and the updater do. For example `TimeVault: backup.request source=3 user=E123456`, `TimeVault: backup.finish source=3 point=17 user=scheduler 12.400(s)` and `TimeVault: access.denied method=POST route=/settings/sources user=E1001`. `ok` is `info` (status 200), `denied` is `warning` (403) and `failed` is `error` (500). The name that was typed at a failed sign-in, which may be a password, is never copied (`user=-`).
  - **The scheduler and the service:** `TimeVault: scheduler.queued source=<id> user=scheduler`, `TimeVault: scheduler.error [source=<id>] user=scheduler` (a warning, at most once per folder and minute, like the warning in the console), `TimeVault: started version=1.0.0` once everything is built, and `TimeVault: stopped` when the service stops.
  - **Only with `TIMEVAULT_LOG_LEVEL=debug`:** the page line of API calls (the polling of a job) and of the automatic reloads, and `scheduler.skipped` (the search engine saw no change). The other log levels change nothing in the web log.
- **The web log is best effort and never gets in the way.** `Write` only puts a line into a queue of 1,024, and a worker sends up to 100 lines with one `RPUSH`. A flood is cut at the door (page lines: 10 per second on average, a burst of 100; event lines: 20 per second, a burst of 200), a full queue drops the line, and after a failed `RPUSH` the worker leaves Redis alone for 30 seconds, then longer, up to 5 minutes, and drops what comes meanwhile; it says so with one warning, with the password of the URL masked. At shutdown the queue is sent first, for at most 3 seconds. TimeVault never trims or expires the list: it is shared, and the other applications manage it. Nothing that a visitor typed, no path, no file or folder name and no error text is written: only routes, numbers, employee IDs and addresses. The details are in [Web log](./runbook.md#web-log).
- **Three settings:** `TIMEVAULT_WEB_LOG` (`auto`, the default, is on exactly when `TIMEVAULT_REDIS_URL` is set; `on` needs it; `off`), `TIMEVAULT_WEB_LOG_KEY` (default `web_log`; it must not start like the keys of the accounts or of the single sign-on results) and `TIMEVAULT_WEB_LOG_HOST`. The start-up log has `web_log`, `web_log_key` and `web_log_host`, and, when the web log is on, a second line, `web log is on`, with the list, the host name and the Redis as `host:port/db`, never the password. The Settings page has a **Web log** row in the **Service** card, and `GET /api/v1/settings` has `web_log` (`enabled`, `key`, `host`).
- **Two round buttons: Documentation and Guide.** Next to the arrows at the bottom right, which still appear only on a long page, every page except the sign-in page has two buttons that are always there. **Documentation** (a book) opens the user guide in a new tab. **Guide** (a compass) starts a step-by-step tour of the page you are on: it dims the page, lights up one part at a time and shows a bubble with a title, a text, "Step n of N", **Back**, **Next** or **Done**, and a close button. The parts of the page itself come first, then the header (the navigation, the theme, the language, the account or the sign-in) and the round buttons. The right and left arrow keys go on and back, **Esc** closes the guide, and **Enter** presses the button that has the focus; clicking the dimmed page does nothing, and nothing is clicked or changed for the visitor. On a narrow screen (640 pixels or less) the bubble is docked at the bottom (at the top for the round buttons). The guide ends when another page is shown or the back button is used, and it goes on when the same page refreshes itself, as the job page does while its job runs. A part that is not shown has no step. It is `web/assets/js/tour.js` (no library, no inline script or style); the texts are in English and Chinese (`internal/server/i18n_tour.go`).
- **`GET /help`, the user guide.** A page of the application, open to everybody, in English and Chinese (the language of the EN / 中文 switch): what TimeVault is for and how each page is used. It is `web/templates/help.html`.

### Changed

- **The `request` line of the console log has the address and the user:** `ip=<address of the browser> user=<employee ID, or guest> method=… path=… status=… ms=…`. The address is the connection, or the browser address that a proxy of `TIMEVAULT_TRUSTED_PROXIES` reports. The user is read from the session cookie only, without asking the user directory; a visitor who has not signed in is `guest`, and the request that signs somebody in (`POST /login`, `POST /auth/sso/poll`) is logged as the account that signed in. Static files and `/healthz` are still not logged.
- **The lines `request failed` and `panic while handling a request`** carry the same `ip`, `user`, `method` and `path`, and `id`, the reference that the error page shows. A request that panicked now also gets its normal `request` line, with `status=500` (the recoverer now sits inside the request log).
- **The lines `job finished` and `job finished with an error`** carry `by=<who requested the job>` (`scheduler` for an automatic backup).
- **`TIMEVAULT_BASE_PATH` may not start with `/help`:** it is a page of the application now, and the service refuses to start with such a prefix.
- The version number is 1.0.0 (the footer of every page, the Settings page, `GET /api/v1/settings`, `timevault-server version`); `go build` is unchanged.
- **In the code:** `redisuser.Connect` and `redisuser.Conn` hand a Redis client with the same settings to the writer of the web log (`internal/weblog`); `internal/redisuser` itself still only reads. `audit.Logger.SetMirror` hands every event, after it is stored, to the web log. `service.Config.WebLog` and `server.Options.WebLog` take a `weblog.Sink`. `Page.Tour` writes the steps of the guide into the templates.

### Upgrade notes

1. **Nothing is required:** no migration, no new required setting, and the service runs as before.
2. **The service now writes to Redis.** With `TIMEVAULT_REDIS_URL` set, the web log is **on by default**: a service that is upgraded from 0.1.x starts to append to the list `web_log` in that Redis, also when it updated itself. To switch it off put `TIMEVAULT_WEB_LOG=off` into the `.env` (older versions ignore a setting they do not know, so it can be added before the release is published); `TIMEVAULT_WEB_LOG_KEY` and `TIMEVAULT_WEB_LOG_HOST` change the list and the host name in the lines. The Redis account of `TIMEVAULT_REDIS_URL` has to be allowed to `RPUSH` to the list; if it is not, the service logs the warning `web log: the lines cannot be written to Redis` and drops the lines, and nothing else stops. After the first start look at the **Web log** row of the Settings page and at the start-up line `web log is on`. A `TIMEVAULT_REDIS_KEY_PREFIX` that `web_log` starts with makes the default key invalid (the service refuses to start): set another `TIMEVAULT_WEB_LOG_KEY`, or `off`.
3. **The console lines have new fields.** After `msg=request` come `ip=…` and `user=…`, before `method`; `request failed` and `panic while handling a request` have them too, and the job lines have `by=`. Anything that parses these lines by position has to be adapted; anything that reads them by name keeps working.
4. **To release:** the version in `cmd\timevault-server\main.go` is already 1.0.0, so run `.\scripts\release.ps1` and copy `timevault.exe`, then `timevault.json`, to the release folder that the servers read. A service that runs 0.1.8 or later and has `TIMEVAULT_UPDATE_URL` finds it within its interval (**Check now** on the Settings page looks at once), waits for its running jobs and restarts into 1.0.0: a version that differs is an update. Decide about the web log (note 2) before you publish.
5. The `.env` template (`configs/timevault.example.env`) has the three new settings.

### Known limits

- **The web log is best effort.** A full queue, the limits and a Redis that does not answer drop lines, and a dropped line is not written later. An audit event reaches the web log only after it is stored in the database, so an event that could not be stored is not in it. It does not replace the audit trail in PostgreSQL.
- **TimeVault never trims or expires the shared list,** and each line is about 100 to 150 bytes in Redis. The volume is bounded (at most 10 page lines and 20 event lines per second on average) but not zero, anybody who can reach TimeVault can cause page lines, and the Redis has no `maxmemory` limit. Cutting the list is for whoever manages that Redis.
- **The lines hold employee IDs and client addresses,** and everybody who can read the list reads them. No path, no file or folder name, no typed text and no error text is written.
- The texts of the guide and the user guide exist in English and Chinese only, like the rest of the interface.
- Checked with automated tests, and the guide in a real browser against the test harness (all pages, English and Chinese, light and dark theme, desktop and 390 pixels wide); not on the production server: the web log was not written to the production Redis, the compiled program was not run against the production database and Redis, and that the log page of the other application shows these lines was not checked (see [mvp-status.md](./mvp-status.md)). The known limits of the earlier versions stand.

## 0.1.10

Only the version number changes: in everything else the program is the one of 0.1.9. The version exists to try the automatic update from one release to the next on a server (see [Releasing and automatic updates](./runbook.md#releasing-and-automatic-updates)).

### Changed

- The version number is 0.1.10; `go build` is unchanged.

### Upgrade notes

1. **Nothing has to be done:** no migration, no new setting, and the service runs as before.
2. **To try the update,** make the release with `.\scripts\release.ps1` and copy `timevault.exe`, then `timevault.json`, to the release folder that the servers read (`static\cd` of the other application when `TIMEVAULT_UPDATE_URL` is `http://<server host>/api/static/cd/timevault.json`). A service that runs 0.1.9 and has its address set finds the release within its interval (10 minutes by default; **Check now** on the Settings page looks at once), waits for its running jobs and restarts into 0.1.10. The program it replaced stays next to it as `timevault.old-0.1.9.exe`.
3. **To run the test again,** publish the 0.1.9 release (its `timevault.exe`, then its `timevault.json`) in the same way: a version that differs is an update, in either direction. The script only builds the version that the source has, so keep a copy of the two files of each release.

### Known limits

- Checked with compiled programs against a scratch database and a stand-in for the static files, not on the production server (see [mvp-status.md](./mvp-status.md)). The known limits of 0.1.8 and 0.1.9 stand.

## 0.1.9

The pictures of the accounts show now, and the release has a place of its own. The cause of the missing pictures was found with the real application: it sends the `.webp` pictures as `text/plain`, and 0.1.8 only accepted `image/*`. The decisions and the alternatives are in [ADR 0015](./adr/0015-account-pictures-are-read-by-the-browser-from-their-host.md).

### Fixed

- **The pictures of the accounts were never shown (0.1.8).** The application that keeps them (the static files of the other company applications) sends a picture with `Content-Type: text/plain`, which an image does not mind but the script of 0.1.8 did not accept, and it answers a missing picture with `202` and a placeholder picture of 480×320 pixels. The script now loads each picture as an image: an error, or a picture of exactly that size, leaves the default picture. A missing picture is remembered for ten minutes (it was the whole browser session, which kept a host that had been down from being tried again).

### Changed

- **The pictures are read from `TIMEVAULT_SERVER_HOST`.** `TIMEVAULT_AVATAR_URL` is now an `http(s)` address, or a path on the host the site is opened from (the meaning it had in 0.1.8), or `off`. Not set, it is `http://<TIMEVAULT_SERVER_HOST>/api/static/hr/{id}.webp`, and there are no pictures while the server host is not set either. The browser reads them, not the service, so they show whatever address the site is opened by.
- **The content security policy** of every page lists the host of an absolute picture address in `img-src`, and nowhere else. A host name with an underscore (`prod_eng.co.example.local`) cannot be written in a policy, so the wildcard of its domain is listed instead (`http://*.co.example.local`); when no domain of two labels is left, the start-up log warns that the pictures only show when the site is opened by that same address.
- The version number is 0.1.9; `go build` is unchanged.

### Documented

- **Where the release goes.** With the static files of the other company applications, the manifest is `http://<server host>/api/static/cd/timevault.json`, and a `package_url` that is a file name leads to `http://<server host>/api/static/cd/<name>` (the service has always looked it up next to the manifest; a test now covers this layout, and a `202` for a file that is not there). The address stays an explicit `TIMEVAULT_UPDATE_URL` in the `.env`: it is not derived from `TIMEVAULT_SERVER_HOST`, so updates are only ever on because the `.env` says so.
- `configs/timevault.example.env` no longer says that a scheduled task that "repeats on failure" restarts the program after an update in the mode `exit`: the Task Scheduler setting "If the task fails, restart" did not (it was tried); a trigger that repeats every minute with "Do not start a new instance" does.

### Upgrade notes

1. **Pictures:** with `TIMEVAULT_SERVER_HOST` set, nothing else is needed. If the pictures are on the host of the site but `TIMEVAULT_SERVER_HOST` is not set, write `TIMEVAULT_AVATAR_URL=http://<host>/api/static/hr/{id}.webp`. A `.env` that sets the 0.1.8 default itself (`TIMEVAULT_AVATAR_URL=/api/static/hr/{id}.webp`) keeps working as it did, from the host the site is opened from.
2. **Automatic updates:** nothing changes. Put `TIMEVAULT_UPDATE_URL=http://<server host>/api/static/cd/timevault.json` (with `TIMEVAULT_AUTO_MIGRATE=true`) into the `.env`, and copy `timevault.exe`, then `timevault.json`, to the `static\cd` folder of the other application. A server that runs 0.1.8 with its address set updates itself to 0.1.9 from there.
3. No migration and no new required setting.

### Known limits

- The pictures are read in the clear over `http`, and the host of the pictures sees the address of every browser that shows one. A site served over `https` needs an `https` picture address.
- A person without a picture keeps the default picture only while the placeholder of the other application has the size it has today (480×320 pixels); if that application changes it, the placeholder is shown until the size in `web/assets/js/app.js` is changed.
- Checked with automated tests, with compiled programs against a scratch database, and in a real browser against the application that keeps the pictures on the computer of the build (see [mvp-status.md](./mvp-status.md)); not on the production server and not through the company's other nginx servers.

## 0.1.8

Pictures of the accounts, and a program that updates itself. A build now writes a **release folder** (`timevault.exe` and `timevault.json`); a service that is told where that folder is reads it, downloads a new version, waits for its running jobs to finish and restarts itself. The decisions and the alternatives are in [ADR 0014](./adr/0014-self-update-from-a-release-manifest.md).

### Added

- **Pictures of the accounts.** The header, the audit log (the actor), the job page and the lists of jobs (who asked), the summary of who has access to a folder and the people lists of the permission editor show the picture of an account next to its name. The picture is read from `/api/static/hr/<employee ID>.webp` on the same host (the pictures of the employees that the other company applications keep), set by `TIMEVAULT_AVATAR_URL`, where `{id}` is the employee ID and `off` turns the pictures off. Whoever has no picture, or whose picture cannot be read, keeps the default picture. The host of the pictures answers `202` with a placeholder for a missing one, so only a `200` with an image counts; the browser asks for each picture once, only when it is about to be seen, and remembers a missing one for the session. The local administrator and the names the service uses itself (`scheduler`, `updater`, `system`) have none. The content security policy is unchanged.
- **`scripts\release.ps1`** writes the release folder (default `<repository>\release`, git-ignored): `timevault.exe`, and last `timevault.json` with `latest_version`, `sha256`, `package_url` and `size`. It runs `go vet`, builds without `-X`, takes the version from the program itself, and warns when the version is the one of the release that is already there. `-BaseUrl` writes a full `package_url`; `-OutDir`, `-ExeName` and `-SkipChecks` are the other parameters.
- **Automatic update.** With `TIMEVAULT_UPDATE_URL` (an `http(s)` address, or a path of a folder or a share; empty means off), `TIMEVAULT_UPDATE_INTERVAL` (default `10m`, `1m` to `24h`) and `TIMEVAULT_UPDATE_RESTART` (`supervise` by default, or `exit`) the service reads the manifest about 10 seconds after its start and at every interval. When `latest_version` is not the running version it downloads the program next to itself (size and sha256 must match), runs it with `version` and with the new command `check-config`, stops taking jobs, waits until the running jobs are through (no time limit), swaps the file by renaming (the old program stays as `timevault.old-<version>.exe`, the newest three are kept), stops, and starts the new program. With `supervise` the process that was started stays as a small launcher that runs the new program as its child (a console window and a scheduled task keep seeing one program; Ctrl+C stops both; when the launcher is killed, for example by ending the task, the program stops too); with `exit` the process ends with the code 75 for a service manager that restarts it. The new program notes that it took over (log and audit).
- **`timevault-server check-config`** checks the settings (the environment and the `.env` file) as `serve` does and connects to nothing; exit code 1 and the reasons when they are not valid.
- **The Settings page has a card, "Program updates":** the state (up to date, checking, downloading, waiting for the running jobs, installing, problem), the version that runs, the released version, when the manifest was last read and how often. Administrators also see the address of the release and the last problem, and a **Check now** button (`POST /settings/update/check`, `POST /api/v1/update/check`).
- **A notice under the header** tells every signed-in account, while the service waits to restart, that a version will be installed as soon as the running jobs have finished and that new jobs wait until then; the script keeps it right while people move between pages.
- **Audit:** the action **Program update** (`app.update`, actor `updater`) with the stage (`staged`, `restart`, `done`, `cancelled`, `failed`) in the detail, with no path and no error text.
- **API:** `update` in `GET /api/v1/settings` (`enabled`, `state`, `latest_version`, `check_interval`, `waiting_jobs`, `checked_at`; for administrators also `manifest` and `error`), `POST /api/v1/update/check`, and the `X-TV-Notice` header on partial pages.
- **Job runner:** `Drain`, `Resume` and `Running`. While the runner is drained, queued jobs stay queued.

### Changed

- **A service with `TIMEVAULT_UPDATE_URL` must have `TIMEVAULT_AUTO_MIGRATE=true`** and refuses to start otherwise, because a new version may change the database and nobody runs `migrate` when the service updates itself.
- The summary of who has access on the Settings page and the people lists of the permission editor name accounts through the same partials as the other pages, so they show the pictures.
- The version number is 0.1.8; `go build` is unchanged.

### Upgrade notes

1. **Nothing has to be done** to keep the way a service runs: without `TIMEVAULT_UPDATE_URL` it never updates itself, and without a reachable picture host everybody has the default picture. No migration, no new required setting.
2. **To turn automatic updates on at a server** (once, by hand: older versions cannot update themselves): copy `timevault.exe` of 0.1.8 next to the `.env`, add `TIMEVAULT_AUTO_MIGRATE=true` and `TIMEVAULT_UPDATE_URL=<release folder>`, give the account of the service **Modify** on the folder of the program and **Read** on the release folder, start it. From then on a release is made with `scripts\release.ps1` and copied (program first, manifest last) to the release folder. See [Releasing and automatic updates](./runbook.md#releasing-and-automatic-updates).
3. **If a service has to go back,** put the older release in the release folder first (or empty `TIMEVAULT_UPDATE_URL`), or it updates itself to the newer one again. The previous program is `timevault.old-<version>.exe`.
4. **Pictures:** behind the company's nginx `/api/static/hr/<employee ID>.webp` is on the same host as `/tv/`, so they appear without any setting. Reaching the service directly on its own port gives the default picture. Set `TIMEVAULT_AVATAR_URL=off` to turn them off.
5. The `.env` template (`configs/timevault.example.env`) has the new settings.

### Known limits

- **No signature.** Whoever can write the release folder decides what runs on the server; the size and the sha256 only protect against a damaged or half-copied file ([security.md](./security.md)). Use a folder that only administrators can write, and `https` for an address.
- **No automatic way back.** If a new program passes the checks and then fails (a migration, a folder that is gone), the service stays down and the log says why. Going back is by hand, and a migration that was applied stays.
- **The wait for running jobs has no limit,** and while it lasts nothing starts, the scheduler's backups included.
- **The launcher of `supervise` mode keeps the code it was started with** and the old program file stays locked while it lives; a change to the launcher needs a restart of the launcher.
- Versions are compared for equality only, so a manifest with an older version is a downgrade.
- Checked with automated tests and with compiled programs against a scratch database (see [mvp-status.md](./mvp-status.md)); not on the production server, not through the company's nginx, and not with the real picture host.

## 0.1.7

What an account may do is now decided for each monitored folder: **Browse**, **Back up** (back up now, including the full re-read) and **Full control**, given to guests, to everybody who is signed in, or to single employee IDs, and set on the Settings page together with the folder. Administrators have full control of every folder. A folder that a visitor may not browse is not there for them at all. The decisions and the alternatives are in [ADR 0013](./adr/0013-per-folder-access-levels.md).

### Added

- **Three levels per folder.** Each includes the ones before it. Browse: see the folder, its history, jobs and audit events, and restore from it (which needs a signed-in account). Back up: also **Back up now**, **Full re-read**, **Verify** and stopping the jobs of the folder. Full control: also change the folder's name, display folder, exclude patterns, on or off, schedule, versions kept and who may do what with it; not the folder on the server's disk, and not adding folders (administrators only). Guests can only be given Browse.
- **Who may do what** on the Settings page: three lists per folder (Browse, Back up, Full control) with check boxes for **Guests (not signed in)**, **Everyone who is signed in** and the people of the user directory (by name and employee ID, with a box to find one). They are in the form that adds a folder (administrators) and in the form that edits it (administrators and whoever has Full control); the forms are built when asked for (`/settings?add=1`, `/settings?edit=<id>`).
- **Hidden folders.** A folder that a visitor has no level on is missing from the Explorer, Time Machine, Backups, Settings, Audit and job pages and from the API, and asking for it directly gives the same "not found" as for a folder that does not exist (a visitor who has not signed in is told that signing in may show it). A refusal for a folder that can be seen is a `403`, and the audit log shows it as **Access denied** with the folder and the level that was needed.
- **API:** `level` (and, for those with Full control, `access`) in `GET /api/v1/sources`; `access` in `POST /api/v1/sources` and `PATCH /api/v1/sources/{id}`; `confirm_lockout` and the error `lockout_not_confirmed`. A person in `access` may be written `user:<employee ID>`.
- **A warning before somebody gives up their own Full control.** When somebody who is not an administrator saves lists that no longer give them Full control, the form asks for a tick and the API answers `409 lockout_not_confirmed` until `confirm_lockout` is sent.
- **A revision of the lists** (`access_rev`) in the edit form, in `GET /api/v1/sources` (for those who have Full control) and in `PATCH /api/v1/sources/{id}`. A form that did not change the lists leaves them alone, so saving a schedule cannot bring back grants that somebody else took away while the form was open; a form or a request that changes them is refused (`409`, `access_changed`) when somebody else has changed them since, and the form comes back with the lists as they are now and with what else was typed.
- **Migration `0005_source_access`** (table `source_access`), and the list of the active accounts of the Redis user directory for the editor (`Directory.Accounts`, kept for a minute).

### Changed

- **Rights are per folder.** The rule that every signed-in account may back up, verify, cancel jobs and restore on every folder is gone; each folder says so. A restore needs Browse on the folder and a signed-in account.
- **What is shown is cut to the visible folders:** the Explorer and Time Machine selectors, the Backups, Settings, Audit and job pages and their API, the counts of queued and running jobs on the Status page, and the table that hides the server's real folders in text. Events that belong to no folder (sign-ins and the like) stay visible to every signed-in account, as before. The audit record of a refused request holds the route, not the path that was typed.
- **The pages that show a folder check a signed-in visitor with the user directory** (as the pages that change something already did), so an account that was deactivated or demoted is a guest at once.
- **A change of a folder** checks the grants again in its own transaction, after it has locked the row, so a Full control that was revoked meanwhile cannot undo its own revocation. Somebody who is not an administrator can never write the folder on the server's disk (`root_path` from them is `403`).
- **Restore keys.** Repeating a restore with the same `idempotency_key` returns the original job only to the account that started it for that folder; a key that somebody else used is `409`.
- **Audit.** The events about a folder (a refusal, a stopped job, the creation and the change of a folder) carry the folder; older `job.cancel` events are attributed through their job. Everybody but administrators sees the events of the folders they may browse and the events that belong to no folder.
- **The Settings page** shows the level on each folder, and the **Edit** button only where the visitor has Full control. Enter in the box that finds a person no longer saves the form.
- **Who may do what is for those who may change it**, also in the audit log: the lists in the details of the events that create a folder or change its lists (`access`) are `[hidden]` for those who only browse or back up the folder.
- **A recovery point that is not one of the folder** in a restore preview or start is answered `404`, like a number that does not exist; it used to be a `400` that told that the point exists in another folder.

### Upgrade notes

1. **Apply the migration:** `timevault-server migrate`, or start with `TIMEVAULT_AUTO_MIGRATE=true`. It gives every folder that exists what everybody could do until 0.1.6 (guests browse, everybody who is signed in may back up and restore), so nothing changes until an administrator narrows it with **Edit** on the Settings page. A folder that is added afterwards has no access until somebody is given it (only administrators see it).
2. **Do not start 0.1.6 against a database that migration `0005` has changed.** 0.1.6 does not know the table, so it would let every visitor see every folder and every signed-in account back up and restore them again. If you have to go back, put the database from before the upgrade back.
3. **Scripts that use the API:** `GET /api/v1/sources` and the other calls only know the folders the caller may browse, and a request for another folder is `404`; `PATCH` needs Full control and `POST` an administrator, as before. A script that signs in with an ordinary account keeps working on the folders that existed; for a folder that is added later the account needs a level on it. The employee IDs in `access` are stored and shown in upper case. A script that reads the lists and writes them back can send the `access_rev` it read together with `access`, and is told (`409`) when somebody changed them meanwhile.
4. The build command and `.env` do not change.

### Known limits

- Rights are for a monitored folder as a whole, not for a path inside it; NTFS permissions and Active Directory groups are not consulted.
- Not closed (see [security.md](./security.md) and [ADR 0013](./adr/0013-per-folder-access-levels.md)): a restore that is already queued or running goes on when the account that started it loses Browse; somebody with Full control who renames their folder to the name of a folder that they cannot see is told that the name is taken; while Redis cannot answer, a session is trusted as issued, so an account that was deactivated or demoted keeps its rights until Redis answers again.
- The editor lists every active account of the user directory in each of the three lists, so the form grows with the directory (checked with 303 accounts); the list is read from Redis at most once a minute.
- Checked with automated tests and with the compiled program in a browser against a scratch database and a fake Redis (see [mvp-status.md](./mvp-status.md)); not with the company's Redis and real accounts.

## 0.1.6

A single sign-on that is refused because of the addresses now says why, and the runbook describes two proxies in a row. It was found when the site was opened through a second server (`http://10.135.36.81/tv/`, whose nginx forwards to the nginx of `prod_eng`): every single sign-in ended with "The sign-in could not be matched to this browser". The reasons and the alternatives are in the update of [ADR 0009](./adr/0009-single-sign-on-and-trusted-proxies.md).

### Added

- **What a refused address check records.** The audit record of a single sign-on that was refused because of the addresses (`address_mismatch`, `browser_address_changed`) now has `connection` (the address that connected: the nearest proxy), `trusted_proxy` (whether that address is in `TIMEVAULT_TRUSTED_PROXIES`) and `forwarded` (the `X-Forwarded-For` header, cut to 256 characters, when there was one), next to `started_from` and `sso_address`. The service log has a warning with the same, and a hint on how to read it. A server's address in `started_from` means that a proxy in front hides the browser; `trusted_proxy` `false` with `forwarded` set means that the proxy is not listed.
- **Two proxies in a row** in [runbook.md](./runbook.md#two-proxies-in-a-row): what goes wrong, the nginx lines that fix it, a second way, and how to check.

### Changed

- The runbook, the security notes and [ADR 0012](./adr/0012-base-path-behind-a-reverse-proxy.md) no longer say that the proxy has to be the first one: the proxy next to TimeVault has to pass on the address of the browser, whether it is the first or the second.

### Upgrade notes

1. **The program behaves as before** except for the extra details of a refused sign-in.
2. **If another nginx sits in front of the one that serves TimeVault,** add `set_real_ip_from <address of the front nginx>; real_ip_header X-Forwarded-For; real_ip_recursive on;` to the `/tv/` block of the nginx next to TimeVault and reload it. `.env` stays as it is.

### Known limits

- Checked with the real nginx 1.24 on one computer, with the two `/tv/` blocks of the company's configuration and loopback addresses for the servers, and with automated tests of the new records; not on the company's servers.
- A browser that reaches the front server over IPv4 and the sign-on service over IPv6 (or the reverse) is still seen with two addresses; the new details show both.

## 0.1.5

TimeVault can be served under a path of a host name that other applications share, such as `http://prod_eng.co.murata.local/tv/`. Until now it assumed that it is at the root of its address, and behind `/tv/` the first redirect left the prefix and ended on another application. The reasons are in [ADR 0012](./adr/0012-base-path-behind-a-reverse-proxy.md).

### Added

- **`TIMEVAULT_BASE_PATH`** (for example `/tv`; empty by default, which changes nothing). When it is set, every address that the pages, the redirects and the cookies give out carries the prefix: the links, forms, files and icons of the pages, every `Location` header (also those of the API and the redirects of the web server itself), the progress polling of a job, the single sign-on, and the cookies `tv_session`, `tv_lang` and `tv_flash`, which are limited to the prefix so that the other applications of the host name do not receive them. A request is accepted with or without the prefix, so the proxy may keep it (recommended) or take it off. The bare prefix (`/tv`) is sent to `/tv/`. The start-up log says `serving under a path prefix`; the Settings page shows the **Address prefix** and `GET /api/v1/settings` has `base_path`.
- A tested nginx block, and what to check, in [runbook.md](./runbook.md#behind-a-reverse-proxy-under-a-path).

### Changed

- The page to return to after a sign-in, a language switch or a back link is accepted with the prefix written into it (the script puts the address of the page, with the prefix, into those links) and is checked again after the prefix is taken off, so `/tv//host` cannot become `//host`.
- The `ok` answer of `POST /auth/sso/poll` gives `next` with the prefix, ready for the browser.

### Upgrade notes

1. **Nothing changes without the setting.** A service that is at the root of its address is served exactly as before.
2. **To serve it under `/tv/`,** put `TIMEVAULT_BASE_PATH=/tv` into `.env` and restart. An nginx block that takes the prefix off (`rewrite ^/tv(/.*) $1 break;`) keeps working; the block in the runbook that passes the address on unchanged is simpler.
3. **The client address.** In the first nginx, set `proxy_set_header X-Forwarded-For $remote_addr;` and list the proxy in `TIMEVAULT_TRUSTED_PROXIES`. `$http_x_forwarded_for`, which a block written for a second proxy uses, lets a browser choose the address that TimeVault records (it was reproduced).

### Known limits

- Under a path prefix TimeVault shares its origin (scheme, host and port) with the other applications of the host name; a host name or a port of its own is the stronger setup (see [security.md](./security.md)).
- Opened on its own address without the prefix (`http://127.0.0.1:8660/explorer`), a page is shown, but the browser does not send the session cookie to it. Links and redirects lead to the prefixed addresses.
- Checked with the real nginx and a browser against a scratch database, not on the company's server, and not with the company's single sign-on service.

## 0.1.4

Single sign-on with the Windows account, folder sizes from Everything, the duration of every operation in the audit log, a limit of versions per file with rolling deletion, and automatic backups that are spread out instead of all starting together. The reasons are in [ADR 0009](./adr/0009-single-sign-on-and-trusted-proxies.md), [ADR 0010](./adr/0010-version-limit-and-garbage-collection.md) and [ADR 0011](./adr/0011-staggered-scheduler-and-change-probe.md).

### Added

- **Single sign-on.** When `TIMEVAULT_SSO_HOST` is set (the host of the company sign-on service; it can change, so it is one line in `.env`), the login page has a second button, "Sign in with Windows (SSO)". It opens the sign-on page in a window, waits for the sign-on service to record who the browser is in Redis (`sso_login_<token>`), and signs that employee in when the account in Redis is active and the address matches the browser's. The accounts, the roles and the password sign-in are unchanged. New endpoints `POST /auth/sso/start` and `POST /auth/sso/poll`. The Settings page and `GET /api/v1/settings` show the sign-on service (`sso_host`). The audit log records the method (`sso` or `password`), the Windows user and, for a refused sign-in, the reason.
- **`TIMEVAULT_SSO_REQUIRE_SAME_IP`** (default `true`) and **`TIMEVAULT_TRUSTED_PROXIES`**. Behind a reverse proxy TimeVault only sees the address of the proxy. List the proxies in `TIMEVAULT_TRUSTED_PROXIES` and their `X-Forwarded-For` header gives the real address of the browser, for the sign-in check, for the **From** column of the audit log and for the sign-in throttle.
- **Folder sizes from Everything** on the Explorer: a folder row shows the size of everything inside it, as the index of Everything knows it (also in search results), and folders can be sorted by size. The modified time of a folder, read from the disk, was already shown. It needs "Index folder size" in Everything and `TIMEVAULT_EVERYTHING_URL`; without them the size cell shows "-" as before. The Time Machine and the versions page do not show folder sizes.
- **A Duration column in the audit log.** Backups, verifications, restores and the deletion of old versions record how long they ran. For a backup the page also shows the speed of the data it copied, so the first backup of a big folder tells how fast the disk and the repository are. The Settings page shows "Last run took" for every monitored folder. The API has `duration_ms` on audit events and `last_run_ms` on monitored folders, and the `backup.finish` record holds `bytes`, `new_bytes` and `new_objects`.
- **A limit of versions per file** for each monitored folder: the field "Versions kept per file" on the Settings page (0 keeps everything, up to 10000) and `max_versions` in the API. When a file has more versions, the older ones are deleted and the repository content that nobody needs any more is freed. Recovery points that lost versions are marked **Partial**. A "Version cleanup" job runs when a limit is set or lowered, and lowering it asks for confirmation (`confirm_prune`). The same job is queued when the deletion right after a backup could not run (for example because a verification of the folder was running), so that it is not forgotten. New audit action `retention.prune` ("Old versions deleted").
- **Automatic backups that are spread out,** with the settings `TIMEVAULT_SCHEDULER_PARALLEL`, `TIMEVAULT_SCHEDULER_GAP`, `TIMEVAULT_SCHEDULER_REST`, `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE` and `TIMEVAULT_SCHEDULER_FULL_SCAN_EVERY`, and the setting **`TIMEVAULT_PROCESS_PRIORITY`** (see Changed).
- Migration `0004_v014.sql` (`audit_events.duration_ms`, `sources.max_versions`, `last_run_ms`, `last_walk_at`, `last_walk_items`, `recovery_points.partial`, the job kind `prune`, an index on the versions' checksums).

### Changed

- **Automatic backups no longer start all together.** In 0.1.3 every folder whose interval had passed was queued at the next tick. Now one automatic backup runs at a time (`TIMEVAULT_SCHEDULER_PARALLEL=1`), with a gap between two starts (`auto`: the gap that just keeps up with all the schedules, so 10 folders of 60 minutes start one every 6 minutes, within 30 seconds and 10 minutes) and a rest after each run (`auto`: as long as the run took, within 30 seconds and 10 minutes). When several folders are due, the ones without a recovery point come first, then the most overdue in proportion to its interval, then the one whose last run was the quickest. A backup started by hand is not affected.
- **The service runs at a lower priority** by default (`TIMEVAULT_PROCESS_PRIORITY=below_normal`), so that a backup scan yields to the file shares of the same server. Set `normal` to get the old behaviour.
- A restore or a verification of a folder is refused (HTTP 409 `prune_running`) while its older versions are being deleted, and so is a change of its version limit. A version cleanup that is only queued refuses nothing. A restore or verification that was queued before the deletion began waits for it to end.
- **The job queue lets a version cleanup take turns with the other jobs of its folder.** A cleanup is not started while a backup, a restore or a verification of the folder runs, and none of them is started while it runs. A job that has to wait stays in the queue and holds no worker, and a backup that waits for a cleanup neither fails nor uses up its schedule interval.
- Changing the exclude patterns of a monitored folder makes its next scheduled run scan the folder, also when the Everything probe is on (it forgets the last scan).
- With the Everything probe on, a tick asks Everything at most 25 times, and an Everything that does not answer is left alone for a minute.
- The page that a single sign-in returns to is limited to 2,048 bytes (a longer one becomes `/`); the same limit applies to the `next` of the password sign-in.
- Verifying a partial recovery point still checks the objects, but skips the comparison with the manifest and says so.
- When `TIMEVAULT_TRUSTED_PROXIES` is set, the client address of a request is taken from `X-Forwarded-For` if the request comes from one of those proxies.
- Folder sizes, when they are known, take part in sorting by size. The size of a folder in `GET /api/v1/files` is the one from Everything, or 0 when it is not known.
- The audit log has one more column; the job pages show the new phases "Deleting old versions" and "Freeing space".
- The `.env` template that `scripts\dotenv.ps1` writes knows `TIMEVAULT_SSO_HOST`, and [configs/timevault.example.env](../configs/timevault.example.env) describes every new setting.

### Upgrade notes

1. **Database.** Apply migration `0004` (`TIMEVAULT_AUTO_MIGRATE=true`, or `timevault-server migrate`). It adds nullable columns, one flag that defaults to false, a wider check on the job kind and two indexes. The previous version keeps working against the migrated database, but it ignores the version limit.
2. **Every monitored folder keeps all its versions** until an administrator sets a limit.
3. **Single sign-on.** Set `TIMEVAULT_SSO_HOST` to turn it on; without it the login page is as before. The sign-on service must write its results to the same Redis as `TIMEVAULT_REDIS_URL`. Behind a reverse proxy set `TIMEVAULT_TRUSTED_PROXIES` (recommended; the proxy has to pass `X-Forwarded-For` and keep the `Host` header), or set `TIMEVAULT_SSO_REQUIRE_SAME_IP=false` if the proxy cannot pass the real address. With neither, every single sign-in ends with "The sign-in could not be matched to this browser".
4. **Folder sizes.** In Everything turn on Tools > Options > Indexes > "Index folder size", and keep `TIMEVAULT_EVERYTHING_URL` set.
5. **The Everything probe of the scheduler is off.** To turn it on set `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE=true` once Everything monitors the volumes of the folders and has "Index recently changed date" on (see [runbook.md](./runbook.md#scheduler-settings)).
6. **API callers.** Monitored folders have `max_versions` and `last_run_ms`, recovery points have `partial`, audit events have `duration_ms`, `GET /api/v1/settings` has `sso_host`, `PATCH /api/v1/sources/{id}` takes `max_versions` and `confirm_prune`, and two new 409 error codes exist (see [api.md](./api.md)).

### Known limits

- Deleted versions are gone for good. A recovery point that lost versions no longer shows the files whose versions were deleted, so a restore from it can be incomplete.
- The space of deleted versions is freed only at a time when no backup runs, and the service forgets that a sweep is pending when it restarts: the next deletion of old versions sweeps everything again.
- The sizes of folders are those of the index of Everything, which can lag a little behind the disk. The Time Machine and the versions page show none.
- The sign-on check compares addresses. With `TIMEVAULT_SSO_REQUIRE_SAME_IP=false`, a sign-in can be forced on a person who opens a link that carries somebody else's token (see [ADR 0009](./adr/0009-single-sign-on-and-trusted-proxies.md)).
- The pace of the automatic backups is kept in memory: after a restart the first one may start at once.
- With the probe on, a change that Everything has not seen yet is found by the next scan that is not skipped, at the latest after `TIMEVAULT_SCHEDULER_FULL_SCAN_EVERY`.

## 0.1.3

Lists you can sort, filter and page, a Type column, display folders for the monitored folders, and no more real folders of the server for anyone but administrators. The reasons are in [ADR 0007](./adr/0007-display-folders-and-hiding-server-paths.md) and [ADR 0008](./adr/0008-folder-lists-are-cut-on-the-server.md).

### Added

- **A Type column and a type filter** on the Explorer, the Time Machine and the search results. The type is the extension in capitals (`PDF`, `XLSX`), "Folder", "Link" for junctions and symbolic links, and "File" for a file without an extension. The filter lists what the folder holds with a count (`PDF (40)`) and offers "Folders" and "Files" as a whole.
- **Sorting by name, type, size or modified time, in both directions, over the whole folder.** Before, only the rows that had been loaded were sorted, in the browser. Folders always come first.
- **Pages instead of "Load more".** 100 items a page by default (50, 100, 200 or 500 can be chosen, 50, 100 or 200 for search results) with previous/next links and page numbers above and below the list, and a count ("Showing 101–200 of 10,000"). Sort, filter and page size are in the address, so a link keeps them, and changing the filter or the page size starts again at page 1. A folder of 10,000 files opens in about 0.1 s and one of 50,000 in about 0.5 s on the development machine. "Select all" selects the items of the current page.
- **Buttons that jump to the top and to the bottom of the page**, on every page that is long enough to need them.
- **Display folders.** A monitored folder can have a display folder, the network path people open it with, such as `\\sgmeslt595.co.murata.local\TimeVault\monitor` for `D:\TimeVault\monitor`. Administrators enter it on the Settings page (new field "Display folder"; the real folder is now called "Folder on the server") or with `display_path` in `POST` and `PATCH /api/v1/sources`. It can be changed at any time, also when the folder has backups.
- **`TIMEVAULT_SERVER_HOST`**, the name of this server as people type it in network paths. When it is set, a display folder is **required** for every monitored folder and its host must be this one (case does not matter; it is stored the way the setting spells it). A folder on another server is refused, because this server's search and restore only work with its own folders. When it is not set, a display folder is optional and only its syntax is checked.
- **`TIMEVAULT_RESTORE_DISPLAY_ROOT`**, the restore folder as people reach it over the network (`\\sgmeslt595.co.murata.local\TimeVault\restore`). It must be on `TIMEVAULT_SERVER_HOST`.
- **A "Location" line with a Copy button** on the Explorer, the Time Machine and the page of a file's versions: the display folder of what is on screen. Administrators also see the real folder there.
- Migration `0003_display_path.sql` (`sources.display_path`), `server_host` and `restore_display_root` in `GET /api/v1/settings`, and the list parameters of the API (see [api.md](./api.md)).

### Changed

- **Only administrators see the folders of the server's disk.** Everybody else, signed in or not, sees display folders: on the Explorer, the Time Machine, versions, Backups, Settings, restore previews and restore jobs. The backup folder (the repository) is not named for them; the Settings and Status pages only say how full it is. Texts that quote a real folder are rewritten for them: job errors and logs, restore item messages, the reasons a file was not captured, audit details and component details. A folder with a display folder becomes its display path, a folder without one becomes `[<name of the monitored folder>]`, the backup folder `[backup folder]` and the restore folder its display root or `[restore folder]`.
- `GET /api/v1/sources` returns `root_path` to administrators only (every signed-in account got it before) and `display_path` to everybody. `GET /api/v1/settings` returns `repository`, `restore_root` and `env_file` to administrators only. The `destination` of a restore preview is the display path; administrators also get `destination_real`.
- **A restore can select up to 500 paths** (it was 50), so that "Select all" on a page of 500 works.
- The Settings page for accounts that are not administrators no longer shows the repository folder, the real restore folder and the settings file.
- The deleted-items panel of the Explorer appears on the first page of a folder only, and follows the type filter.
- A long restore selection is folded into "N items selected" on the preview and job pages.
- `scripts\dev-demo.ps1` gives the demo folder a made-up display folder when `TIMEVAULT_SERVER_HOST` is set. `scripts\dotenv.ps1` and the `.env` template know the two new settings.

### Upgrade notes

1. **Database.** Apply migration `0003` (`TIMEVAULT_AUTO_MIGRATE=true`, or `timevault-server migrate`). It adds one nullable column; the previous version keeps working against the migrated database.
2. **Settings.** Add `TIMEVAULT_SERVER_HOST` and `TIMEVAULT_RESTORE_DISPLAY_ROOT` to `.env` (see [configs/timevault.example.env](../configs/timevault.example.env)). The service refuses to start when the restore display root is not a network path or is on another host.
3. **Existing monitored folders have no display folder.** With `TIMEVAULT_SERVER_HOST` set, an administrator has to give each of them one on the Settings page before it can be edited again (the Settings page marks them "No display folder yet"). Browsing, backups, automatic schedules and restores keep working meanwhile. Ordinary accounts see no location for such a folder, and `[<name>]` in texts that quote it.
4. **API callers.** Anyone who read `root_path` as an ordinary account has to use `display_path`, or an administrator account. `GET /api/v1/files` and `GET /api/v1/history/tree` behave as before unless they are given a new parameter; `files` now also returns `unfiltered`, `types` and a `type` for every entry, and its `total` counts the items that match the filter.
5. **Search (Everything).** Nothing changed in the service. To turn it on for an Everything you already run, see the section of [runbook.md](./runbook.md) of that version (Everything was removed in 1.0.1; search is described in [Search index](./runbook.md#search-index) now).

### Known limits

- The service checks the host of a display folder, not that the share really leads to the monitored folder. A wrong share name shows people a path that does not exist.
- Hiding the real folders works on text: a folder written in an unusual way (a short 8.3 name, a drive letter that is another name for the same disk) is not recognised.
- The deleted-items panel shows at most 500 items, on the first page only.
- Every page of a list reads the whole folder, so a folder with hundreds of thousands of entries takes seconds to open.

## 0.1.2

One settings file for the development setup, a warning when the environment overrides it, and a clearer Settings page.

### Changed

- **`.env` in the repository folder is the only settings file.** The dev scripts used to keep settings in four more files: `data\local.env` (`TIMEVAULT_GO_ROOT`), `data\pgdev\db.env` (the database URLs), `data\dev\server.env` (backup and restore folder, session key, local administrator) and `data\everything\everything.env` (search). They now read and write `.env`. The first time a script runs, it moves the settings of those files into `.env` (a key that `.env` already has keeps its value) and deletes the old files, but only after it has checked that every setting is in `.env`; a file with lines that are not `KEY=VALUE` is left alone with a warning.
- `scripts\dev-run.ps1` removes the `TIMEVAULT_*` variables that are left in your terminal before it starts the service, and says which, because they would override `.env`. `scripts\dev-env.ps1` does the same for your session, sets `TIMEVAULT_ENV_FILE`, and loads only what tests and tools read (`TIMEVAULT_TEST_*`, `TIMEVAULT_GO_ROOT`, `TIMEVAULT_PG_BIN`, `TIMEVAULT_EVERYTHING_EXE`); the settings of the service are no longer copied into the environment. `dev-run.ps1` no longer leaves `TIMEVAULT_LISTEN_ADDR` or `TIMEVAULT_ENV_FILE` in the terminal when it ends.
- `scripts\dev-demo.ps1` takes the address of the server from `TIMEVAULT_LISTEN_ADDR` in `.env` (it was a fixed default).
- The Settings page explains the backup folder and the restore folder, and says that a `TIMEVAULT_*` environment variable overrides the file. The comments in `.env` and in `configs/timevault.example.env` do the same.

### Added

- **The service names the settings that the environment overrides.** When a `TIMEVAULT_*` environment variable has another value than the same key in the `.env` file, the start-up log has a warning with the names (never the values), and `check-redis-users` prints them too.

### Fixed

- **The service listened on the old port 8470 although `.env` said 8660.** The 0.1.0 `scripts\dev-run.ps1` set `TIMEVAULT_LISTEN_ADDR=127.0.0.1:8470` in the PowerShell session that ran it and left it there; an environment variable wins over `.env`, silently. The scripts no longer leave variables behind, remove such leftovers, and the service reports the override.

### Upgrade notes

1. Run `scripts\dev-run.ps1` (or any other `scripts\dev-*.ps1`) once. It moves the settings of `data\local.env`, `data\pgdev\db.env`, `data\dev\server.env` and `data\everything\everything.env` into `.env` and deletes those files.
2. Close the terminals in which you ran an older `dev-run.ps1`, or run `Remove-Item Env:TIMEVAULT_LISTEN_ADDR` there. The scripts remove such variables too.
3. Whatever of your own read one of the four old files (a shortcut or a script that loads `data\pgdev\db.env`, for example) has to read `.env` now.

## 0.1.1

Open browsing, company sign-in from Redis, a Settings page for the monitored folders, automatic backups, and a new default port. The reasons are in [ADR 0005](./adr/0005-redis-user-directory-and-open-browsing.md) and [ADR 0006](./adr/0006-settings-in-env-and-database-and-scheduled-backups.md).

### Added

- **Open browsing.** Anyone who can reach the address can use the Explorer, the Time Machine, file versions, Backups and backup jobs without an account. Everything that changes data needs an account, and so do the audit log, the status and settings pages and restore jobs. A visitor never sees the folders' paths on the server's disk, who requested a job, why it failed or its log. See [Who may call what](./api.md#who-may-call-what).
- **Company sign-in from Redis.** Accounts are read, read-only, from the `app_user_*` hashes of the other (dash) application. A user signs in with the employee ID, the name or the e-mail address. `Type` = `admin` makes an administrator and any other type a normal user. A deactivated account cannot sign in and loses an open session within a minute. If Redis does not answer, browsing keeps working. New settings: `TIMEVAULT_REDIS_URL`, `TIMEVAULT_REDIS_KEY_PREFIX` (default `app_user_`), `TIMEVAULT_REDIS_TIMEOUT` (default 3 seconds).
- **Two roles.** Every signed-in account can back up, verify, cancel a job, restore, and open the audit log, status and settings pages. Only `admin` accounts add or change monitored folders. The local administrator (`TIMEVAULT_ADMIN_PASSWORD_HASH`) is optional and counts as an `admin`.
- **Settings page** (`/settings`). It shows the monitored folders with their schedule, the backup folder and the restore folder with the free space of the repository, and the running configuration without secrets. Administrators add and edit monitored folders there (name, folder, exclude patterns, on or off, automatic schedule); the API offers `POST /api/v1/sources` and `PATCH /api/v1/sources/{id}`, and `GET /api/v1/settings` returns the running configuration.
- **Automatic backups.** A monitored folder can have a schedule of 1 to 43200 minutes. A run that finds nothing changed leaves no recovery point, no job and no audit record.
- **`.env` file.** Deployment settings (database, Redis, listen address, backup and restore folders, session key, search) are read from the environment and from a `.env` file; the environment wins. [configs/timevault.example.env](../configs/timevault.example.env) is the template.
- **`timevault-server check-redis-users`** reports how much of the Redis user directory can be used, without printing names, e-mail addresses, keys or passwords.
- Migration `0002_schedule.sql` (`sources.schedule_minutes`, `sources.last_run_at`), the audit action `source.update`, and the errors `source_busy` and `source_disabled` (HTTP `409`).

### Changed

- **The default port is `8660`** (it was `8470`).
- **A way to sign in is required.** At least one of `TIMEVAULT_REDIS_URL` and `TIMEVAULT_ADMIN_PASSWORD_HASH` must be set (unless `TIMEVAULT_AUTH_DISABLED=true`, loopback only). Before, the local administrator was required.
- **"Source" is called "monitored folder"** in the interface. The path of a monitored folder that already has a recovery point cannot be edited, and monitored folders are switched off, never deleted.
- **Session cookies have a new format.** The cookies of 0.1.0 are rejected, so everybody signs in again once.
- **Sign-in limits.** An attempt is counted when it starts: 5 attempts per client address and 10 failures per account name in 10 minutes. A sign-in that failed because Redis did not answer is not held against the account.
- `POST /backups/sources` was replaced by `POST /settings/sources` (administrators only), and `POST /api/v1/sources` now needs an administrator. Starting a backup of a switched-off folder returns `409 source_disabled`. Changing the folder of a monitored folder while its backup runs returns `409 source_busy`.
- **Scripts.** `scripts\dev-run.ps1` works with a PostgreSQL server you already have (the private cluster on port 55432 is started only when the database settings point at it), creates a commented `.env`, and `-Port` is optional. `scripts\dev-db.ps1` refuses to overwrite or delete a `db.env` that points at another server. `scripts\dev-demo.ps1` uses port 8660.
- **New Go modules.** `github.com/redis/go-redis/v9` (v9.22.0) to read the Redis user directory, and `github.com/alicebob/miniredis/v2` (v2.40.0, tests only). See [ADR 0005](./adr/0005-redis-user-directory-and-open-browsing.md).

### Fixed

- The language links and the sign-in link returned to the page that was first loaded, instead of the page on screen, after navigating inside the page without a reload.

### Upgrade notes

1. **Port.** The default listen address is now `127.0.0.1:8660`. Update bookmarks and any reverse proxy, or set `TIMEVAULT_LISTEN_ADDR` to keep the old port.
2. **`.env`.** A `.env` file in the working directory, next to `timevault-server.exe`, or the one named by `TIMEVAULT_ENV_FILE` is now read. Environment variables win over the file.
3. **Database.** Apply migration `0002` before the new version serves requests: set `TIMEVAULT_AUTO_MIGRATE=true` or run `timevault-server migrate`. `scripts\dev-run.ps1` already does it for the development setup. The migration only adds two columns; existing data and monitored folders stay as they are, and every existing monitored folder stays manual-only until you give it a schedule.
4. **Redis.** To let company accounts sign in, put `TIMEVAULT_REDIS_URL=redis://:<password>@127.0.0.1:6379/0` (your own address and password) into `.env`. Then run `timevault-server check-redis-users` once from the same folder, against the real Redis, and fix what it reports. Without a Redis URL only the local administrator can sign in.
5. **Local administrator.** `TIMEVAULT_ADMIN_PASSWORD_HASH` and `TIMEVAULT_ADMIN_USER` keep working. The administrator is optional now.
6. **Sessions.** Everybody has to sign in again once.
7. **API.** Callers of `POST /api/v1/sources` need an administrator account. `GET /api/v1/jobs/{id}` hides `requested_by`, `error` and `events` from callers without an account.
8. **Tests.** `go test` needs `TIMEVAULT_TEST_DATABASE_URL`. When `data\pgdev\db.env` points at your own PostgreSQL server, create the `timevault_test` database there; the private cluster on port 55432 is no longer required.
9. **Network.** Do not open the service to other computers without HTTPS in front of it (see [security.md](./security.md)): company passwords are posted to it and are stored in plain text in Redis.

### Known limits

- The Redis user directory has been tested against an in-process fake with pickle data written by Python, not against the company's own Redis. Run `check-redis-users` on it once.
- Anonymous visitors see the names, sizes, modification times and structure of every monitored folder and its history. Not the contents.
- Behind a reverse proxy all visitors share one address in the sign-in limits, because `X-Forwarded-For` is not trusted. A name can be locked out for ten minutes by ten wrong attempts, the local administrator included.
- A login that matches more than 200 Redis keys is refused as ambiguous. A stale duplicate record of an employee ID is not resolved.
- There is no retention, so automatic runs that find changes add recovery points for good. A scheduled folder that cannot be read produces one failed job and one audit record per interval.
- A manual backup request that finds an automatic backup already queued or running is attached to it. If that run finds nothing changed, its job is deleted, so `GET /api/v1/jobs/{id}` then returns `404`.
- Two administrators who edit the same monitored folder at the same time: the last save wins.

The full lists are in [security.md](./security.md) and [mvp-status.md](./mvp-status.md).

## 0.1.0 (MVP)

A vertical slice on a local NTFS folder: browse, back up, keep history, verify and restore, with one administrator, a manual start only and port `8470`. See [mvp-status.md](./mvp-status.md) for what was done and what was not.

---

# 中文

## 概述

TimeVault 每个版本改了什么，以及升级时要做什么。最新的在最前面。

## 1.5.5

主题、语言和退出登录重新成为顶栏上的按钮（[ADR 0026](./adr/0026-theme-language-and-sign-out-back-in-the-header.md)）。

### 修改

- **顶栏：** 已登录的账号在顶栏上直接看到太阳/月亮按钮、EN / 中文 和退出登录，与 1.5.4 之前一样；姓名只显示当前登录的是谁，不再打开菜单。**管理**菜单和 **Aa** 按钮保留。
- **文字较大或窗口较窄时：** 顶栏分级收缩（姓名只剩头像，TimeVault 字样只剩徽标，标签只剩图标，最后标签单独占一行）。分级跟随文字大小，所以按钮始终在窗口内，例如 1920 屏幕上的 200%。

### 修复

- 窗口较窄时，顶栏把账号的头像和姓名一起隐藏，只剩一个空的圆角框；现在头像会保留。

### 升级

无需操作。

## 1.5.4

页面铺满屏幕，顶栏更简洁，文字可以调大调小，审计日志的详情也能看清了（[ADR 0025](./adr/0025-full-width-header-menus-text-size-audit-details.md)）。

### 修改

- **使用窗口的全部宽度：** 表格和列表随屏幕（1920 和 4K）变宽；表单、数字字段和正文保持易读的宽度，用户手册仍居中。
- **顶栏：** 文件浏览、时间机器、备份和服务器仍是标签；审计、设置和状态（管理员还有个人电脑和权限）放在**管理**菜单里；主题、语言和退出登录放在点姓名打开的菜单里。访客在顶栏中仍直接看到主题、语言和登录。
- **文字大小：** **Aa** 按钮把所有文字调到原来的 50% 到 200%；浏览器会记住选择。
- **审计日志：** 事件的详情单独显示在事件下面一行，每项信息、列表的每个条目各占一行，较长的折叠为第一行；"对象"列写出对象的种类（文件夹、任务、共享 ……）。API 不变。
- 在 1920 和 4K 屏幕上发现并修正的小问题：数字字段不再横跨整个表单，权限页面和个人电脑页面表单中的按钮保持原来的大小，较长的对象或详情会换行，而不是把表格撑宽。

### 升级

无需操作。指向 `/audit`、`/settings` 或 `/status` 的链接和书签仍然有效；只是它们按钮的位置变了。

## 1.5.3

服务器的共享、本机组和 NTFS 权限改在 TimeVault 中设置，不必再用资源管理器（[ADR 0024](./adr/0024-windows-shares-and-permissions.md)）。本版也包含未发布的 1.5.2。

### 新增

- **权限页面**（管理员，在 Windows 上）：服务器的共享（以及每个共享中的监控文件夹）和本机组，每次都从 Windows 读取。共享文件夹（允许 Authenticated Users 连接；其余由 NTFS 权限决定）、修改共享的备注和共享权限、停止共享。
- **共享文件夹及其中每个文件夹的 NTFS 权限：** 给本机组、域组和个人设置读取、修改、完全控制（工号代表 `<域>\<工号>`）；其他类型的条目原样保留；可以取消"继承上级文件夹的权限"（条目会被复制）。SYSTEM 和 Administrators 始终保留完全控制。修改在后台逐个写入；页面会显示写入中和最后的结果。
- **本机组：** 新建、删除和修改成员；Windows 自带的组只显示。
- **审计：** 八种新操作（`share.create`、`share.update`、`share.delete`、`permission.request`、`permission.finish`、`group.create`、`group.delete`、`group.member`），记录修改前后的列表；只有管理员能看到。

### 不包括

- Windows 自己的共享、目录联接、磁盘根目录和 Windows 文件夹；共享或组改名；这些页面的 JSON API（见 ADR）。

### 升级

- 无需迁移：数据库没有变化。TimeVault 必须以管理员权限运行（NTFS 索引本来就需要）；否则页面会说明。
- 新建和移除共享与组、修改成员没有经过自动测试；请在 s3 上手动测试一次（[runbook.md](./runbook.md#windows-共享与权限)）。
- 更新**到** 1.5.3 这一步由现在运行的程序完成：更新期间请关闭打开着程序所在文件夹的窗口，失败时重启服务。

## 1.5.2

已经下载并检查过的更新可能一直装不上：2026-12-20，两台服务器中有一台没能装上 1.5.1。

### 修复

- **被占用的新程序现在也能装上。** 病毒扫描程序，或显示程序所在文件夹的窗口（通过共享打开的也算），可能占用 `timevault.new.exe`，而 Windows 不允许重命名被占用的文件。现在由检查过的程序的一份副本 `timevault.next` 取代正在运行的程序（[ADR 0014](./adr/0014-self-update-from-a-release-manifest.md)）。
- **安装失败后会在下次查看时再试，** 不重新下载，并且在日志和审计中只记录一次。1.5.1 及以前会放弃该发布，直到服务重启。
- **个人电脑上的客户端**使用同一段代码。有东西妨碍时，它会保留下载的文件并在 10 分钟后再试，而不是每次同步都重新下载。

### 升级

更新**到** 1.5.2 这一步仍由现在运行的程序完成。更新期间请关闭打开着程序所在文件夹的窗口；如果失败，重启服务后会再试。

## 1.5.1

在交给任何人使用之前，对 1.5.0 的检查发现了个人电脑客户端的一些错误，以及决定中尚未实现的部分（client-plan.md 第 3.9 节）。

### 修复

- **接管之后什么都恢复不了：** 那时文件夹都处于关闭状态，而已关闭文件夹的恢复会被取消。现在只有备份会被取消。
- **超过十分钟的恢复会被切断，** 单个文件耗时更长时也一样，而且不会从中断处继续。现在整体没有时间限制，下载中断后会接着进行。
- **丢失一次调用就会结束备份，** 笔记本睡眠两分钟就会失去任务，而且要等整个周期才会重试。现在调用会在约 20 分钟内重发，任务可以沉默 30 分钟，失败的计划备份会在 5 分钟后重试，然后是 15、30、60 分钟，依此类推。
- **被中断的备份已存的内容会在 6 小时内被删除，** 所以被中断的首次备份要从头开始。现在会保留一周；目录库从未登记过的内容也会被发现并清扫。
- **用电池时程序不启动，拔掉电源就结束，运行三天后也会结束，** 原因是任务计划程序的默认设置。
- **文件夹表单**在确认降低上限后保存的是旧上限，并且状态变化时会丢失已输入的内容。已不存在的文件夹现在可以关闭。
- **个人电脑页面**在电脑运行长时间备份时显示离线，而在每次维护之后，即使电脑关机也显示刚刚在线；维护还会让主机忘记电脑的恢复文件夹。
- **电脑的真实文件夹**会显示给被共享的管理员，却不显示给所有者。
- **仅在云端的文件（OneDrive）**只有在使用快照时才会被跳过，而客户端不创建快照：备份会把它们全部下载下来。

### 新增

- **共享电脑的文件夹：** 所有者在主机的"备份"页面上（**共享**）决定还有谁可以看到它，包括管理员；`PUT /api/v1/client-sources/{id}/access`。恢复会写到所有者的电脑上，所以在那里需要**备份**权限。
- **带签名的发布版本**（[ADR 0023](./adr/0023-signed-releases.md)）：电脑通过 http 也会自动更新，并且只接受更新的、带发布签名的程序。`scripts\release.ps1` 用发布密钥（`TIMEVAULT_RELEASE_KEY`）签名。
- 电脑恢复点的**校验**，以及**电脑自己共享文件夹（NAS）的清理**；以前被删除版本的内容会永远留在那里。
- 新文件夹默认每天备份一次、已删除文件保留 180 天，并使用服务器的排除项。没有写 `http://` 或 `https://` 的地址会两种都试。

### 升级

1. 在构建用电脑的 `.env` 中加入 `TIMEVAULT_RELEASE_KEY=<文件>`（runbook.md，**制作发布**），然后照常发布。1.2.1 及以后的服务器会接受该发布；除 1.3.0 和 1.4.0 的迁移之外没有新的迁移。
2. 个人电脑上 1.4.0 或 1.5.0 的程序需要手工替换一次。请在它的窗口中把**随 Windows 启动**关闭再打开，以重新创建计划任务。

## 1.5.0

个人电脑的实时浏览、搜索和立即生效的"立即备份"（client-plan.md 第 3.8 节）。

### 新增

- **电脑上的当前文件**显示在资源浏览器和 `GET /api/v1/files` 中，在电脑连接期间从它的磁盘读取，与它最新的恢复点对照标记，并列出此后被删除的内容。主机通过电脑保持打开的调用（`listen`、`answer`）询问电脑；未连接的电脑回答 `503` `client_offline`。
- **电脑的搜索**和服务器一样使用它自己的 NTFS 索引：默认开启，本人可以在窗口中关闭（**让服务器可以搜索我的文件夹**）；开启时，文件夹还会显示其子文件夹的大小。
- **按计划备份先问索引：** 索引看到上一次完整扫描以来没有变化的文件夹，电脑不会再扫描（每天至少完整扫描一次），和服务器使用 `scheduler_probe` 时一样。
- **立即备份：** 在页面上排队的备份或恢复会唤醒电脑，它会在一秒内开始，而不是在 15 秒之内。
- **组内的其他服务器**通过电脑的主机显示电脑上的当前文件和搜索，使用新的服务器间操作 `client-live` 和 `client-search`。

### 变更

- 客户端暂不创建快照（VSS）；窗口中的相应开关已去掉（2026-12-20 决定）。
- 版本号为 1.5.0，程序的文件属性中也是如此（资源文件已重新生成），文件说明现在是"TimeVault (server and client)"。

### 升级

1. 先更新主机和其他服务器（顺序无关；不认识新操作的服务器回答 `404`，页面会说明无法询问该电脑），再更新电脑：通过 https 访问主机的电脑会自动更新。
2. 要通过其他服务器实时浏览，两台服务器都需要自己的集群密钥（`TIMEVAULT_CLUSTER_KEY`），和实时浏览其他服务器的文件夹一样。
3. 电脑会为它的监控文件夹保存 NTFS 索引，除非所有者关闭它。电脑不创建快照（VSS）：1.4.0 的这个选项已去掉，备份和服务器上一样直接读取文件当前的状态。

## 1.4.0

人们的电脑可以用客户端备份到组内的服务器，客户端就是服务器自己的程序（[ADR 0021](./adr/0021-clients-on-peoples-computers.md)）；电脑上的大文件会分块存储（[ADR 0022](./adr/0022-large-files-are-stored-in-pieces.md)）。电脑的实时浏览、搜索和立即生效的"立即备份"将在 1.5.0 中提供。

### 新增

- **客户端。** `timevault-server.exe` 在没有命令、也没有任何服务器设置的情况下启动，或以 `timevault-server client` 启动时，就是个人电脑上的程序：通知区域中的一个图标和一个中英文窗口（需要 Microsoft Edge WebView2 Runtime）。它需要管理员权限（本机管理员组的成员会由 Windows 询问；其他人会看到一条消息），通过计划任务 `TimeVault\Client` 随 Windows 启动，用 Windows 账号或工号和密码登录，维护一个带有备份计划和上限的文件夹列表并备份它们，把页面上请求的恢复写入它的恢复文件夹，还可以接管同一个人旧电脑的备份。它的数据在 `%ProgramData%\TimeVault\Client`，登录凭据用 DPAPI 加密。
- **主机。** 在登记表中并设置了 `TIMEVAULT_CLIENT_ROOT` 的服务器保存客户端：为每台电脑保存一个 schema `tv_pc_<名称>`、一个仓库文件夹（或用电脑自己的共享文件夹存放内容）、它的任务、目录库、账号空间上限之内的内容，并每 6 小时维护一次（旧版本、已删除文件、清扫、空间）。协议位于 `/api/client/v1/` 之下（见 api.md）。
- **管理员的个人电脑页面**（`/clients`、`GET /api/v1/clients`）：列出电脑及其所有者、主机、状态、版本、空间和最后联系时间，绝不显示文件夹；可以使用客户端的账号逐个开通，各有空间上限（未设置时为 200 GiB），可在页面上或用 `POST` 和 `DELETE /api/v1/client-accounts` 修改和取消开通，以 `client.account` 记入审计。
- **页面上的电脑文件夹。** 所有者在"备份"、时光机、版本、任务和审计页面上以"完全控制"看到它们，并可在电脑的主机上立即备份、取消任务和把它们恢复到电脑上；管理员和其他没有授权的人看不到其中任何内容。组内的其他服务器只显示它们的历史。
- **电脑从主机更新。** 主机提供它自己的程序；通过 https 访问主机的电脑会自动采用主机的版本。通过 http 时，窗口会显示版本不同。
- **大文件分块**（`internal/chunk`）：电脑仓库中 8 MiB 及以上的文件存储为分块列表，所以新版本只存储改变了的部分。
- 登记表升级到第 3 版（迁移 `migrations/cluster/0003_clients.sql`，电脑的读取契约为 2）：成员的类型、电脑的所有者、主机和存放位置、已开通的账号以及电脑的登录凭据。

### 变更

- "备份"页面只对本服务器的文件夹提供校验。
- 版本号为 1.4.0。

### 升级

1. 替换服务器上的程序，或发布它供自动更新使用。服务器启动时会应用登记表的迁移；服务器自身 schema 的迁移没有变化。没有设置 `TIMEVAULT_CLIENT_ROOT` 的服务器的行为和以前一样。组内的服务器可以逐台更新。
2. 要备份人们的电脑：请先阅读 runbook.md 中的**个人电脑**。征得负责安全软件的人员同意，用 https 提供主机，在主机上设置 `TIMEVAULT_CLIENT_ROOT`，在个人电脑页面上开通账号，然后把程序交给人们。
3. 程序的资源（资源管理器中显示的版本）用 `go generate ./cmd/timevault-server` 重新生成，这需要从 Go 模块代理获取工具 `go-winres`；在此之前，程序自称 1.4.0，但文件属性仍显示 1.3.0。（已随 1.5.0 完成。）

## 1.3.0

已从监控文件夹中删除的文件，它的备份不再永久保留：每个文件夹设置保留多少天，每天一次的清理会删除到期的内容（[ADR 0020](./adr/0020-deleted-files-expire-after-a-number-of-days.md)）。

### 新增

- **已删除文件保留的天数**，每个监控文件夹一项设置（设置页；API 中为 `GET`、`POST` 和 `PATCH /api/v1/sources` 的 `keep_deleted_days`）：1 到 3650，0 表示永久保留。天数从发现该文件已不在的那个恢复点算起。到期之前，可以从时间机器恢复该文件；到期后，它的每个版本被永久删除，曾经显示它的恢复点变为**不完整**，没有任何东西再需要的内容会被释放。保留天数以内的恢复点绝不会被触及。
- 调度器**每天检查一次**，服务启动时也检查。有内容到期的文件夹会得到一个**版本清理**任务，由 `scheduler` 发起；其他文件夹没有任务。任务日志和审计记录 `retention.prune`（`keep_deleted_days`、`expired_files`、`expired_versions`、`expired_folders`）会说明清理了什么。
- 迁移 `0007_keep_deleted_days.sql` 增加 `sources.keep_deleted_days`，并把现有的文件夹设为 180 天。

### 变更

- 版本清理会执行文件夹的两个上限。调低上限之前的确认（`confirm_prune`）也涵盖天数，并说明将删除多少个已删除的文件和多少个版本。清理运行期间不能更改天数（`prune_running`）。
- **不完整**的说明写明了两种原因。
- 即使组内另一台服务器的 schema 还没有最新的设置，本服务器也能读取它的文件夹，所以各服务器仍可以逐台更新。
- 版本号为 1.3.0。

### 升级

1. 替换程序，或通过自动更新发布。迁移 `0007` 由 `timevault-server migrate` 应用，或在 `TIMEVAULT_AUTO_MIGRATE=true` 时于启动时应用。组内各服务器的更新顺序没有要求。
2. 从此每个现有的文件夹都会把已删除的文件保留 180 天。**在某次删除满 180 天之前，不会删除任何内容**；请在此之前到设置页逐个看一下文件夹，需要永久保留已删除文件的填 0，不需要保留那么久的填更少的天数。
3. 移动或改名的文件，在原来的位置算作已删除；被新的排除规则排除的文件也一样。
4. 可以在已迁移的数据库上重新启动 1.2.1：它不认识这项设置，不会按时间删除任何内容。

## 1.2.1

单点登录可以用只属于 TimeVault 的 key，直接向公司单点登录服务询问登录结果，而不再从共用的 Redis 读取。

### 新增

- **`.env` 中的 `TIMEVAULT_SSO_KEY`**：TimeVault 在单点登录服务中的 key（该服务需要 0.1.3 或更高版本）。有它时，服务器询问 `POST <sso_host>/sso/api/result`（`internal/ssoclient`）；没有时一切不变。启动日志会说明该服务是否接受这个 key，并且只显示是否设置了 key（`sso_key`）。
- 单点登录服务只交出一次的结果，会随该次登录保存在内存中，直到登录结束，所以账号暂时无法读取时仍不会用掉一次登录。

### 变更

- 无法询问登录结果时，日志行为 `single sign-on failed: the result of the sign-on service cannot be asked for`；以前写的是用户目录。
- 版本号为 1.2.1。

### 升级

1. 替换程序，或通过自动更新发布。没有迁移，也不需要修改任何设置。
2. 要使用 key：见 [runbook.md](./runbook.md#单点登录) 第 2 步。必须先更新单点登录服务。`check-config` 会拒绝不可能是 key 的值，但不会询问单点登录服务。

## 1.2.0

**其他服务器文件夹的实时部分**现在可以在组内任何一台服务器的页面中使用：文件浏览、搜索和版本内容的检查（[ADR 0019](./adr/0019-several-servers-one-database-one-schema-each.md)，三步中的第 2 步）。用户所在的服务器通过一个签名的服务器间 API，代表这个人向拥有该文件夹的服务器请求；拥有者按它自己的权限判断，并用它自己的磁盘、索引和仓库回答。另外：显示文件夹可以位于隐藏共享上（`\\server\Programs$\...`），`timevault.exe` 有了图标。

### 新增

- **服务器间 API** `POST /api/cluster/v1/{live,search,present}`（`internal/cluster/peer.go`、`internal/server/peer.go`）。调用由调用方的 Ed25519 密钥签名，签名覆盖方法、路径、请求体的 SHA-256、时间、一次性编号、调用方、目标服务器和所代表的人。拥有者用登记表中的公钥检查签名；与它的时钟相差超过 5 分钟、或者已经见过的调用会被拒绝；不报告本版本 API 的服务器会被拒绝；它自己在用户目录中查找这个人（未知或已停用的账号会被拒绝，绝不当作访客），并按这个人在该文件夹上的级别处理。它同时最多处理 4 个来自其他服务器的调用（第 5 个最多等待 2 秒，然后被告知拥有者繁忙）。它从不返回文件内容。通信不加密，与页面一样：其中包含名称、大小、时间和工号。
- **登记表第 2 版**（`migrations/cluster/0002_peer_api.sql`）：新增 `api_url`、`public_key` 和 `api` 三列，每台服务器与其他列一起报告它们。本版本的服务器启动时，如果它的账号可以修改登记表，就会应用这一版；否则由 `timevault-server cluster upgrade` 应用。在此之前，它读取和报告第 1 版的列；1.1.0 的服务器在升级后的登记表上也能继续工作。
- **`.env` 中的 `TIMEVAULT_CLUSTER_KEY`**：服务器的私钥（32 字节的种子，Base64）。**`timevault-server cluster keygen`** 会打印一个新的私钥；服务自己报告公钥。没有密钥的服务器既不调用也不响应，其他服务器的文件夹只显示历史。
- **站点设置 `cluster_url`**：其他服务器调用本服务器所用的地址，即它页面的地址，例如 `http://10.0.0.5/tv`。留空表示 `http://<server_host><base_path>`。它和页面一样经过反向代理（其下的路径 `…/api/cluster/v1/`）。
- **`timevault-server cluster upgrade`**，以及 `cluster list` 中的 **CALLED AT** 列。
- **其他服务器文件夹的文件浏览**（`/explorer?server=<名称>&source=<编号>`）：文件夹选择器与时间机器一样按服务器分组；实时列表及其标记、文件夹大小、已删除项目以及搜索都来自拥有者；*服务器 …* 标签说明文件夹在哪里。无法向拥有者请求时，页面会说明原因（离线、旧版本或没有密钥或地址、没有响应、繁忙、调用未被接受、本地管理员），并链接到历史。时间机器中的*现在*点也链接到这里。
- **`GET /api/v1/files` 和 `GET /api/v1/search` 接受 `server=<名称>`**，回答中带有 `"server"`；无法向拥有者请求时，回答 `503`，代码为 `peer_offline`、`peer_not_callable`、`peer_no_key`、`peer_unreachable`、`peer_busy` 或 `peer_refused`；本地管理员得到 `403 peer_local_admin`。
- **其他服务器版本的内容由那台服务器检查**：版本页和本服务器的文件夹一样，显示*可用*或*内容缺失*，`GET /api/v1/history/versions` 返回 `content_checked: true`。拥有者无法回答时，仍像以前一样显示*已记录*。
- **服务器页**为每台服务器提供*文件浏览*按钮；在线但无法调用的服务器带有*仅历史*标签。
- **显示文件夹可以位于隐藏共享。** 显示文件夹（以及 `restore_display_root`）可以位于名称以 `$` 结尾的共享上，例如 `\\server\Programs$\dash`，这样复制的地址能直接打开文件夹。`IPC$` 和只有 `$` 的共享仍然被拒绝。
- **`timevault.exe` 的图标和版本信息**：页面的标志，16 到 256 像素（`cmd/timevault-server/winres/`，用 go-winres 执行 `go generate ./cmd/timevault-server`，以 `rsrc_windows_amd64.syso` 链接进程序）。
- **测试。** `internal/cluster`（签名与校验：签名文本的每一部分、发给其他服务器或来自服务器自身的调用、时钟窗口、重复的调用、其他密钥、一次性编号记忆的上限；客户端对各种回答的处理；第 1 版登记表及其升级；服务器的实时状态）；`internal/server`（两台带各自 HTTP 服务器和密钥的完整服务器：实时列表、搜索、拥有者对所代表的人的权限判断、内容检查、离线、旧版本、没有响应、未签名的调用、拥有者不信任的调用）；`internal/config`（密钥和 `cluster_url`）；`internal/pathutil`、`internal/backup` 和 `internal/service`（隐藏共享）。

### 变更

- **其他服务器文件夹的实时视图、搜索和内容检查不再以 `501 other_server` 拒绝**；各种操作仍然拒绝（立即备份、校验、取消、恢复、文件夹设置：第 3 步）。
- **本地管理员绝不会被转发**到其他服务器（ADR 0019）：它看到的是它们文件夹的历史，文件浏览上有一条说明。
- 版本号为 1.2.0。

### 升级说明

1. **不在组内的服务器无需任何操作**：没有新设置，除了隐藏共享上的显示文件夹和图标之外，对它没有任何变化。
2. **在组内时，请更新所有服务器。** 1.1.0 的服务器在运行 1.2.0 之前显示为*仅历史*，期间历史在两个方向上都能正常查看。
3. **在组内的每台服务器上：** 运行 `timevault-server cluster keygen`，把它打印的那一行放进 `.env`；把站点设置 `cluster_url` 设为其他服务器能访问到的本服务器页面地址（它们没有 DNS 时用 IP 地址），例如 `timevault-server settings set cluster_url http://10.0.0.5/tv`；重启服务。之后 `timevault-server cluster list` 会在 CALLED AT 下显示这个地址。
4. **反向代理**必须像页面一样把 `POST <base_path>/api/cluster/v1/*` 转给服务（为整个前缀配置的 `location` 就可以）。服务器之间的调用直接从一台服务器发到另一台的地址，绝不经过环境中的代理。
5. **各服务器的时钟相差必须在 5 分钟以内**（NTP）：超出这个窗口的调用会被拒绝。
6. **每台服务器使用各自的数据库账号时，** 由拥有登记表的账号应用第 2 版（`timevault-server cluster upgrade`），运行手册中登记表的 `GRANT UPDATE` 现在也要列出 `api_url, public_key, api` 三列。
7. **发布：** `cmd\timevault-server\main.go` 和 `cmd\timevault-server\winres\winres.json` 中的版本已是 1.2.0，所以运行 `.\scripts\release.ps1`，先复制 `timevault.exe`，再复制 `timevault.json` 到发布文件夹。

### 已知限制

- **对其他服务器文件夹的操作**（立即备份、校验、取消、恢复及其预览、文件夹的设置和权限）仍然要在拥有该文件夹的服务器上进行（第 3 步）。
- **搜索是对一个文件夹的搜索**，与在本服务器上一样；一次搜索所有服务器的所有文件夹（ADR 0019 中的计划）没有实现。
- **服务器之间的通信有签名，但不加密。** 其中包含文件的名称、大小、时间和工号，从不包含文件内容；TimeVault 的页面本身也没有 TLS。
- **所有服务器共用一个数据库账号时，** 任何一台服务器都能修改登记表，包括其他服务器的公钥；这是共用账号的代价（见运行手册）。
- **未验证：** 两台位于不同计算机、经过各自真实 nginx 的服务器；拥有者以公司的 Redis 用户目录查找所代表的人；以带管理员权限的计划任务运行服务。测试使用同一进程中的两台完整服务器和一个模拟的用户目录，真实程序在一台计算机上对一个临时数据库运行了两个实例。

## 1.1.0

几台运行 TimeVault 的服务器现在可以**共用同一个数据库，各用一个 schema**，并互相显示对方的历史（[ADR 0019](./adr/0019-several-servers-one-database-one-schema-each.md)，三步中的第 1 步）。这个版本是只读的部分：人们在一台服务器的页面里，就能查看其他服务器上文件夹的时间机器、文件版本、备份页、任务和审计日志。它们的实时视图、搜索和所有操作（备份、校验、取消、恢复、文件夹设置）仍然在拥有该文件夹的服务器上进行，要到后续版本才会出现在其他服务器的页面里。没有加入组的服务器，运行方式与以前完全一样，服务器自己的 schema 也没有变化（没有新增服务器的迁移）。

### 新增

- **服务器登记表。** schema `timevault_cluster` 及其中的表 `servers`（`migrations/cluster/0001_registry.sql`，由 `timevault-server cluster register` 应用，与服务器自己的迁移分开）。每台服务器一行：`name`（简短、小写）、`schema`、最近一次报告的程序的 `version` 和它所用的读取 `contract`、仓库 id、仓库文件夹和恢复文件夹以及恢复文件夹的网络路径（它们用来在其他服务器显示的文本中隐藏真实文件夹，并且只有管理员能看到）、登记时间和登记人，以及 `last_seen`（按数据库的时钟）。
- **`timevault-server cluster register <名称>`、`list` 和 `remove <名称>`。** `register` 把 `TIMEVAULT_DATABASE_URL` 所指的服务器（它的 schema 是该 URL 的搜索路径中的第一个）登记到登记表里，登记表不存在时会先建立；如果这个 schema 里还没有 TimeVault 的目录库，就拒绝。`list` 显示各服务器、它们的状态以及最近一次有它们消息的时间。
- **登记表里的服务器在启动时加入组。** 它每 30 秒报告一次（它的版本、它所用的读取契约和它的文件夹；时间是数据库的时钟），它的页面会显示其他服务器的历史。不在登记表里的服务器，或者没有登记表的数据库，独自运行，也不会去查询任何东西；读不了登记表时会写进日志，服务器独自运行。
- **服务器页**（`GET /servers`，有组时出现在页眉中）和 **`GET /api/v1/servers`**：组内的每台服务器；它是在线、离线（2 分钟没有报告）、尚未报告还是不兼容（读取契约不同）；它的版本；访问者有权浏览它的多少个文件夹；其中最新的恢复点；以及最近一次有它消息的时间。管理员还能看到它的 schema 和读取契约（API 中还有它的仓库文件夹和恢复文件夹）。
- **页面和 API 中其他服务器文件夹的历史。** **时间机器**的文件夹选择器按服务器分组，列出每台服务器的文件夹。其他服务器的文件夹用它所在的服务器加上它在那里的编号来指定（`server` 和 `source`，或 `source=<服务器>:<编号>`；只有编号，就是本服务器的文件夹）。**版本**页、**备份**页（每个文件夹一张卡片、它的恢复点、任务）、**任务**页和**审计**页都接受 `server` 参数，备份页和审计页有在各服务器之间切换的标签。在 API 里，`GET /api/v1/sources`、`/recovery-points`、`/history/tree`、`/history/versions`、`/jobs/{id}` 和 `/audit` 接受 `server`，应答会说明它是关于哪台服务器的。访问者能看到另一台服务器的什么，由那台服务器文件夹的授权（保存在它的 schema 中）和访问者在用户目录中的账号决定：不能浏览的文件夹是"未找到"，与它自己的服务器上一样。历史是在数据库里从那台服务器的 schema 读取的，所以它离线时也看得到。
- **其他服务器的文本会隐藏它的真实文件夹。** 错误文本、任务日志、审计详情和文件未被采集的原因，用显示文件夹代替真实文件夹，依据的是那台服务器报告的文件夹。用户目录中的管理员能看到真实文件夹；本服务器的本地管理员看不到（它在那台服务器上是不被认识的）。
- **版本是"已记录"，不是"已检查"。** 在其他服务器文件夹的版本页上，内容显示为**已记录**（目录库所说的），而不是"可用"或"内容缺失"，`GET /api/v1/history/versions` 会说 `content_checked: false`：仓库在另一台服务器的磁盘上，不会从这里去检查。
- **`timevault-server move-schema --to <schema> [--from <schema>] [--apply]`。** 把一台服务器的表（迁移所建立的 12 张表及其索引、自增序列、约束和审计触发器，以及审计日志的那个函数）在一个事务里用 `ALTER TABLE ... SET SCHEMA` 搬进数据库的另一个 schema。无论表有多大，只要几毫秒；同一个命令把两个名字对调，就能搬回去；不带 `--apply` 时只说明它会做什么。有服务持有被搬出 schema 的锁时、被搬出的 schema 里没有完整的目录库时、目标里已经有 TimeVault 的表时、账号不拥有这些表或不能建立 schema 时、以及这些表的拥有者在搬动后无法使用目标 schema 时（外键会失败），它都会拒绝；提示信息会说明数据库管理员要执行什么。如果这台服务器在登记表里，登记表会改为记录新的 schema。有一个测试保证它要搬的清单和迁移所建立的对象一致。
- **测试。** `internal/db`（搬动：预览、搬过去再搬回来、每一种拒绝、角色的权限、对象清单与迁移的对照、只读连接池及其语句超时）、`internal/cluster`（登记表、报告、离线、尚未报告、另一个读取契约、其他服务器的读取器、对它们文件夹的隐藏，以及**运维手册里的授权足够**支持页面的每一次读取，并且不多给任何权限）、`cmd/timevault-server`（命令）和 `internal/server`（一个组的页面和 API、在另一台服务器上的权限、被拒绝的操作、各种状态，以及独自运行的服务器）。

### 变更

- **目录库、任务和审计日志的读取成为一个 `service.Reader`**，由 `Service` 内嵌；一台服务器用只读连接池上的 Reader 读取另一台服务器的 schema。`internal/db` 的连接池可以是只读的（`default_transaction_read_only`），并且可以设置语句超时。
- **凡是会修改东西的操作，以及实时视图和搜索，都会拒绝指明另一台服务器的请求：** API 返回 `501`，代码为 `other_server`（"在这个版本里，这对其他服务器的文件夹不可用"），页面显示错误页。这台服务器在登记表里的名字就是这台服务器。所以另一台服务器上文件夹的编号，绝不会被当成本服务器上编号相同的文件夹。
- **在其他服务器文件夹的页面上：** 时间轴上的"现在"点不是链接（这里没有它们的实时视图），不提供恢复按钮，并有说明提示恢复要在拥有该文件夹的服务器上进行；文件浏览页会说明它们的历史在哪里；另一台服务器任务的页面不提供"取消"按钮。
- **另一台服务器的审计日志**不显示对它的站点设置所做的事，那只有那台服务器的本地管理员才能看到。
- 版本号是 1.1.0。

### 升级说明

1. **没有登记的服务器什么都不需要。** 没有新的设置，没有它的 schema 的迁移，也不会向数据库多问任何东西。像任何其他版本一样更新它即可。
2. **要组成一个组，**请按[几台服务器共用一个数据库](./runbook.md#几台服务器共用一个数据库)操作：每台服务器一个 schema，其他服务器的 URL 里加 `search_path`，在每台服务器上运行 `timevault-server cluster register <名称>`，然后重启。
3. **同一个组的所有服务器要一起更新。** 一台服务器会报告它所用的读取契约（这个版本是 1）；报告了另一个契约的服务器会显示为"版本不兼容"，它的历史不会被读取，直到其他服务器也更新到同一个版本。
4. **权限。** 所有服务器用同一个数据库账号，组也能工作，但这样任何一台服务器都能修改其他服务器的表。运维手册给出了每台服务器各用一个账号时的授权：可写自己的 schema，可读其他服务器的九张表（这些授权由一个测试检查），并可以在登记表里报告。
5. **发布：** `cmd\timevault-server\main.go` 中的版本已经是 1.1.0，运行 `.\scripts\release.ps1`，把 `timevault.exe`，然后是 `timevault.json`，复制到发布文件夹。

### 已知限制

- **只有读取。** 在这个版本里，其他服务器的实时视图、搜索，以及对它们文件夹的所有操作（立即备份、校验、取消、恢复、文件夹设置），都不能从本服务器进行；它们在 [ADR 0019](./adr/0019-several-servers-one-database-one-schema-each.md) 的第 2、3 步中提供。跨服务器的文件夹对比也还没有。
- **登记表没有按行保护。** 用运维手册里的授权时，一台服务器可以修改登记表中每一行的报告列，而不只是它自己的那一行（没有行级安全，PostgreSQL 做不到别的）。这个版本里，登记表里没有任何密钥或机密；第 2 步中服务器间 API 的密钥，需要更谨慎的处理。
- **其他服务器版本的内容不会从这里检查：** 页面显示"已记录"。
- **列出其他服务器文件夹的页面，**会对每台服务器的 schema 为每个文件夹做几次查询（每台服务器最多 3 个连接的只读连接池，每条语句 15 秒）。每台服务器几十个文件夹没有问题，几千个的情况没有测量过。
- **未验证：** 分别在不同电脑上、用不同数据库账号、连接公司 PostgreSQL 和 Redis 的、多于两台服务器的组。测试用的是同一个测试数据库里的两个 schema、一个模拟的用户目录，以及为测试建立的角色所用的运维手册里的授权。

## 1.0.1

TimeVault 的构建和运行方式有两处改变，而人们使用的页面里没有任何新东西：TimeVault 自己建立 **NTFS 索引**，而不再去问 Everything（[ADR 0018](./adr/0018-native-ntfs-index-replaces-everything.md)）；运行设置从 `.env` 移入**数据库**，只有本地管理员能在**站点设置**页上编辑它们（[ADR 0017](./adr/0017-site-settings-in-the-database.md)）。除此之外，[mvp-status.md](./mvp-status.md) 中的限制依然有效（备份读取在线磁盘、没有 VSS、自身没有 TLS）。**这不是可以直接替换的升级：** 原来在 `.env` 里的设置不会被带过来，而且要使用搜索，服务必须以管理员权限运行。更新服务器之前，请先阅读升级说明。迁移 `0006_site_settings` 会创建一张表。

### 新增

- **NTFS 索引。** `internal/ntfsindex` 为每个有监控文件夹的盘符，由 NTFS 卷的文件记录（文件夹用 `FSCTL_ENUM_USN_DATA`，名称、大小和时间用 `FSCTL_QUERY_FILE_LAYOUT`；只对监控文件夹之内的内容解码名称）建立其下文件和文件夹的内存树，并通过变更日志（`FSCTL_READ_USN_JOURNAL`，每 10 秒读取一次，并且在回答问题之前、如果过去 2 秒内没有读过，也会先读）保持它最新。它回答某个文件夹之下的搜索（名称包含每一个词，不区分大小写；先文件夹、再按名称；每页最多 200 条）、文件夹中直接包含的各个文件夹及其下所有内容的大小，以及供调度器使用的探测（某个文件夹之下有多少条目，以及其下自某个时间以来是否有变化；早于索引开始监视的时间也算作有变化）。`search.NTFS` 让它成为服务的 `Provider`、`FolderLister` 和 `ChangeProber`。日志被替换或被覆盖、有文件夹从外部被移入监控文件夹，以及某个卷上的监控文件夹发生变化，都会让该卷重新建立（第二种最多每分钟一次）；无法建立索引的卷会在 30 秒后重试。在开发电脑上测得：200 万个条目 13 秒建好，每个条目约 230 字节内存，在一棵有 175 万个条目的树之下搜索约 0.13 秒。见[搜索索引](./runbook.md#搜索索引)。
- **站点设置。** 一个页面 `/settings/site`（**设置 → 站点设置**）、接口 `GET` 和 `PATCH /api/v1/site-settings` 以及 `POST /api/v1/site-settings/restart`，以及命令 `timevault-server settings list|get|set|reset`。分七组（地址与显示、登录、性能、调度器、搜索索引、自动更新、日志）共 26 个设置保存在表 `site_settings` 中，只有本地管理员可以读取和修改：其他已登录的人会被告知没有这个页面（`404`），并且这次尝试会被审计。与默认值相同的值不会被保存。保存之前，各个值会连同它们所依赖的 `.env` 设置一起检查。已保存的设置在重启之后使用：页面会说明哪些设置还没有生效，并提供**立即重启**（自动更新所用的那个重启；有任务在运行时会拒绝）。修改作为 `site.update`、重启作为 `site.restart` 记入审计，只有设置的名称，绝不包含它们的值，并且只有本地管理员能看到这些事件。见[站点设置](./runbook.md#站点设置)。
- **说明搜索为什么不可用。** 状态页和 `GET /api/v1/health` 会说明原因：服务没有管理员权限、某个卷的索引正在建立、某个卷没有变更日志（并给出创建它的命令）、某个卷不是 NTFS，或日志中点名的其他失败。`search_index` 可以关闭索引。
- **迁移 `0006_site_settings`：** 表 `site_settings`（`key`、`value`、`updated_at`、`updated_by`）。
- **测试。** `internal/ntfsindex` 用卷的模型测试（建立、搜索、大小、探测，以及日志：创建、写入、重命名、移动、删除、被应用两次的日志、丢失的日志、被移入的文件夹），并且在 Windows 上从已提升权限的 shell 中对真实的卷测试（`TestWindowsVolumeMatchesAWalkAndFollowsTheJournal`）；`internal/search` 测试提供者；`internal/config`、`internal/sitesettings`、`internal/auth` 和 `internal/server` 测试站点设置（注册表、忽略环境变量的查找、各项检查、谁能打开页面、保存、API、重启、翻译）；`cmd/timevault-server` 测试命令行。

### 变更

- **搜索和文件夹大小来自索引，而不是 Everything。** 搜索是纯文本（没有操作符；`*` 和 `?` 用作词的分隔符），结果先列文件夹、再按名称排序，每一页的顺序都一样。文件夹的大小是其下所有文件长度之和。文件夹大小仍和以前一样缓存 10 秒。
- **调度器的变更探测询问索引。** `scheduler_probe`（原来是 `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE`）默认关闭。索引自上次扫描前 5 分钟以来没有一直在监视该卷时，文件夹同样会被扫描，所以启动或重新建立之后，每个文件夹要多扫描一次才会恢复跳过（间隔短于 5 分钟时更多）。
- **`.env` 只放服务在连上数据库之前就需要的内容，以及机密：** 数据库 URL、`TIMEVAULT_AUTO_MIGRATE`、监听地址、备份和恢复文件夹、`TIMEVAULT_AUTH_DISABLED`、本地管理员、会话密钥，以及用户目录的 Redis。其余每个设置都是站点设置（见下表）。仍写在 `.env` 或环境变量里的站点设置会被忽略，启动日志会点名它们。`configs/timevault.example.env` 和开发脚本随之更新（`dev-run.ps1` 会说明索引需要已提升权限的 shell）。
- **服务分两步启动：** 引导设置、一个小的数据库连接池、迁移、站点设置、把所有内容放在一起校验，然后才是真正的连接池。已保存的设置放在一起无效时，服务会停止并给出点名问题的消息。
- **设置页**原来显示整个运行配置，现在显示版本（对本地管理员还有一个指向站点设置页的链接）；配置移到了站点设置页。`GET /api/v1/settings` 给每个人 `version`、`server_host`、`restore_display_root` 和 `update`，其余的只给本地管理员（`search` 现在是 `search_index`）。
- **`check-config` 只检查引导设置，** 这样服务在替换自己之前运行的那项检查就不依赖数据库。
- **服务以管理员权限运行**，以便使用索引。没有这个权限时它仍能运行：搜索不可用，文件夹大小显示"-"，调度器照旧扫描。
- **状态页不再把 USN 列为已禁用**（现在使用变更日志了）；VSS 仍被列为已禁用。
- 版本号为 1.0.1（每个页面的页脚、设置页、`GET /api/v1/settings`、`timevault-server version`）。`golang.org/x/sys` 成为 `go.mod` 的直接依赖（原来是间接依赖）。

### 移除

- Everything 适配器、它的设置 `TIMEVAULT_EVERYTHING_URL`、`TIMEVAULT_EVERYTHING_USERNAME`、`TIMEVAULT_EVERYTHING_PASSWORD` 和 `TIMEVAULT_EVERYTHING_TIMEOUT`、设置 `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE`、`scripts\dev-everything.ps1`、脚本和在线测试所用的设置 `TIMEVAULT_EVERYTHING_EXE` 和 `TIMEVAULT_TEST_EVERYTHING_*`，以及针对 Everything 的在线测试。Everything 的任何东西都不再被使用，也不再需要。

### 升级说明

1. **更新之前，请先把 `.env` 里的站点设置记下来。** 新程序从第一次启动起就会忽略它们，并且不会复制任何东西。旧名称和新的键如下：

   | 1.0.0 的 `.env` | 1.0.1 的站点设置 |
   |---|---|
   | `TIMEVAULT_SERVER_HOST`、`TIMEVAULT_RESTORE_DISPLAY_ROOT`、`TIMEVAULT_AVATAR_URL`、`TIMEVAULT_BASE_PATH`、`TIMEVAULT_TRUSTED_PROXIES` | `server_host`、`restore_display_root`、`avatar_url`、`base_path`、`trusted_proxies` |
   | `TIMEVAULT_SESSION_TTL`、`TIMEVAULT_COOKIE_SECURE`、`TIMEVAULT_SSO_HOST`、`TIMEVAULT_SSO_REQUIRE_SAME_IP` | `session_ttl`、`cookie_secure`、`sso_host`、`sso_require_same_ip` |
   | `TIMEVAULT_JOB_WORKERS`、`TIMEVAULT_HASH_WORKERS`、`TIMEVAULT_PROCESS_PRIORITY` | `job_workers`、`hash_workers`、`process_priority` |
   | `TIMEVAULT_SCHEDULER_PARALLEL`、`_GAP`、`_REST`、`_FULL_SCAN_EVERY` | `scheduler_parallel`、`scheduler_gap`、`scheduler_rest`、`scheduler_full_scan_every` |
   | `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE` | `scheduler_probe`（需要索引；见第 4 条） |
   | `TIMEVAULT_EVERYTHING_URL`、`_USERNAME`、`_PASSWORD`、`_TIMEOUT` | 已删除；新的 `search_index` 为 `auto` 或 `off` |
   | `TIMEVAULT_UPDATE_URL`、`TIMEVAULT_UPDATE_INTERVAL`、`TIMEVAULT_UPDATE_RESTART` | `update_url`、`update_interval`、`update_restart` |
   | `TIMEVAULT_LOG_LEVEL`、`TIMEVAULT_LOG_FORMAT` | `log_level`、`log_format` |
   | `TIMEVAULT_WEB_LOG`、`TIMEVAULT_WEB_LOG_KEY`、`TIMEVAULT_WEB_LOG_HOST` | `web_log`、`web_log_key`、`web_log_host` |

   这些仍留在 `.env` 中：`TIMEVAULT_DATABASE_URL`、`TIMEVAULT_AUTO_MIGRATE`、`TIMEVAULT_LISTEN_ADDR`、`TIMEVAULT_ALLOW_NON_LOOPBACK`、`TIMEVAULT_REPOSITORY_PATH`、`TIMEVAULT_RESTORE_ROOT`、`TIMEVAULT_AUTH_DISABLED`、`TIMEVAULT_ADMIN_USER`、`TIMEVAULT_ADMIN_PASSWORD_HASH`、`TIMEVAULT_SESSION_KEY`、`TIMEVAULT_REDIS_URL`、`TIMEVAULT_REDIS_KEY_PREFIX`、`TIMEVAULT_REDIS_TIMEOUT`。
2. **更新之后，请填写这些值：** 以本地管理员身份（`TIMEVAULT_ADMIN_USER`，密码的哈希在 `TIMEVAULT_ADMIN_PASSWORD_HASH` 中；没有本地管理员的服务器只能用 `timevault-server settings` 修改）在**设置 → 站点设置**中填写，然后点击**立即重启**或重启服务。请删除 `.env` 中的旧行：启动日志会点名仍在那里的每一行。
3. **有两个设置马上就有影响。** 会自己更新的服务器会丢失 `update_url`，所以**带来 1.0.1 的这次更新，就是它在重新填写 `update_url` 之前自己安装的最后一次更新**（`update_interval` 和 `update_restart` 也会回到默认值，即 10 分钟和 `supervise`）。放在反向代理之后某个路径下提供服务的站点（`base_path`，例如 `/tv`），在重新填写 `base_path` 之前链接是坏的；请用服务器自己的地址（`http://127.0.0.1:8660/settings/site`，不需要前缀）打开站点设置页，或运行 `timevault-server settings set base_path /tv` 然后重启。`trusted_proxies`、`sso_host` 和 `cookie_secure` 也会以同样的方式丢失。
4. **要使用搜索、文件夹大小和跳过未变化文件夹的扫描，请让服务以管理员权限运行：** 从已提升权限的 PowerShell 启动，或者（没有试过）作为以最高权限运行的计划任务，或以 SYSTEM 账号运行。没有这个权限时，状态页会说"服务没有管理员权限，无法读取卷来建立索引。"，搜索不可用，文件夹大小显示"-"，每个到期的文件夹都照旧扫描。监控文件夹必须位于本地 NTFS 盘符上；位于共享上的文件夹不会被建立索引。`scheduler_probe` 默认关闭：索引运行之后请把它打开（并重启）。请阅读 [security.md](./security.md)：整个服务，包括它的 Web 服务器，都在提升权限下运行。
5. **迁移 `0006`** 在 `TIMEVAULT_AUTO_MIGRATE=true` 时于启动时应用（会自己更新的服务有它），或用 `timevault-server migrate` 应用。它只增加一张表。在已迁移的数据库上回到 1.0.0 应该可行（旧程序只查找它认识的迁移，会忽略这张表；没有试过），但那时它的 `.env` 必须重新写上这些设置：请保留一份旧的 `.env`。
6. **不再需要 Everything。** 如果没有别的东西在用它，请停止并卸载 Everything 实例。
7. **发布：** `cmd\timevault-server\main.go` 中的版本已经是 1.0.1，所以运行 `.\scripts\release.ps1`，把 `timevault.exe`，再把 `timevault.json`，复制到发布文件夹（会自己更新的服务器会发现它；它们会丢失什么，见第 3 条）。

## 1.0.0

第一个正式版本。它仍然是 [mvp-status.md](./mvp-status.md) 所描述的垂直切片，它的限制依然有效（读取在线磁盘、没有 VSS 或 NTFS USN journal、自身没有 TLS）。有三项新内容：控制台日志会写出每个请求的用户和地址；服务会把 **Web 日志**写入公司其他应用共用的 Redis 列表，这是 TimeVault 第一次写 Redis（[ADR 0016](./adr/0016-web-log-in-the-shared-redis-list.md)）；除登录页之外，每个页面都有**文档**按钮（用户手册）和**页面导览**按钮（逐步介绍本页）。不需要迁移，也没有必填的设置。还没有人发布 1.0.0：`.\scripts\release.ps1` 负责构建发布，是否把它发布到服务器读取的文件夹由管理员决定。

### 新增

- **Redis 中的 Web 日志。** 设置了 `TIMEVAULT_REDIS_URL` 时，服务会把行追加到该 Redis（同一个数据库）的列表 `web_log` 中，也就是公司其他应用写它们的 Web 日志的那个列表。一行是 `ip | YYYY-MM-DD HH:MM:SS.ffffff | message | status | level | host`，例如 `10.0.0.5 | 2026-11-18 14:05:12.250431 | TimeVault: /explorer user=E123456 0.112(s) | 200 | info | sgmeslt595`，列表中的一个元素是 `zlib.compress(pickle.dumps(line, protocol=4))`，按 Python 写出的方式写出，所以能读其他应用那些行的东西也能读这些行。TimeVault 从不增加字段：账号以 `user=<工号>` 写在 message 中（没有登录的访问者是 `guest`）。地址是浏览器的地址（服务自己做的事用 `127.0.0.1`），时间是服务器的本地时间，最后一个字段是 `TIMEVAULT_WEB_LOG_HOST`，默认是小写的计算机名。写入的内容：
  - **有人打开的页面：** `TimeVault: <route> user=<工号或 guest> <seconds>(s)`：匹配到的路由（`/explorer`、`/jobs/12`；绝不是输入时的地址：没有查询串、没有路径、没有搜索文本，没有匹配任何路由的地址写作 `(not found)`）、用户，以及构建这个页面花了多久。`info`，`4xx` 时是 `warning`。不写入：静态文件、`/healthz`、API 调用、重定向，以及页面脚本在页面所显示的任务运行期间或结束时自己发起的重新加载（请求头 `X-TV-Auto: 1`）。
  - **在服务器上失败的请求**（任何 `5xx`，包括 API 的，以及 panic）：`TimeVault: error <route> user=<工号> ref=<参考编号>`，`error`。`ref` 是错误页面显示的参考编号，控制台日志把它记作 `id=`，并连同错误文本一起保存；错误文本本身绝不写入 Redis。
  - **每一个审计事件**，在它被存入数据库之后：人们做的事，以及调度器和更新器做的事。例如 `TimeVault: backup.request source=3 user=E123456`、`TimeVault: backup.finish source=3 point=17 user=scheduler 12.400(s)` 和 `TimeVault: access.denied method=POST route=/settings/sources user=E1001`。`ok` 是 `info`（状态码 200），`denied` 是 `warning`（403），`failed` 是 `error`（500）。登录失败时输入的名称（它可能是密码）绝不复制（`user=-`）。
  - **调度器和服务：** `TimeVault: scheduler.queued source=<id> user=scheduler`、`TimeVault: scheduler.error [source=<id>] user=scheduler`（一条警告，每个文件夹每分钟最多一次，与控制台中的警告一样）、一切构建完成后的 `TimeVault: started version=1.0.0`，以及服务停止时的 `TimeVault: stopped`。
  - **只在 `TIMEVAULT_LOG_LEVEL=debug` 时：** API 调用（任务的轮询）和自动重新加载的页面行，以及 `scheduler.skipped`（搜索引擎看到没有变化）。其他日志级别不会改变 Web 日志的任何内容。
- **Web 日志是尽力而为的，并且从不妨碍服务。** `Write` 只把一行放进容量为 1,024 的队列，一个 worker 用一次 `RPUSH` 发送最多 100 行。大量涌入的行在入口处被截断（页面行：平均每秒 10 行，突发 100 行；事件行：每秒 20 行，突发 200 行），队列满了就丢弃这一行，`RPUSH` 失败之后，worker 会先暂停访问 Redis 30 秒，然后更久，最长 5 分钟，期间到来的行都被丢弃；它会用一条警告说明这一点，其中 URL 的密码被遮盖。关闭时先发送队列，最多等待 3 秒。TimeVault 从不裁剪列表，也不让它过期：它是共用的，由其他应用管理。访问者输入的任何内容、路径、文件或文件夹的名称和错误文本都不会写入：只有路由、数字、工号和地址。详情见 [Web 日志](./runbook.md#web-日志)。
- **三个设置：** `TIMEVAULT_WEB_LOG`（默认的 `auto` 恰好在设置了 `TIMEVAULT_REDIS_URL` 时开启；`on` 需要它；`off`）、`TIMEVAULT_WEB_LOG_KEY`（默认 `web_log`；不能以账号或单点登录结果的键的写法开头）和 `TIMEVAULT_WEB_LOG_HOST`。启动日志中有 `web_log`、`web_log_key` 和 `web_log_host`，Web 日志开启时还有第二行 `web log is on`，其中是列表、主机名，以及显示为 `host:port/db` 的 Redis，绝不显示密码。设置页的**服务**卡片中有一行 **Web 日志**，`GET /api/v1/settings` 中有 `web_log`（`enabled`、`key`、`host`）。
- **两个圆形按钮：文档和页面导览。** 在右下角的箭头旁边（箭头仍然只在较长的页面上出现），除登录页之外的每个页面都有两个始终存在的按钮。**文档**（书本图标）在新标签页中打开用户手册。**页面导览**（指南针图标）开始逐步介绍你当前所在的页面：它让页面变暗，一次点亮一个部分，并显示一个气泡，其中有标题、文字、"第 n 步，共 N 步"、**上一步**、**下一步**或**完成**，以及一个关闭按钮。页面自己的部分排在最前面，然后是页眉（导航、主题、语言、账号或登录）和圆形按钮。左右方向键用于前进和后退，**Esc** 关闭导览，**Enter** 按下获得焦点的按钮；点击变暗的页面没有任何作用，也不会替访问者点击或更改任何东西。在窄屏幕（640 像素或更窄）上，气泡停靠在底部（针对圆形按钮时在顶部）。显示另一个页面或使用后退按钮时，导览结束；同一个页面自己刷新时（任务页在任务运行期间会这样），导览继续。没有显示出来的部分没有对应的步骤。它是 `web/assets/js/tour.js`（没有第三方库，没有内联脚本或样式）；文字有英文和中文两种（`internal/server/i18n_tour.go`）。
- **`GET /help`，用户手册。** 应用自己的一个页面，对所有人开放，有英文和中文两种（取决于 EN / 中文 切换）：说明 TimeVault 是做什么的，以及每个页面怎么用。它是 `web/templates/help.html`。

### 变更

- **控制台日志的 `request` 行有了地址和用户：** `ip=<浏览器的地址> user=<工号，或 guest> method=… path=… status=… ms=…`。地址是连接的地址，或者是 `TIMEVAULT_TRUSTED_PROXIES` 中的代理所报告的浏览器地址。用户只从会话 Cookie 读取，不询问用户目录；没有登录的访问者是 `guest`，让某人登录的那个请求（`POST /login`、`POST /auth/sso/poll`）会按登录成功的账号记录。静态文件和 `/healthz` 仍然不记录。
- **`request failed` 和 `panic while handling a request` 这两种行**带有同样的 `ip`、`user`、`method` 和 `path`，以及 `id`，即错误页面显示的参考编号。发生 panic 的请求现在也会有它正常的 `request` 行，其中 `status=500`（恢复处理器现在位于请求日志之内）。
- **`job finished` 和 `job finished with an error` 这两种行**带有 `by=<谁请求了这个任务>`（自动备份是 `scheduler`）。
- **`TIMEVAULT_BASE_PATH` 不能以 `/help` 开头：** 它现在是应用自己的页面，服务遇到这样的前缀会拒绝启动。
- 版本号为 1.0.0（每个页面的页脚、设置页、`GET /api/v1/settings`、`timevault-server version`）；`go build` 的命令不变。
- **代码方面：** `redisuser.Connect` 和 `redisuser.Conn` 把一个设置相同的 Redis 客户端交给 Web 日志的写入方（`internal/weblog`）；`internal/redisuser` 本身仍然只读。`audit.Logger.SetMirror` 把每个事件在被存储之后交给 Web 日志。`service.Config.WebLog` 和 `server.Options.WebLog` 接受一个 `weblog.Sink`。`Page.Tour` 把导览的各个步骤写进模板。

### 升级说明

1. **不需要做任何事：** 没有迁移，没有新增的必填设置，服务的运行方式和以前一样。
2. **服务现在会写 Redis。** 设置了 `TIMEVAULT_REDIS_URL` 时，Web 日志**默认开启**：从 0.1.x 升级的服务会开始向该 Redis 中的列表 `web_log` 追加内容，自己更新的服务也一样。要关闭它，请在 `.env` 中写入 `TIMEVAULT_WEB_LOG=off`（较旧的版本会忽略它不认识的设置，所以可以在发布之前先加上）；`TIMEVAULT_WEB_LOG_KEY` 和 `TIMEVAULT_WEB_LOG_HOST` 用来更改列表和行中的主机名。`TIMEVAULT_REDIS_URL` 中的 Redis 账号必须被允许对该列表执行 `RPUSH`；不被允许时，服务会记录警告 `web log: the lines cannot be written to Redis` 并丢弃这些行，其他一切照常。首次启动之后，请查看设置页的 **Web 日志**一行和启动日志中的 `web log is on` 一行。如果 `web_log` 是以 `TIMEVAULT_REDIS_KEY_PREFIX` 开头的，默认的键就是无效的（服务会拒绝启动）：请设置另一个 `TIMEVAULT_WEB_LOG_KEY`，或者 `off`。
3. **控制台日志的各行有了新字段。** `msg=request` 之后是 `ip=…` 和 `user=…`，然后才是 `method`；`request failed` 和 `panic while handling a request` 也有它们，任务各行有 `by=`。按位置解析这些行的任何东西都要调整；按名称读取的则继续可用。
4. **发布：** `cmd\timevault-server\main.go` 中的版本已经是 1.0.0，所以运行 `.\scripts\release.ps1`，并把 `timevault.exe`，再把 `timevault.json`，复制到服务器读取的发布文件夹。运行 0.1.8 或更高版本并设置了 `TIMEVAULT_UPDATE_URL` 的服务，会在它的间隔内发现这个发布（设置页的**立即检查**会马上查看），等正在运行的任务结束，然后重启成 1.0.0：版本不同就是更新。发布之前请先决定如何处理 Web 日志（说明 2）。
5. `.env` 模板（`configs/timevault.example.env`）包含这三个新设置。

### 已知限制

- **Web 日志是尽力而为的。** 队列已满、限制，以及不应答的 Redis 都会丢弃行，被丢弃的行以后不会再写。审计事件只有在被存入数据库之后才会进入 Web 日志，所以没能存储的事件不在其中。它不能替代 PostgreSQL 中的审计记录。
- **TimeVault 从不裁剪共用的列表，也不让它过期**，每一行在 Redis 中约 100 到 150 字节。写入量是有界的（平均每秒最多 10 行页面行和 20 行事件行），但不为零；任何能访问 TimeVault 的人都能制造页面行；而且这个 Redis 没有 `maxmemory` 限制。要裁剪这个列表，由管理那个 Redis 的人决定。
- **这些行里有工号和客户端地址**，所有能读取这个列表的人都能读到。不会写入路径、文件或文件夹的名称、输入的文本和错误文本。
- 页面导览和用户手册的文字只有英文和中文两种，与界面的其余部分一样。
- 已用自动化测试检查过，页面导览还在真实浏览器中针对测试环境检查过（所有页面，英文和中文，浅色和深色主题，桌面宽度和 390 像素宽）；没有在生产服务器上检查：Web 日志没有写入过生产环境的 Redis，编译后的程序没有针对生产环境的数据库和 Redis 运行过，另一个应用的日志页面是否会显示这些行也没有检查过（见 [mvp-status.md](./mvp-status.md)）。更早版本的已知限制依然有效。

## 0.1.10

只改了版本号：在其他所有方面，程序和 0.1.9 一样。这个版本的用途是在服务器上试一试从一个发布自动更新到下一个发布（见[发布与自动更新](./runbook.md#发布与自动更新)）。

### 变更

- 版本号为 0.1.10；`go build` 的命令不变。

### 升级说明

1. **不需要做任何事：** 没有迁移，没有新增设置，服务的运行方式和以前一样。
2. **试一试更新：** 用 `.\scripts\release.ps1` 制作发布，并把 `timevault.exe`，再把 `timevault.json`，复制到服务器读取的发布文件夹（当 `TIMEVAULT_UPDATE_URL` 是 `http://<服务器主机>/api/static/cd/timevault.json` 时，就是另一个应用的 `static\cd`）。运行 0.1.9 并且设置了地址的服务，会在它的间隔内发现这个发布（默认 10 分钟；设置页的**立即检查**会马上查看），等正在运行的任务结束，然后重启成 0.1.10。被替换的程序会留在旁边，名为 `timevault.old-0.1.9.exe`。
3. **要再试一次，** 用同样的方式发布 0.1.9 的发布（先 `timevault.exe`，再 `timevault.json`）：版本不同就是更新，不分方向。脚本只会构建源码里的版本，所以请保留每个发布的两个文件的副本。

### 已知限制

- 已用编译后的程序，针对临时数据库和一个静态文件的替身检查过，没有在生产服务器上检查（见 [mvp-status.md](./mvp-status.md)）。0.1.8 和 0.1.9 的已知限制依然有效。

## 0.1.9

账号头像现在能显示了，发布也有了自己的位置。头像缺失的原因是用真实的应用找到的：它把 `.webp` 头像以 `text/plain` 发送，而 0.1.8 只接受 `image/*`。决定和备选方案见 [ADR 0015](./adr/0015-account-pictures-are-read-by-the-browser-from-their-host.md)。

### 修复

- **账号头像从未显示（0.1.8）。** 存放头像的应用（其他公司应用的静态文件）以 `Content-Type: text/plain` 发送头像，图片并不在意这一点，但 0.1.8 的脚本不接受；对于缺失的头像，它回答 `202` 并附带一张 480×320 像素的占位图。现在脚本把每张头像作为图片加载：出错，或者图片恰好是这个尺寸，都保留默认头像。缺失的头像会被记住十分钟（以前是整个浏览器会话，这会让曾经不可用的主机不再被尝试）。

### 变更

- **头像从 `TIMEVAULT_SERVER_HOST` 读取。** `TIMEVAULT_AVATAR_URL` 现在可以是 `http(s)` 地址、站点被打开时所用主机上的路径（0.1.8 中它的含义），或 `off`。未设置时，它是 `http://<TIMEVAULT_SERVER_HOST>/api/static/hr/{id}.webp`；服务器主机也没有设置时，没有头像。由浏览器读取，而不是服务，所以无论用什么地址打开站点都能显示。
- **内容安全策略。** 每个页面的策略都把绝对头像地址的主机列入 `img-src`，不用于其他任何地方。带下划线的主机名（`prod_eng.co.example.local`）无法写进策略，所以改为列出其所在域的通配符（`http://*.co.example.local`）；如果没有剩下两个标签的域，启动日志会警告：头像只有在用同一个地址打开站点时才会显示。
- 版本号为 0.1.9；`go build` 的命令不变。

### 文档

- **发布放在哪里。** 使用其他公司应用的静态文件时，清单是 `http://<服务器主机>/api/static/cd/timevault.json`，是文件名的 `package_url` 指向 `http://<服务器主机>/api/static/cd/<名称>`（服务一直都是在清单旁边查找它；现在有测试覆盖这种布局，以及文件不存在时的 `202`）。地址仍然是 `.env` 中显式写出的 `TIMEVAULT_UPDATE_URL`：它不会从 `TIMEVAULT_SERVER_HOST` 推导，所以更新只会因为 `.env` 这样写才开启。
- `configs/timevault.example.env` 不再说"失败时重复运行"的计划任务能在 `exit` 模式下于更新之后重新启动程序：任务计划程序的"如果任务失败，重新启动"设置做不到（已试过）；触发器每分钟重复一次并选择"不要启动新实例"的任务可以。

### 升级说明

1. **头像：** 设置了 `TIMEVAULT_SERVER_HOST` 时不需要做别的事。如果头像在站点所在的主机上，但没有设置 `TIMEVAULT_SERVER_HOST`，请写 `TIMEVAULT_AVATAR_URL=http://<主机>/api/static/hr/{id}.webp`。自己设置了 0.1.8 默认值（`TIMEVAULT_AVATAR_URL=/api/static/hr/{id}.webp`）的 `.env` 照常工作，仍然从站点被打开时所用的主机读取。
2. **自动更新：** 没有变化。把 `TIMEVAULT_UPDATE_URL=http://<服务器主机>/api/static/cd/timevault.json`（以及 `TIMEVAULT_AUTO_MIGRATE=true`）写入 `.env`，并把 `timevault.exe`，再把 `timevault.json`，复制到另一个应用的 `static\cd` 文件夹。运行 0.1.8 并且设置了地址的服务器，会从那里自己更新到 0.1.9。
3. 没有迁移，也没有新增的必填设置。

### 已知限制

- 头像通过 `http` 明文读取，存放头像的主机能看到每个显示头像的浏览器的地址。通过 `https` 提供的站点需要 `https` 头像地址。
- 没有头像的人，只有在另一个应用的占位图保持现在的尺寸（480×320 像素）时才保留默认头像；如果该应用改了占位图，在修改 `web/assets/js/app.js` 中的尺寸之前，会显示占位图。
- 已用自动化测试、针对临时数据库的编译后程序，以及在构建所用的电脑上针对存放头像的应用的真实浏览器检查过（见 [mvp-status.md](./mvp-status.md)）；没有在生产服务器上检查，也没有通过公司的其他 nginx 服务器检查。

## 0.1.8

账号头像，以及会自己更新的程序。现在每次构建都会生成一个**发布文件夹**（`timevault.exe` 和 `timevault.json`）；被告知该文件夹位置的服务会读取它，下载新版本，等正在运行的任务结束后自己重启。决定和备选方案见 [ADR 0014](./adr/0014-self-update-from-a-release-manifest.md)。

### 新增

- **账号头像。** 页眉、审计日志（操作者）、任务页和任务列表（谁发起的）、文件夹访问权限的摘要，以及权限编辑器的人员列表，都会在账号名称旁边显示该账号的头像。头像从同一主机上的 `/api/static/hr/<工号>.webp` 读取（公司其他应用保存的员工照片），由 `TIMEVAULT_AVATAR_URL` 设置，其中 `{id}` 是工号，`off` 表示关闭头像。没有头像、或者头像读不到的账号保留默认头像。存放头像的主机对缺失的头像回答带占位图的 `202`，所以只有 `200` 且是图片的应答才算数；浏览器对每张头像只请求一次，并且只在它即将被看到时才请求，缺失的头像在会话期间会被记住。本地管理员和服务自己使用的名称（`scheduler`、`updater`、`system`）没有头像。内容安全策略不变。
- **`scripts\release.ps1`** 生成发布文件夹（默认是 `<repository>\release`，已被 git 忽略）：`timevault.exe`，最后是带有 `latest_version`、`sha256`、`package_url` 和 `size` 的 `timevault.json`。它运行 `go vet`，不带 `-X` 地构建，从程序本身取得版本号，并在版本号与那里已有的发布相同时发出警告。`-BaseUrl` 写出完整的 `package_url`；其他参数是 `-OutDir`、`-ExeName` 和 `-SkipChecks`。
- **自动更新。** 设置 `TIMEVAULT_UPDATE_URL`（`http(s)` 地址，或文件夹/共享的路径；为空表示关闭）、`TIMEVAULT_UPDATE_INTERVAL`（默认 `10m`，范围 `1m` 到 `24h`）和 `TIMEVAULT_UPDATE_RESTART`（默认 `supervise`，或 `exit`）之后，服务在启动后约 10 秒以及每个间隔读取清单。当 `latest_version` 不是正在运行的版本时，它会把程序下载到自己旁边（大小和 sha256 必须一致），用 `version` 和新增的 `check-config` 命令运行它，停止取用任务，等正在运行的任务全部结束（没有时间上限），通过重命名交换文件（旧程序保留为 `timevault.old-<版本>.exe`，保留最新的三个），停止，然后启动新程序。使用 `supervise` 时，被启动的进程作为一个小型启动器保留，并把新程序作为子进程运行（控制台窗口和计划任务看到的始终是一个程序；Ctrl+C 会同时停止两者；启动器被强制终止时，例如结束任务，程序也会随之停止）；使用 `exit` 时，进程以退出码 75 结束，由服务管理器重新启动它。新程序会说明它已接手（日志和审计）。
- **`timevault-server check-config`** 像 `serve` 一样检查设置（环境变量和 `.env` 文件），不连接任何东西；设置无效时退出码为 1 并给出原因。
- **设置页新增一张"程序更新"卡片：** 状态（已是最新、正在检查、正在下载、等待正在运行的任务、正在安装、出现问题）、正在运行的版本、已发布的版本、清单最近一次读取的时间以及读取的频率。管理员还能看到发布地址和最近的问题，以及**立即检查**按钮（`POST /settings/update/check`、`POST /api/v1/update/check`）。
- **页眉下面的提示：** 服务等待重启期间，每个已登录的账号都会被告知：有一个版本将在正在运行的任务结束后安装，新任务要等到那时再开始；人们在页面之间切换时，脚本会让它保持正确。
- **审计：** 动作**程序更新**（`app.update`，操作者 `updater`），详情中有阶段（`staged`、`restart`、`done`、`cancelled`、`failed`），没有路径，也没有错误文本。
- **API：** `GET /api/v1/settings` 中的 `update`（`enabled`、`state`、`latest_version`、`check_interval`、`waiting_jobs`、`checked_at`；管理员还有 `manifest` 和 `error`）、`POST /api/v1/update/check`，以及局部页面上的 `X-TV-Notice` 响应头。
- **任务运行器：** `Drain`、`Resume` 和 `Running`。运行器处于排空状态时，排队的任务保持排队。

### 变更

- **设置了 `TIMEVAULT_UPDATE_URL` 的服务必须同时设置 `TIMEVAULT_AUTO_MIGRATE=true`**，否则拒绝启动，因为新版本可能修改数据库，而服务自己更新时没有人会运行 `migrate`。
- 设置页的访问权限摘要和权限编辑器的人员列表，现在与其他页面使用同样的局部模板来显示账号，所以也会显示头像。
- 版本号为 0.1.8；`go build` 的命令不变。

### 升级说明

1. **不需要做任何事**就能保持服务原来的运行方式：没有 `TIMEVAULT_UPDATE_URL` 时它从不更新自己，访问不到头像主机时每个人显示的都是默认头像。没有迁移，也没有新的必填设置。
2. **在服务器上启用自动更新**（只需手工做一次：更早的版本不能自己更新）：把 0.1.8 的 `timevault.exe` 复制到 `.env` 旁边，加入 `TIMEVAULT_AUTO_MIGRATE=true` 和 `TIMEVAULT_UPDATE_URL=<发布文件夹>`，给运行服务的账号对程序所在文件夹的**修改**权限和对发布文件夹的**读取**权限，然后启动。此后用 `scripts\release.ps1` 制作发布，并（先程序、后清单）复制到发布文件夹。见[发布与自动更新](./runbook.md#发布与自动更新)。
3. **如果服务需要回退，** 请先把较旧的发布放进发布文件夹（或者清空 `TIMEVAULT_UPDATE_URL`），否则它会再次更新到较新的版本。上一个程序是 `timevault.old-<版本>.exe`。
4. **头像：** 在公司的 nginx 之后，`/api/static/hr/<工号>.webp` 与 `/tv/` 在同一个主机上，所以不需要任何设置头像就会出现。直接通过服务自己的端口访问时显示默认头像。设置 `TIMEVAULT_AVATAR_URL=off` 可以关闭头像。
5. `.env` 模板（`configs/timevault.example.env`）包含新的设置。

### 已知限制

- **没有签名。** 谁能写入发布文件夹，谁就决定了服务器上运行什么；大小和 sha256 只能防止文件损坏或只复制了一半（[security.md](./security.md)）。请使用只有管理员能写入的文件夹，地址使用 `https`。
- **没有自动回退。** 如果新程序通过了检查之后又失败（迁移失败、文件夹不见了），服务会一直停止，原因在日志中。回退要手工完成，已经应用的迁移会保留。
- **等待正在运行的任务没有时间上限，** 等待期间任何任务都不会开始，包括调度器的备份。
- **`supervise` 模式的启动器保留它被启动时的代码，** 并且在它活着的时候旧程序文件会一直被锁定；要改动启动器，需要重启启动器。
- 版本只比较是否相等，所以带有较旧版本的清单就是降级。
- 已用自动化测试和编译后的程序对着临时数据库检查过（见 [mvp-status.md](./mvp-status.md)）；没有在正式服务器上检查，没有经过公司的 nginx，也没有使用真实的头像主机。

## 0.1.7

账号能做什么，现在按每个监控文件夹分别决定：**浏览**、**备份**（立即备份，包括完整重读）和**完全控制**，可以授予访客、所有已登录的人或单个工号，并在设置页设置文件夹时一并设定。管理员对每个文件夹都拥有完全控制权。访问者无权浏览的文件夹，对他们来说根本不存在。决定和备选方案见 [ADR 0013](./adr/0013-per-folder-access-levels.md)。

### 新增

- **每个文件夹三个级别。** 每个级别都包含前面的级别。浏览：查看文件夹、它的历史、任务和审计事件，并从中恢复（这需要已登录的账号）。备份：另外还有**立即备份**、**完整重读**、**校验**，以及停止该文件夹的任务。完全控制：另外还可以修改文件夹的名称、显示文件夹、排除规则、启停、计划、保留的版本数，以及谁能对它做什么；不能修改服务器磁盘上的文件夹，也不能添加文件夹（仅限管理员）。访客只能被授予"浏览"。
- 设置页上的**谁能做什么**：每个文件夹有三个列表（浏览、备份、完全控制），用复选框选择**访客（未登录）**、**所有已登录的人**和用户目录中的人员（按姓名和工号列出，有一个用来查找的输入框）。它们出现在添加文件夹的表单（管理员）和编辑文件夹的表单（管理员和拥有完全控制权的人）中；这些表单在被请求时才构建（`/settings?add=1`、`/settings?edit=<id>`）。
- **隐藏的文件夹。** 访问者在其上没有任何级别的文件夹，不会出现在文件浏览、时间机器、备份、设置、审计和任务页面以及 API 中，直接请求它会得到与请求不存在的文件夹相同的"未找到"（未登录的访问者会被告知登录后也许能看到）。对能看到的文件夹的拒绝是 `403`，审计日志把它显示为**访问被拒绝**，并带上该文件夹和所需的级别。
- **API：** `GET /api/v1/sources` 中的 `level`（对拥有完全控制权的人还有 `access`）；`POST /api/v1/sources` 和 `PATCH /api/v1/sources/{id}` 中的 `access`；`confirm_lockout` 和错误 `lockout_not_confirmed`。`access` 中的人员可以写成 `user:<工号>`。
- **在有人放弃自己的完全控制权之前给出警告。** 不是管理员的人保存的列表如果不再让他们拥有完全控制权，表单会要求勾选确认，API 则在发送 `confirm_lockout` 之前返回 `409 lockout_not_confirmed`。
- **列表的修订号**（`access_rev`）出现在编辑表单、`GET /api/v1/sources`（给拥有完全控制权的人）和 `PATCH /api/v1/sources/{id}` 中。没有修改列表的表单不会去动它们，所以保存计划时，不会把别人在表单打开期间取消的授权又带回来；修改了列表的表单或请求，如果此后别人已经修改了它们，就会被拒绝（`409`，`access_changed`），表单会带着列表现在的样子和其他已输入的内容重新出现。
- **迁移 `0005_source_access`**（表 `source_access`），以及为编辑器提供的 Redis 用户目录有效账号列表（`Directory.Accounts`，缓存一分钟）。

### 变更

- **权限按文件夹分别决定。** "每个已登录的账号都可以对每个文件夹备份、校验、取消任务和恢复"这条规则不再存在；由每个文件夹自己说了算。恢复需要对该文件夹的"浏览"权限，并且需要已登录的账号。
- **展示的内容被裁剪到可见的文件夹：** 文件浏览和时间机器的选择框、备份、设置、审计和任务页面及其 API、状态页上排队和运行中任务的数量，以及在文本中隐藏服务器真实文件夹的映射表。不属于任何文件夹的事件（登录等）仍然像以前一样对每个已登录的账号可见。被拒绝请求的审计记录保存的是路由，而不是输入的路径。
- **显示文件夹的页面会向用户目录核实已登录的访问者**（和那些会改变内容的页面以前就做的一样），所以被停用或被降级的账号会立即变成访客。
- **对文件夹的修改**会在锁定该行之后，在自己的事务中再次检查授权，所以期间被撤销的"完全控制"不能撤销自己的撤销。不是管理员的人永远不能写入服务器磁盘上的文件夹（他们提交 `root_path` 会得到 `403`）。
- **恢复的幂等键。** 用相同的 `idempotency_key` 重复恢复，只会把原来的任务返回给针对该文件夹启动它的那个账号；别人用过的键返回 `409`。
- **审计。** 与某个文件夹有关的事件（拒绝、任务被停止、文件夹的创建和修改）带有该文件夹；旧的 `job.cancel` 事件通过它的任务归属到文件夹。除管理员外，其他人看到他们可以浏览的文件夹的事件，以及不属于任何文件夹的事件。
- **设置页**显示每个文件夹上的级别，并且只在访问者拥有完全控制权的地方显示**编辑**按钮。在"查找人员"的输入框中按回车不再保存表单。
- **谁能做什么只给能修改它的人看**，审计日志中也是如此：创建文件夹或修改其列表的事件详情中的列表（`access`），对只能浏览或备份该文件夹的人是 `[hidden]`。
- **不是该文件夹的恢复点**出现在恢复预览或启动请求中时，会返回 `404`，与不存在的编号一样；以前是一个 `400`，它会透露该恢复点存在于另一个文件夹。

### 升级说明

1. **应用迁移：** `timevault-server migrate`，或者用 `TIMEVAULT_AUTO_MIGRATE=true` 启动。它会给每个已有的文件夹设置到 0.1.6 为止所有人都能做的事（访客可以浏览，所有已登录的人可以备份和恢复），所以在管理员用设置页的**编辑**收紧之前没有任何变化。之后添加的文件夹在有人被授权之前没有任何访问权限（只有管理员能看到）。
2. **不要让 0.1.6 去启动一个已被迁移 `0005` 改过的数据库。** 0.1.6 不认识这张表，所以它会再次让每个访问者看到每个文件夹，让每个已登录账号对它们备份和恢复。如果必须回退，请把升级之前的数据库放回去。
3. **使用 API 的脚本：** `GET /api/v1/sources` 和其他调用只认识调用者可以浏览的文件夹，请求其他文件夹会得到 `404`；`PATCH` 需要完全控制权、`POST` 需要管理员，和以前一样。用普通账号登录的脚本在已有的文件夹上继续可用；对于之后添加的文件夹，账号需要在其上有一个级别。`access` 中的工号以大写形式保存和显示。读取列表再写回去的脚本，可以把它读到的 `access_rev` 与 `access` 一起发送，这样在期间有人修改了列表时会得到 `409`。
4. 构建命令和 `.env` 都不变。

### 已知限制

- 权限针对整个监控文件夹，而不是其中的某个路径；不会查询 NTFS 权限和 Active Directory 组。
- 尚未解决的（见 [security.md](./security.md) 和 [ADR 0013](./adr/0013-per-folder-access-levels.md)）：启动恢复的账号失去"浏览"权限后，已排队或正在运行的恢复仍会继续；拥有完全控制权的人把自己的文件夹重命名为一个他们看不到的文件夹的名称时，会被告知该名称已被占用；Redis 无法应答期间，会话按签发时的状态被信任，所以被停用或被降级的账号会一直保留它的权限，直到 Redis 重新应答。
- 编辑器在三个列表中的每一个里都列出用户目录的每个有效账号，所以表单会随目录变大（检查过 303 个账号）；这份列表最多每分钟从 Redis 读取一次。
- 已通过自动化测试检查，并用编译后的程序在浏览器中针对临时数据库和模拟的 Redis 检查过（见 [mvp-status.md](./mvp-status.md)）；没有用公司的 Redis 和真实账号检查。

## 0.1.6

因地址而被拒绝的单点登录现在会说明原因，runbook 也说明了两层代理的配置。它是在通过第二台服务器打开站点时发现的（`http://10.135.36.81/tv/`，它的 nginx 转发给 `prod_eng` 的 nginx）：每次单点登录都以"无法把这次登录与当前浏览器对应起来"结束。原因和备选方案见 [ADR 0009](./adr/0009-single-sign-on-and-trusted-proxies.md) 中的更新。

### 新增

- **被拒绝的地址检查会记录什么。** 因地址而被拒绝的单点登录（`address_mismatch`、`browser_address_changed`）的审计记录，现在除了 `started_from` 和 `sso_address`，还有 `connection`（连接过来的地址：最近的代理）、`trusted_proxy`（该地址是否在 `TIMEVAULT_TRUSTED_PROXIES` 中）和 `forwarded`（`X-Forwarded-For` 头，截断为 256 个字符，有该头时才有）。服务日志里有一条包含同样内容的警告，以及如何解读它的提示。`started_from` 里是某台服务器的地址，说明前面有代理把浏览器隐藏了；`trusted_proxy` 为 `false` 且有 `forwarded`，说明该代理没有被列入。
- [runbook.md](./runbook.md#两层代理) 中的**两层代理**：会出什么问题、修复它的 nginx 配置行、另一种做法，以及如何检查。

### 变更

- runbook、安全说明和 [ADR 0012](./adr/0012-base-path-behind-a-reverse-proxy.md) 不再说代理必须是第一层：紧挨着 TimeVault 的代理必须把浏览器的地址传下去，无论它是第一层还是第二层。

### 升级说明

1. **程序的行为与以前一样**，只是被拒绝的登录多了一些详细信息。
2. **如果提供 TimeVault 的 nginx 前面还有另一个 nginx，** 请在紧挨着 TimeVault 的 nginx 的 `/tv/` 配置块里加上 `set_real_ip_from <前面 nginx 的地址>; real_ip_header X-Forwarded-For; real_ip_recursive on;` 并重新加载它。`.env` 保持不变。

### 已知限制

- 用真实的 nginx 1.24 在一台电脑上检查过，使用公司配置中的两个 `/tv/` 配置块，并用回环地址代表服务器，另外还有针对新记录的自动化测试；没有在公司的服务器上检查。
- 如果浏览器通过 IPv4 访问前面的服务器、通过 IPv6 访问单点登录服务（或者相反），仍会被看成两个地址；新的详细信息会显示这两个地址。

## 0.1.5

TimeVault 现在可以放在多个应用共用的主机名的某个路径下提供服务，例如 `http://prod_eng.co.murata.local/tv/`。此前它假定自己位于地址的根路径，所以在 `/tv/` 之后，第一次重定向就会离开前缀，落到另一个应用上。原因见 [ADR 0012](./adr/0012-base-path-behind-a-reverse-proxy.md)。

### 新增

- **`TIMEVAULT_BASE_PATH`**（例如 `/tv`；默认为空，此时什么都不变）。设置后，页面、重定向和 Cookie 给出的每个地址都带有该前缀：页面的链接、表单、文件和图标，每个 `Location` 头（包括 API 的，以及 Web 服务器自己的重定向），任务进度的轮询，单点登录，以及 Cookie `tv_session`、`tv_lang` 和 `tv_flash`，它们被限制在该前缀之内，所以同一主机名下的其他应用收不到它们。带前缀或不带前缀的请求都会被接受，所以代理可以保留前缀（推荐）也可以去掉它。只有前缀本身的请求（`/tv`）会被送到 `/tv/`。启动日志会写出 `serving under a path prefix`；设置页显示**地址前缀**，`GET /api/v1/settings` 有 `base_path`。
- [runbook.md](./runbook.md#放在带路径前缀的反向代理之后) 中有一个测试过的 nginx 配置块，以及要检查的内容。

### 变更

- 登录、切换语言或返回链接之后要回到的页面，现在也接受把前缀写进去的形式（脚本会把带前缀的页面地址放进这些链接），并且在去掉前缀之后再检查一遍，所以 `/tv//host` 不会变成 `//host`。
- `POST /auth/sso/poll` 的 `ok` 回答给出的 `next` 带有前缀，浏览器可以直接使用。

### 升级说明

1. **不设置该项就什么都不变。** 位于其地址根路径的服务，运行方式与以前完全一样。
2. **要放在 `/tv/` 之下提供服务，** 请在 `.env` 中写入 `TIMEVAULT_BASE_PATH=/tv` 并重启。去掉前缀的 nginx 配置块（`rewrite ^/tv(/.*) $1 break;`）仍然可用；runbook 中原样转发地址的配置块更简单。
3. **客户端地址。** 在第一层 nginx 中设置 `proxy_set_header X-Forwarded-For $remote_addr;`，并把该代理列入 `TIMEVAULT_TRUSTED_PROXIES`。为第二层代理写的配置块所用的 `$http_x_forwarded_for`，会让浏览器自己选择 TimeVault 记录的地址（已复现）。

### 已知限制

- 在路径前缀之下，TimeVault 与该主机名下的其他应用共享源（协议、主机和端口）；给它单独的主机名或端口是更强的做法（见 [security.md](./security.md)）。
- 通过自己的地址、不带前缀打开（`http://127.0.0.1:8660/explorer`）时，页面会显示，但浏览器不会把会话 Cookie 发给它。链接和重定向都指向带前缀的地址。
- 用真实的 nginx 和浏览器在临时数据库上检查过，没有在公司的服务器上检查，也没有配合公司的单点登录服务检查。

## 0.1.4

使用 Windows 账号的单点登录，来自 Everything 的文件夹大小，审计日志中每个操作的耗时，每个文件的版本数上限及滚动删除，以及错开时间而不是同时启动的自动备份。原因见 [ADR 0009](./adr/0009-single-sign-on-and-trusted-proxies.md)、[ADR 0010](./adr/0010-version-limit-and-garbage-collection.md) 和 [ADR 0011](./adr/0011-staggered-scheduler-and-change-probe.md)。

### 新增

- **单点登录。** 设置了 `TIMEVAULT_SSO_HOST`（公司单点登录服务的主机；它可能变更，所以是 `.env` 中的一行）后，登录页有第二个按钮"使用 Windows 账号登录（SSO）"。它在一个窗口中打开单点登录页面，等待单点登录服务在 Redis 中记录浏览器是谁（`sso_login_<token>`），并且在 Redis 中的账号有效、地址与浏览器一致时让该员工登录。账号、角色和密码登录都没有变化。新增端点 `POST /auth/sso/start` 和 `POST /auth/sso/poll`。设置页和 `GET /api/v1/settings` 会显示单点登录服务（`sso_host`）。审计日志记录登录方式（`sso` 或 `password`）、Windows 用户，以及被拒绝登录的原因。
- **`TIMEVAULT_SSO_REQUIRE_SAME_IP`**（默认 `true`）和 **`TIMEVAULT_TRUSTED_PROXIES`**。在反向代理之后，TimeVault 只能看到代理的地址。把代理列在 `TIMEVAULT_TRUSTED_PROXIES` 中，它们的 `X-Forwarded-For` 头就会提供浏览器的真实地址，用于登录检查、审计日志的**来源**列和登录限流。
- **文件浏览中来自 Everything 的文件夹大小：** 文件夹行显示其中所有内容的大小，数据来自 Everything 的索引（搜索结果中也一样），文件夹也可以按大小排序。文件夹的修改时间（从磁盘读取）原本就已显示。它需要 Everything 中的"索引文件夹大小"和 `TIMEVAULT_EVERYTHING_URL`；没有它们时大小单元格像以前一样显示"-"。时间机器和版本页面不显示文件夹大小。
- **审计日志中的耗时列。** 备份、校验、恢复和删除旧版本都会记录运行了多久。对备份，页面还显示它所复制数据的速度，所以大文件夹的第一次备份能说明磁盘和仓库有多快。设置页面为每个监控文件夹显示"上次耗时"。API 在审计事件上有 `duration_ms`，在监控文件夹上有 `last_run_ms`，`backup.finish` 记录包含 `bytes`、`new_bytes` 和 `new_objects`。
- **每个监控文件夹每个文件的版本数上限：** 设置页面上的"每个文件保留的版本数"字段（0 表示全部保留，最大 10000）和 API 中的 `max_versions`。当一个文件的版本多于上限时，较旧的版本会被删除，并释放没有人再需要的仓库内容。失去版本的恢复点会被标记为**不完整**。设置或调低上限时会运行"版本清理"任务，调低时会要求确认（`confirm_prune`）。当备份之后立即进行的删除无法运行时（例如该文件夹的校验正在运行），也会排入同样的任务，这样它就不会被遗忘。新增审计操作 `retention.prune`（"已删除旧版本"）。
- **错开时间的自动备份，** 带有设置 `TIMEVAULT_SCHEDULER_PARALLEL`、`TIMEVAULT_SCHEDULER_GAP`、`TIMEVAULT_SCHEDULER_REST`、`TIMEVAULT_SCHEDULER_EVERYTHING_PROBE` 和 `TIMEVAULT_SCHEDULER_FULL_SCAN_EVERY`，以及设置 **`TIMEVAULT_PROCESS_PRIORITY`**（见"变更"）。
- 迁移 `0004_v014.sql`（`audit_events.duration_ms`、`sources.max_versions`、`last_run_ms`、`last_walk_at`、`last_walk_items`、`recovery_points.partial`、任务类型 `prune`、版本校验值上的索引）。

### 变更

- **自动备份不再同时启动。** 在 0.1.3 中，间隔已过的每个文件夹都会在下一个周期被排入队列。现在自动备份一次运行一个（`TIMEVAULT_SCHEDULER_PARALLEL=1`），两次启动之间有间隔（`auto`：刚好跟得上所有计划的间隔，所以 10 个每 60 分钟的文件夹每 6 分钟启动一个，限制在 30 秒到 10 分钟之内），每次运行之后有休息（`auto`：等于这次运行所花的时间，限制在 30 秒到 10 分钟之内）。有多个文件夹到期时，没有恢复点的先来，然后是相对于自己的间隔超期最多的，再然后是上次运行最快的。手动启动的备份不受影响。
- **服务默认以较低的优先级运行**（`TIMEVAULT_PROCESS_PRIORITY=below_normal`），这样备份扫描会让位于同一台服务器上的文件共享。设为 `normal` 可恢复旧行为。
- 正在删除某个文件夹的较旧版本时，该文件夹的恢复或校验会被拒绝（HTTP 409 `prune_running`），更改它的版本数上限也会被拒绝。只是排在队列里的版本清理不会拒绝任何操作。在删除开始之前就已排队的恢复或校验，会等到删除结束。
- **任务队列让版本清理与其所在文件夹的其他任务轮流执行。** 该文件夹的备份、恢复或校验正在运行时不会启动清理，清理运行时也不会启动它们中的任何一个。需要等待的任务留在队列中，不占用任何 worker，而等待清理的备份既不会失败，也不会用掉它的计划间隔。
- 更改监控文件夹的排除规则会让它的下一次计划运行扫描该文件夹，即使开启了 Everything 探测也一样（它会忘掉上次的扫描记录）。
- 开启 Everything 探测后，一个周期最多询问 Everything 25 次，没有应答的 Everything 在一分钟内不会再被询问。
- 一次单点登录返回的页面地址限制在 2,048 字节以内（更长的会变成 `/`）；密码登录的 `next` 适用同样的限制。
- 校验不完整的恢复点仍然检查对象，但跳过与清单的比较，并且会说明这一点。
- 设置了 `TIMEVAULT_TRUSTED_PROXIES` 时，如果请求来自其中的某个代理，请求的客户端地址取自 `X-Forwarded-For`。
- 文件夹大小在已知时参与按大小排序。`GET /api/v1/files` 中文件夹的大小是来自 Everything 的大小，未知时为 0。
- 审计日志多了一列；任务页面显示新的阶段"删除旧版本"和"释放空间"。
- `scripts\dotenv.ps1` 写出的 `.env` 模板认识 `TIMEVAULT_SSO_HOST`，[configs/timevault.example.env](../configs/timevault.example.env) 则说明了每一个新设置。

### 升级说明

1. **数据库。** 应用迁移 `0004`（`TIMEVAULT_AUTO_MIGRATE=true`，或 `timevault-server migrate`）。它增加了可为空的列、一个默认为 false 的标志、对任务类型更宽的检查，以及两个索引。上一个版本在已迁移的数据库上仍可工作，但会忽略版本数上限。
2. **每个监控文件夹都保留全部版本，** 直到管理员设置上限。
3. **单点登录。** 设置 `TIMEVAULT_SSO_HOST` 即可开启；不设置时登录页与以前一样。单点登录服务必须把结果写入与 `TIMEVAULT_REDIS_URL` 相同的 Redis。在反向代理之后，请设置 `TIMEVAULT_TRUSTED_PROXIES`（推荐；代理必须传递 `X-Forwarded-For` 并保留 `Host` 头），如果代理无法传递真实地址，则设置 `TIMEVAULT_SSO_REQUIRE_SAME_IP=false`。两者都没有时，每次单点登录都会以"无法把这次登录与当前浏览器对应起来"结束。
4. **文件夹大小。** 在 Everything 中开启 工具 > 选项 > 索引 > "索引文件夹大小"，并保持设置 `TIMEVAULT_EVERYTHING_URL`。
5. **调度器的 Everything 探测默认关闭。** 当 Everything 监控着这些文件夹所在的卷并开启"索引最近更改日期"之后，设置 `TIMEVAULT_SCHEDULER_EVERYTHING_PROBE=true` 即可开启（见 [runbook.md](./runbook.md#调度器设置)）。
6. **API 调用方。** 监控文件夹有 `max_versions` 和 `last_run_ms`，恢复点有 `partial`，审计事件有 `duration_ms`，`GET /api/v1/settings` 有 `sso_host`，`PATCH /api/v1/sources/{id}` 接受 `max_versions` 和 `confirm_prune`，并新增两个 409 错误码（见 [api.md](./api.md)）。

### 已知限制

- 被删除的版本永远消失。失去版本的恢复点不再显示其版本已被删除的文件，所以从它恢复可能不完整。
- 被删除版本占用的空间只在没有备份运行的时候才会释放，并且服务重启后会忘记有一次清扫待办：下一次删除旧版本时会再次清扫全部内容。
- 文件夹的大小来自 Everything 的索引，可能比磁盘稍微滞后。时间机器和版本页面不显示大小。
- 单点登录检查比较的是地址。设置 `TIMEVAULT_SSO_REQUIRE_SAME_IP=false` 后，可能有人把登录强加给打开了带有别人令牌的链接的人（见 [ADR 0009](./adr/0009-single-sign-on-and-trusted-proxies.md)）。
- 自动备份的间隔状态保存在内存中：重启后，第一个备份可能立即启动。
- 开启探测后，Everything 尚未看到的变化会在下一次没有被跳过的扫描时被发现，最晚在 `TIMEVAULT_SCHEDULER_FULL_SCAN_EVERY` 之后。

## 0.1.3

可以排序、筛选和分页的列表，类型列，监控文件夹的显示文件夹，以及除管理员之外任何人都看不到服务器上的真实文件夹。原因见 [ADR 0007](./adr/0007-display-folders-and-hiding-server-paths.md) 和 [ADR 0008](./adr/0008-folder-lists-are-cut-on-the-server.md)。

### 新增

- **类型列和类型筛选**，用于文件浏览、时间机器和搜索结果。类型是大写的扩展名（`PDF`、`XLSX`）、"文件夹"、表示联接点和符号链接的"链接"，以及没有扩展名的文件的"文件"。筛选框列出该文件夹中有的类型及数量（`PDF (40)`），并整体提供"文件夹"和"文件"两项。
- **按名称、类型、大小或修改时间排序，两个方向都可以，并且作用于整个文件夹。** 以前只有已加载的行在浏览器中排序。文件夹始终排在最前面。
- **用分页代替"加载更多"。** 默认每页 100 项（可选 50、100、200 或 500；搜索结果可选 50、100 或 200），列表上方和下方有上一页/下一页链接和页码，并显示数量（"显示第 101–200 项，共 10000 项"）。排序、筛选和每页数量都写在地址里，所以链接会保留它们；更改筛选或每页数量会回到第 1 页。在开发机器上，包含 10,000 个文件的文件夹约 0.1 秒打开，包含 50,000 个文件的约 0.5 秒。"全选"只选中当前页的项目。
- **直达页面顶部和底部的按钮**，在足够长、需要它们的页面上显示。
- **显示文件夹。** 监控文件夹可以有一个显示文件夹，即人们打开它时使用的网络路径，例如 `D:\TimeVault\monitor` 对应 `\\sgmeslt595.co.murata.local\TimeVault\monitor`。管理员在设置页填写（新字段"显示文件夹"；真实文件夹现在叫"服务器上的文件夹"），或在 `POST` 和 `PATCH /api/v1/sources` 中使用 `display_path`。它可以随时更改，文件夹已有备份时也一样。
- **`TIMEVAULT_SERVER_HOST`**，即人们在网络路径中输入的本服务器名称。设置后，每个监控文件夹都**必须**有显示文件夹，并且它的主机必须是这一台（不区分大小写；保存时使用设置中的写法）。其他服务器上的文件夹会被拒绝，因为本服务器的搜索和恢复只能处理它自己的文件夹。没有设置时，显示文件夹是可选的，只检查语法。
- **`TIMEVAULT_RESTORE_DISPLAY_ROOT`**，即人们通过网络访问恢复文件夹的路径（`\\sgmeslt595.co.murata.local\TimeVault\restore`）。它必须位于 `TIMEVAULT_SERVER_HOST` 上。
- **带"复制"按钮的"位置"行**，显示在文件浏览、时间机器和文件版本页面上：当前屏幕内容的显示文件夹。管理员在那里还能看到真实文件夹。
- 迁移 `0003_display_path.sql`（`sources.display_path`），`GET /api/v1/settings` 中的 `server_host` 和 `restore_display_root`，以及 API 的列表参数（见 [api.md](./api.md)）。

### 变更

- **只有管理员能看到服务器磁盘上的文件夹。** 其他人无论是否登录，看到的都是显示文件夹：在文件浏览、时间机器、版本、备份、设置、恢复预览和恢复任务中。备份文件夹（仓库）不会向他们点名；设置页和状态页只说明它用了多少。引用真实文件夹的文本会为他们改写：任务错误和日志、恢复条目消息、文件未能备份的原因、审计详情和组件详情。有显示文件夹的文件夹变成它的显示路径，没有的变成 `[<监控文件夹名称>]`，备份文件夹变成 `[backup folder]`，恢复文件夹变成它的显示根路径或 `[restore folder]`。
- `GET /api/v1/sources` 只向管理员返回 `root_path`（以前每个已登录账号都能得到），向所有人返回 `display_path`。`GET /api/v1/settings` 只向管理员返回 `repository`、`restore_root` 和 `env_file`。恢复预览的 `destination` 是显示路径；管理员还会得到 `destination_real`。
- **一次恢复最多可以选择 500 个路径**（以前是 50），这样在 500 项一页的页面上"全选"也能用。
- 非管理员账号看到的设置页不再显示仓库文件夹、真实的恢复文件夹和设置文件。
- 文件浏览中的已删除项目面板只出现在文件夹的第一页，并且遵循类型筛选。
- 预览页和任务页把很长的恢复选择折叠成"已选择 N 项"。
- 设置了 `TIMEVAULT_SERVER_HOST` 时，`scripts\dev-demo.ps1` 会给演示文件夹一个虚构的显示文件夹。`scripts\dotenv.ps1` 和 `.env` 模板认识这两个新设置。

### 升级说明

1. **数据库。** 应用迁移 `0003`（`TIMEVAULT_AUTO_MIGRATE=true`，或运行 `timevault-server migrate`）。它只增加一个可为空的列；上一个版本在迁移后的数据库上仍然可以工作。
2. **设置。** 在 `.env` 中添加 `TIMEVAULT_SERVER_HOST` 和 `TIMEVAULT_RESTORE_DISPLAY_ROOT`（见 [configs/timevault.example.env](../configs/timevault.example.env)）。如果恢复显示根路径不是网络路径或位于另一台主机上，服务会拒绝启动。
3. **已有的监控文件夹没有显示文件夹。** 设置了 `TIMEVAULT_SERVER_HOST` 之后，管理员必须先在设置页给它们每个填上一个，才能再次编辑（设置页会把它们标为"还没有显示文件夹"）。在此期间浏览、备份、自动计划和恢复都照常工作。非管理员账号看不到这类文件夹的位置，引用它的文本中会显示 `[<名称>]`。
4. **API 调用方。** 以前以普通账号读取 `root_path` 的调用方，现在要改用 `display_path`，或使用管理员账号。`GET /api/v1/files` 和 `GET /api/v1/history/tree` 在没有给出新参数时行为不变；`files` 现在还会返回 `unfiltered`、`types` 以及每个条目的 `type`，它的 `total` 统计的是符合筛选条件的项目数。
5. **搜索（Everything）。** 服务本身没有变化。要为你已经在运行的 Everything 启用搜索，见该版本的 [runbook.md](./runbook.md)（Everything 在 1.0.1 中已被移除，搜索现在在[搜索索引](./runbook.md#搜索索引)中说明）。

### 已知限制

- 服务检查显示文件夹的主机，但不检查共享是否真的指向该监控文件夹。共享名写错时，人们看到的是一个不存在的路径。
- 隐藏真实文件夹是基于文本处理的：以不寻常的方式书写的文件夹（8.3 短名称、同一磁盘的另一个盘符别名）无法被识别。
- 已删除项目面板最多显示 500 项，并且只在第一页显示。
- 列表的每一页都会读取整个文件夹，所以包含几十万个条目的文件夹需要几秒钟才能打开。

## 0.1.2

开发环境只用一个设置文件；环境变量覆盖了它时会给出警告；设置页的说明更清楚。

### 变更

- **仓库文件夹中的 `.env` 是唯一的设置文件。** 开发脚本以前把设置放在另外四个文件里：`data\local.env`（`TIMEVAULT_GO_ROOT`）、`data\pgdev\db.env`（数据库 URL）、`data\dev\server.env`（备份和恢复文件夹、会话密钥、本地管理员）和 `data\everything\everything.env`（搜索）。现在它们读写的都是 `.env`。脚本第一次运行时，会把这些文件里的设置移入 `.env`（`.env` 里已有的键保留它的值）并删除旧文件，但只有在确认每一项设置都已在 `.env` 中之后才会删除；含有非 `KEY=VALUE` 行的文件会被保留，并给出警告。
- `scripts\dev-run.ps1` 在启动服务之前，会移除终端里遗留的 `TIMEVAULT_*` 变量，并说明是哪些，因为它们会覆盖 `.env`。`scripts\dev-env.ps1` 对你的会话做同样的事，并设置 `TIMEVAULT_ENV_FILE`，只加载测试和工具才读取的内容（`TIMEVAULT_TEST_*`、`TIMEVAULT_GO_ROOT`、`TIMEVAULT_PG_BIN`、`TIMEVAULT_EVERYTHING_EXE`）；服务自己的设置不再被复制到环境变量中。`dev-run.ps1` 结束时不再把 `TIMEVAULT_LISTEN_ADDR` 或 `TIMEVAULT_ENV_FILE` 留在终端里。
- `scripts\dev-demo.ps1` 从 `.env` 中的 `TIMEVAULT_LISTEN_ADDR` 取得服务器地址（以前是固定的默认值）。
- 设置页解释了备份文件夹和恢复文件夹，并说明 `TIMEVAULT_*` 环境变量会覆盖文件。`.env` 和 `configs/timevault.example.env` 里的注释也做了同样的说明。

### 新增

- **服务会点名被环境变量覆盖的设置。** 当某个 `TIMEVAULT_*` 环境变量的值与 `.env` 文件中同名键的值不同时，启动日志中会有一条列出这些名字（绝不列出值）的警告，`check-redis-users` 也会打印它们。

### 修复

- **`.env` 里写的是 8660，服务却监听在旧端口 8470。** 0.1.0 的 `scripts\dev-run.ps1` 在运行它的 PowerShell 会话中设置了 `TIMEVAULT_LISTEN_ADDR=127.0.0.1:8470` 并把它留在那里；环境变量会悄无声息地覆盖 `.env`。现在脚本不再留下变量，会移除这类遗留变量，服务也会报告这种覆盖。

### 升级说明

1. 运行一次 `scripts\dev-run.ps1`（或任何其他 `scripts\dev-*.ps1`）。它会把 `data\local.env`、`data\pgdev\db.env`、`data\dev\server.env` 和 `data\everything\everything.env` 中的设置移入 `.env`，并删除这些文件。
2. 关闭运行过旧版 `dev-run.ps1` 的终端，或在其中运行 `Remove-Item Env:TIMEVAULT_LISTEN_ADDR`。脚本也会移除这类变量。
3. 你自己写的、读取过这四个旧文件之一的东西（例如加载 `data\pgdev\db.env` 的快捷方式或脚本），现在要改为读取 `.env`。

## 0.1.1

开放浏览、通过 Redis 的公司账号登录、用于管理监控文件夹的设置页、自动备份，以及新的默认端口。原因见 [ADR 0005](./adr/0005-redis-user-directory-and-open-browsing.md) 和 [ADR 0006](./adr/0006-settings-in-env-and-database-and-scheduled-backups.md)。

### 新增

- **开放浏览。** 任何能访问该地址的人，无需账号就可以使用文件浏览、时间机器、文件版本、备份页和备份任务。所有会改变数据的操作都需要账号，审计日志、状态页、设置页和恢复任务也是如此。访问者看不到文件夹在服务器磁盘上的路径、任务是谁发起的、为什么失败以及任务日志。见[谁可以调用什么](./api.md#谁可以调用什么)。
- **通过 Redis 的公司账号登录。** 账号以只读方式读取自另一个（dash）应用的 `app_user_*` 哈希。用户可以用工号、姓名或邮箱登录。`Type` 为 `admin` 的是管理员，其他类型是普通用户。已停用的账号不能登录，已打开的会话在一分钟内失效。Redis 无应答时，浏览功能照常可用。新增设置：`TIMEVAULT_REDIS_URL`、`TIMEVAULT_REDIS_KEY_PREFIX`（默认 `app_user_`）、`TIMEVAULT_REDIS_TIMEOUT`（默认 3 秒）。
- **两种角色。** 每个已登录的账号都可以备份、校验、取消任务、恢复，以及打开审计日志、状态页和设置页。只有 `admin` 账号可以添加或修改监控文件夹。本地管理员（`TIMEVAULT_ADMIN_PASSWORD_HASH`）是可选的，并视为 `admin`。
- **设置页**（`/settings`）。显示监控文件夹及其计划、备份文件夹和恢复文件夹（含仓库剩余空间），以及不含机密信息的当前运行配置。管理员在这里添加和编辑监控文件夹（名称、文件夹、排除规则、开关、自动计划）；API 提供 `POST /api/v1/sources` 和 `PATCH /api/v1/sources/{id}`，`GET /api/v1/settings` 返回当前运行配置。
- **自动备份。** 监控文件夹可以设置 1 到 43200 分钟的计划。没有发现任何变化的一次运行，不会留下恢复点、任务或审计记录。
- **`.env` 文件。** 部署相关的设置（数据库、Redis、监听地址、备份和恢复文件夹、会话密钥、搜索）从环境变量和 `.env` 文件读取；环境变量优先。[configs/timevault.example.env](../configs/timevault.example.env) 是模板。
- **`timevault-server check-redis-users`** 报告 Redis 用户目录中有多少可用，不会打印姓名、邮箱、键或密码。
- 迁移 `0002_schedule.sql`（`sources.schedule_minutes`、`sources.last_run_at`）、审计动作 `source.update`，以及错误 `source_busy` 和 `source_disabled`（HTTP `409`）。

### 变更

- **默认端口是 `8660`**（原来是 `8470`）。
- **必须有一种登录方式。** `TIMEVAULT_REDIS_URL` 和 `TIMEVAULT_ADMIN_PASSWORD_HASH` 至少要设置一个（除非 `TIMEVAULT_AUTH_DISABLED=true`，且仅限回环地址）。以前必须有本地管理员。
- **界面中把"备份源"称为"监控文件夹"。** 已经有恢复点的监控文件夹不能再修改其路径，监控文件夹只能停用，绝不删除。
- **会话 Cookie 换了新格式。** 0.1.0 的 Cookie 会被拒绝，所以每个人要重新登录一次。
- **登录限制。** 尝试在开始时就计数：10 分钟内每个客户端地址 5 次尝试、每个账号名 10 次失败。因为 Redis 无应答而失败的登录，不会算在该账号头上。
- `POST /backups/sources` 被 `POST /settings/sources`（仅限管理员）取代，`POST /api/v1/sources` 现在需要管理员。对已停用的文件夹发起备份会返回 `409 source_disabled`。在监控文件夹的备份运行期间更改其文件夹会返回 `409 source_busy`。
- **脚本。** `scripts\dev-run.ps1` 可以配合你已有的 PostgreSQL 服务器使用（只有数据库设置指向 55432 端口的私有集群时才会启动它），会创建带注释的 `.env`，`-Port` 变为可选。`scripts\dev-db.ps1` 拒绝覆盖或删除指向其他服务器的 `db.env`。`scripts\dev-demo.ps1` 使用 8660 端口。
- **新的 Go 模块。** `github.com/redis/go-redis/v9`（v9.22.0）用于读取 Redis 用户目录，`github.com/alicebob/miniredis/v2`（v2.40.0，仅用于测试）。见 [ADR 0005](./adr/0005-redis-user-directory-and-open-browsing.md)。

### 修复

- 在页面内无刷新地跳转之后，语言链接和登录链接会回到最初加载的页面，而不是当前屏幕上的页面。

### 升级说明

1. **端口。** 默认监听地址现在是 `127.0.0.1:8660`。更新书签和反向代理，或设置 `TIMEVAULT_LISTEN_ADDR` 以保留旧端口。
2. **`.env`。** 现在会读取工作目录中的 `.env`、`timevault-server.exe` 旁边的 `.env`，或 `TIMEVAULT_ENV_FILE` 指定的文件。环境变量优先于文件。
3. **数据库。** 新版本开始处理请求之前，先应用迁移 `0002`：设置 `TIMEVAULT_AUTO_MIGRATE=true`，或运行 `timevault-server migrate`。开发环境的 `scripts\dev-run.ps1` 已经做了这件事。该迁移只增加两列；已有的数据和监控文件夹保持不变，每个已有的监控文件夹在你为它设置计划之前仍然是仅手动。
4. **Redis。** 要让公司账号登录，请把 `TIMEVAULT_REDIS_URL=redis://:<password>@127.0.0.1:6379/0`（换成你自己的地址和密码）写入 `.env`。然后在同一个文件夹中，针对真实的 Redis 运行一次 `timevault-server check-redis-users`，并处理它报告的问题。没有 Redis 地址时，只有本地管理员可以登录。
5. **本地管理员。** `TIMEVAULT_ADMIN_PASSWORD_HASH` 和 `TIMEVAULT_ADMIN_USER` 继续有效。管理员现在是可选的。
6. **会话。** 每个人都要重新登录一次。
7. **API。** 调用 `POST /api/v1/sources` 需要管理员账号。`GET /api/v1/jobs/{id}` 对没有账号的调用者隐藏 `requested_by`、`error` 和 `events`。
8. **测试。** `go test` 需要 `TIMEVAULT_TEST_DATABASE_URL`。如果 `data\pgdev\db.env` 指向你自己的 PostgreSQL 服务器，请先在那里创建 `timevault_test` 数据库；55432 端口的私有集群不再是必需的。
9. **网络。** 没有 HTTPS 在前面时，不要把服务开放给其他电脑（见 [security.md](./security.md)）：公司账号的密码会被提交到本服务，而且在 Redis 中是明文保存的。

### 已知限制

- Redis 用户目录是针对进程内的模拟服务和 Python 生成的 pickle 数据测试的，没有针对公司自己的 Redis 测试过。请对它运行一次 `check-redis-users`。
- 匿名访问者可以看到每个监控文件夹及其历史的名称、大小、修改时间和结构，但看不到内容。
- 放在反向代理之后时，所有访问者在登录限制中共用同一个地址，因为不信任 `X-Forwarded-For`。十次错误尝试就能把一个账号名锁定十分钟，本地管理员也不例外。
- 匹配到超过 200 个 Redis 键的登录会因为有歧义而被拒绝。同一工号的陈旧重复记录不会被消解。
- 没有保留策略，所以发现变化的自动运行会永久增加恢复点。无法读取的、设置了计划的文件夹，每个间隔会产生一个失败的任务和一条审计记录。
- 手动备份请求如果发现已有排队或运行中的自动备份，会并入该备份。如果那次运行没有发现变化，它的任务会被删除，此后 `GET /api/v1/jobs/{id}` 返回 `404`。
- 两个管理员同时编辑同一个监控文件夹：以最后一次保存为准。

完整的列表见 [security.md](./security.md) 和 [mvp-status.md](./mvp-status.md)。

## 0.1.0（MVP）

在本地 NTFS 文件夹上的垂直切片：浏览、备份、保留历史、校验和恢复；一个管理员，只能手动启动，端口为 `8470`。做了什么、没做什么，见 [mvp-status.md](./mvp-status.md)。
