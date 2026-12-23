# English

## Status

Accepted for 1.5.4 (2026-12-23). The project owner asked for it ("the header has too many buttons, use the whole screen, the details of the audit log cannot be read, tune all pages, and add the text size button of dash_go") and answered Q1 to Q4; the other decisions are the assistant's, made while building and checking it, and are marked so.

## Context

Until 1.5.3 the pages were at most 980 px wide (1100 px with a table), centred, so a 1920 px screen had about 400 px empty on each side and the header squeezed 8 tabs, the theme and language buttons, the name and the sign-out button into that width. The Audit page put the details of an event, as JSON, into its last column, which became a narrow strip as soon as a detail was long. The people who use TimeVault work on 1920 × 1080 and 4K screens.

## Decision

### What is left out or changed in what is shown

| Change | Why | Who decided |
|---|---|---|
| The Audit page no longer shows the details as JSON; the API still gives them as stored | The page shows them as lines (decision 4); programs read the API | Owner (Q3 A); assistant (API unchanged) |
| Details of more than 3 lines, or with a value longer than 240 characters, are folded behind their first line (cut at 120 characters), with the number of lines; a click opens them | Long details (the lists of a permission change) would push the other events far down | Owner (more than 3 lines, Q3 A); assistant (240 and 120 characters) |
| The keys of the details are shown as stored (`before`, `inherit`, `quota_bytes`), not translated | There are many and they change with the actions; the values are what people read | Assistant |
| Audit, Settings and Status are no longer tabs of the header but entries of the menu Manage; so are Computers and Permissions for administrators | Fewer buttons in the header (Q2 A) | Owner |
| The theme and language buttons and the sign-out button of a signed-in account are in the menu of the account (**replaced in 1.5.5 by [ADR 0026](./0026-theme-language-and-sign-out-back-in-the-header.md)**: they are in the header again) | Same | Owner |
| The window of the client on people's computers is not changed | It has a page of its own (WebView2); the request was about the pages of the servers | Assistant |

### What is decided

| # | Decision | Who decided |
|---|---|---|
| 1 | **The whole width of the window (Q1 A).** The header, the notice and the pages use the full width with a margin of `clamp(.75rem, 1.6vw, 2.5rem)` on each side. Tables and lists grow with the window. | Owner (full width); assistant (margin) |
| 2 | **What keeps a width of its own.** Forms at most 80 rem (two columns of fields), number fields at most 12 rem, a button in a grid of fields its own width, running text at most 120 characters a line, the user guide 84 rem in the middle of the window, the sign-in card as before. | Owner (forms and text keep a readable width, Q1 A); assistant (the widths) |
| 3 | **The header (Q2 A).** Explorer, Time Machine, Backups and (in a group) Servers stay tabs. Signed-in accounts get the menu **Manage** (icon of a grid) with Audit, Settings and Status, and for administrators Computers and Permissions; the menu's button is marked when the page is one of them. A signed-in account opens the menu of its account with its name: the theme (Dark theme / Light theme), EN / 中文 and Sign out. A visitor keeps the theme button, the language and Sign in in the header. The footer keeps its link to Status. **The menu of the account was replaced in 1.5.5 by [ADR 0026](./0026-theme-language-and-sign-out-back-in-the-header.md).** | Owner (grouping); assistant (icon, Status also in the footer, marking) |
| 4 | **Details of the audit log (Q3 A).** Under each event, on a line of its own across the whole table: one line per key, one per item of a list (`after`: one entry of the permissions per line). The event and its details light up together. The column Target names the kind of thing in the language of the page (Folder, Job, Recovery point, Share, Folder permissions, Local group ...) instead of `source` or `win_folder`; a kind without a text is shown as stored. A long target, such as a path, wraps. | Owner (layout); assistant (lighting, wrapping, names of 11 kinds) |
| 5 | **Text size (asked by the owner, like dash_go).** A button **Aa** in the header, also for visitors and on the sign-in page, opens the levels 50, 75, 90, 100 (default), 110, 125, 150, 175 and 200 %. dash_go stops at 150 %; 175 and 200 are added for 4K screens. The choice is kept by the browser (`localStorage` `tv-text-size`), applied before the page is painted (`theme-init.js`), and a stored value that is no level counts as the nearest one. It is not a Site setting. | Owner (the button); assistant (levels, storage) |
| 6 | **How text is scaled.** The root font size is `16px × --tv-text-scale`, which every size in `rem` follows; borders, radii and shadows stay in pixels. Not CSS `zoom`, which blurs charts and breaks their pointer (lesson of dash_go 0.4.3). Media queries do not follow the root font size, so from 125 % the header no longer sticks to the top on a window narrower than 1100 px or lower than 760 px. | Assistant |
| 7 | **Menus.** A button opens its list under it; a click outside, Escape or opening another page closes it; the first entry (or the ticked level) gets the focus. No library; `app.js`, without inline script (the pages keep their strict CSP). | Assistant |
| 8 | **Screens (Q4).** The pages were looked at in headless Edge and fixed until none was wider than the window: every page at 1920 × 1080 in English, light theme, 100 %; Explorer and Audit also in Chinese at 200 %; Explorer, Audit, Settings, Backups, a shared folder of the Permissions pages and the user guide at 3840 × 2160 in Chinese, dark theme, 150 %; Explorer and Audit at 3840 × 2160, 200 %. Not every page in every combination. | Owner (screens); assistant (the check) |
| 9 | **Version 1.5.4.** | Owner |

## Alternatives considered

- **A wider but limited page (Q1 B of the discussion, such as 1600 px).** Still empty sides on 4K; rejected by the owner.
- **Full width for tables only.** Mixed widths from page to page; rejected by the owner (Q1 C).
- **All buttons kept, labels only on wide screens, or icons only (Q2 B, C).** Rejected by the owner.
- **Details in a wider column or in a side panel (Q3 B, C).** Rejected by the owner.
- **CSS `zoom` for the text size.** See decision 6.
- **The text size in the menu of the account.** Visitors and the sign-in page would not have it, and on a 4K screen it is needed first.

## Consequences

- On 1920 and 4K screens the tables use the whole width; forms and text keep a size that reads well.
- The header has 4 or 5 tabs, a menu, the text size button and the name; Audit, Settings and Status are one click further away.
- At 200 % on a 1920 screen the Explorer and the Audit page (all seven columns) were checked to fit the window; the other pages were checked at 100 % there.
- Tests that read the old markup (a header chip as `<span>`, `<th>Duration</th>`, details as JSON with doubled backslashes) were changed to the new markup; what they check (pictures asked only for accounts that have one, durations shown, display paths shown and real folders hidden) did not change.

---

# 中文

## 状态

于 2026-12-23 在 1.5.4 中被接受。由项目负责人提出（"顶栏按钮太多、页面铺满屏幕、审计日志的详情看不清、微调所有页面，并加上 dash_go 那样的文字大小按钮"），并回答了 Q1 到 Q4；其余决定是助手在实现和检查过程中做出的，下面都已注明。

## 背景

到 1.5.3 为止，页面最宽 980 px（有表格时 1100 px）并居中，所以在 1920 px 的屏幕上两边各空出约 400 px，顶栏要在这个宽度里挤下 8 个标签、主题和语言按钮、姓名和退出按钮。审计页面把事件的详情以 JSON 放在最后一列，详情一长，这一列就变成窄窄的一条。使用 TimeVault 的人用的是 1920 × 1080 和 4K 屏幕。

## 决定

### 显示内容中不再包括或改变的部分

| 改变 | 原因 | 决定者 |
|---|---|---|
| 审计页面不再以 JSON 显示详情；API 仍按存储的原样给出 | 页面以分行的方式显示（决定 4）；程序读取 API | 负责人（Q3 A）；助手（API 不变） |
| 超过 3 行、或某个值超过 240 个字符的详情，折叠为第一行（截到 120 个字符）并显示行数；点一下展开 | 很长的详情（权限修改的列表）会把其他事件挤到很下面 | 负责人（超过 3 行，Q3 A）；助手（240 和 120 个字符） |
| 详情的键按存储的原样显示（`before`、`inherit`、`quota_bytes`），不翻译 | 键很多，而且随操作而变；人们读的是值 | 助手 |
| 审计、设置、状态不再是顶栏的标签，而是"管理"菜单中的项目；管理员的个人电脑和权限也一样 | 减少顶栏的按钮（Q2 A） | 负责人 |
| 已登录账号的主题、语言按钮和退出按钮放进账号菜单（**1.5.5 起由 [ADR 0026](./0026-theme-language-and-sign-out-back-in-the-header.md) 取代**：它们回到了顶栏） | 同上 | 负责人 |
| 个人电脑上客户端的窗口不变 | 它有自己的页面（WebView2）；这次要求的是服务器的页面 | 助手 |

### 决定的内容

| # | 决定 | 决定者 |
|---|---|---|
| 1 | **使用窗口的全部宽度（Q1 A）。** 顶栏、提示栏和页面占满宽度，两侧边距为 `clamp(.75rem, 1.6vw, 2.5rem)`。表格和列表随窗口变宽。 | 负责人（全宽）；助手（边距） |
| 2 | **保留自身宽度的部分。** 表单最宽 80 rem（两列字段），数字字段最宽 12 rem，字段网格中的按钮保持自身宽度，正文每行最多 120 个字符，用户手册 84 rem 并居中，登录卡片不变。 | 负责人（表单和文字保持易读的宽度，Q1 A）；助手（具体宽度） |
| 3 | **顶栏（Q2 A）。** 文件浏览、时间机器、备份以及（服务器组中的）服务器仍是标签。已登录账号有**管理**菜单（网格图标），里面是审计、设置和状态，管理员还有个人电脑和权限；当前页面在菜单中时，菜单按钮会高亮。已登录账号点自己的姓名打开账号菜单：主题（深色主题 / 浅色主题）、EN / 中文 和退出登录。访客在顶栏中仍直接看到主题按钮、语言和登录。页脚保留指向状态页的链接。**账号菜单在 1.5.5 中由 [ADR 0026](./0026-theme-language-and-sign-out-back-in-the-header.md) 取代。** | 负责人（分组）；助手（图标、页脚也保留状态、高亮） |
| 4 | **审计日志的详情（Q3 A）。** 显示在每个事件下面单独的一行，横跨整个表格：每个键一行，列表的每一项一行（`after`：每个权限条目一行）。事件和它的详情一起高亮。"对象"列用页面的语言写出对象的种类（文件夹、任务、恢复点、共享、文件夹权限、本机组 ……），不再显示 `source` 或 `win_folder`；没有文字的种类按存储的原样显示。较长的对象（例如路径）会换行。 | 负责人（布局）；助手（高亮、换行、11 种对象的名称） |
| 5 | **文字大小（负责人要求，参照 dash_go）。** 顶栏中的 **Aa** 按钮（访客和登录页也有）打开这些级别：50、75、90、100（默认）、110、125、150、175 和 200%。dash_go 到 150% 为止；为 4K 屏幕增加了 175 和 200。选择由浏览器保存（`localStorage` `tv-text-size`），在页面绘制之前应用（`theme-init.js`）；保存的值如果不是某个级别，就按最接近的级别处理。它不是站点设置。 | 负责人（按钮）；助手（级别、保存方式） |
| 6 | **文字如何缩放。** 根字号为 `16px × --tv-text-scale`，所有以 `rem` 为单位的尺寸都随之变化；边框、圆角和阴影仍用像素。不用 CSS `zoom`，它会让图表模糊并使指针失灵（dash_go 0.4.3 的经验）。媒体查询不跟随根字号，所以从 125% 起，在宽度小于 1100 px 或高度小于 760 px 的窗口中，顶栏不再固定在顶部。 | 助手 |
| 7 | **菜单。** 按钮在其下方打开列表；点在外面、按 Escape 或打开另一个页面时关闭；第一个项目（或已勾选的级别）获得焦点。不用任何库；写在 `app.js` 中，没有内联脚本（页面仍保持严格的 CSP）。 | 助手 |
| 8 | **屏幕（Q4）。** 在无界面的 Edge 中查看并修正到没有任何页面比窗口宽：每个页面在 1920 × 1080、英文、浅色主题、100% 下；文件浏览和审计另在中文 200% 下；文件浏览、审计、设置、备份、权限页面的一个共享文件夹和用户手册在 3840 × 2160、中文、深色主题、150% 下；文件浏览和审计在 3840 × 2160、200% 下。并非每个页面的每种组合都看过。 | 负责人（屏幕）；助手（检查） |
| 9 | **版本 1.5.4。** | 负责人 |

## 考虑过的其他方案

- **更宽但有上限的页面（讨论中的 Q1 B，例如 1600 px）。** 在 4K 屏幕上两边仍然空白；负责人否决。
- **只有表格页面铺满。** 各页面宽度不一；负责人否决（Q1 C）。
- **保留所有按钮，只在宽屏显示文字，或只显示图标（Q2 B、C）。** 负责人否决。
- **把详情放在更宽的列或侧边面板中（Q3 B、C）。** 负责人否决。
- **用 CSS `zoom` 实现文字大小。** 见决定 6。
- **把文字大小放进账号菜单。** 访客和登录页就没有了，而在 4K 屏幕上最先需要的就是它。

## 影响

- 在 1920 和 4K 屏幕上，表格使用全部宽度；表单和文字保持易读的尺寸。
- 顶栏有 4 到 5 个标签、一个菜单、文字大小按钮和姓名；审计、设置和状态要多点一下。
- 在 1920 屏幕上用 200% 时，检查了文件浏览和审计页面（七列全部可见）都放得下；其他页面在该屏幕上只按 100% 检查过。
- 读取旧标记的测试（顶栏的头像标签是 `<span>`、`<th>Duration</th>`、详情是反斜杠加倍的 JSON）已改为新的标记；它们检查的内容（只为有头像的账号请求头像、显示耗时、显示显示文件夹而隐藏真实文件夹）没有改变。
