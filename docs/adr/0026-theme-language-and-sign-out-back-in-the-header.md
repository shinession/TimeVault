# English

## Status

Accepted for 1.5.5 (2026-12-23). The project owner asked for it: the theme, the language and the sign-out button, which 1.5.4 had put into the menu that opened with the name, should be in the header again, because the header is wide enough since the pages use the whole window. It replaces that part of [ADR 0025](./0025-full-width-header-menus-text-size-audit-details.md); the rest of ADR 0025 stays. The other decisions are the assistant's and are marked so.

## Context

ADR 0025 grouped the buttons of the header while the pages also became as wide as the window. With the whole width there is room for the buttons people use, and a menu costs a click each time.

With the buttons back, the header of a signed-in account in a group of servers needs about 1006 px at 100 % (English, without the name). A text size of 200 % doubles that, so at 1920 px it was 82 px wider than the window. The steps by which the header gave way were media queries in pixels (labels hidden from 1000 px down), which do not follow the text size.

## Decision

### What is left out or changed in what is shown

| Change | Why | Who decided |
|---|---|---|
| The name of the account no longer opens a menu; it shows who is signed in, with the ID as its tooltip | Nothing is left for the menu | Assistant |
| The header hides the name (the picture stays) up to 70 rem of its width, the word TimeVault between 59.9 and 66 rem, and the labels of the tabs up to 59.9 rem; up to 44.5 rem the tabs get a line of their own. 1 rem is 16 px at 100 % and 32 px at 200 % | Otherwise the buttons leave the window | Assistant |

At 100 % the name is now hidden up to 1120 px and the labels up to 958 px (both 1000 px before). At 200 % on a 1920 screen the labels stay, and the name and the word TimeVault are hidden.

### What is decided

| # | Decision | Who decided |
|---|---|---|
| 1 | **The theme button, EN / 中文 and Sign out are in the header for signed-in accounts,** in the order Aa, theme, language, name, Sign out. The menu of the account is gone. Visitors see the same buttons with Sign in instead. | Owner (the buttons); assistant (the order, as before 1.5.4) |
| 2 | **Sign out is an icon with a tooltip,** as before 1.5.4, not a button with a word. | Assistant |
| 3 | **The menu Manage and the button Aa stay as they are.** The owner named only the three buttons. | Assistant |
| 4 | **The header gives way by container queries in `rem`,** which follow the text size; the media queries for the header are gone, except that it still scrolls away up to 640 px. The limits were measured in headless Edge. | Assistant |
| 5 | **At 175 and 200 % the header scrolls away up to 1360 px** (1100 px before, still so from 125 %), because it can have two lines there. | Assistant |
| 6 | **Version 1.5.5.** | Owner |

## Alternatives considered

- **Keep the menu and show the buttons too.** The same buttons twice.
- **Pixel limits per text size.** Nine sizes with four limits each; container queries say it once.
- **Let the header always break into two lines.** It would cover twice the height on a 1920 screen at 200 %.

## Consequences

- The theme, the language and signing out are one click away again.
- A browser needs container queries (Edge and Chrome 105, Firefox 110, Safari 16 or newer). An older one shows the header without the steps, so it can be wider than a narrow window.

---

# 中文

## 状态

于 2026-12-23 在 1.5.5 中被接受。由项目负责人提出：1.5.4 把主题、语言和退出按钮放进了点姓名打开的菜单，现在页面使用整个窗口，顶栏的位置足够，应把它们放回顶栏。本决策取代 [ADR 0025](./0025-full-width-header-menus-text-size-audit-details.md) 的这一部分，ADR 0025 的其余部分不变。其他决定由助手做出，下面都已注明。

## 背景

ADR 0025 在页面变成与窗口同宽的同时，也把顶栏的按钮分了组。有了全部宽度，常用的按钮放得下，而菜单每次都要多点一下。

按钮放回来后，服务器组中已登录账号的顶栏在 100% 下约需 1006 px（英文，不含姓名）。200% 的文字大小会使它加倍，所以在 1920 px 下比窗口宽 82 px。顶栏原来的收缩方式是以像素为单位的媒体查询（1000 px 及以下隐藏标签文字），不跟随文字大小。

## 决策

### 显示内容中去掉或改变的部分

| 改变 | 原因 | 决定者 |
|---|---|---|
| 账号的姓名不再打开菜单；它显示当前登录的是谁，工号在悬停提示中 | 菜单里已经没有内容 | 助手 |
| 顶栏宽度在 70 rem 及以下时隐藏姓名（保留头像），在 59.9 到 66 rem 之间隐藏 TimeVault 字样，在 59.9 rem 及以下隐藏标签文字；在 44.5 rem 及以下标签单独占一行。1 rem 在 100% 时是 16 px，在 200% 时是 32 px | 否则按钮会超出窗口 | 助手 |

在 100% 下，姓名现在从 1120 px 起隐藏，标签文字从 958 px 起隐藏（以前都是 1000 px）。在 1920 屏幕的 200% 下，标签文字保留，姓名和 TimeVault 字样隐藏。

### 决定了什么

| # | 决定 | 决定者 |
|---|---|---|
| 1 | **已登录账号的主题按钮、EN / 中文 和退出登录都在顶栏上，** 顺序为 Aa、主题、语言、姓名、退出登录。账号菜单取消。访客看到同样的按钮，只是最后是登录。 | 负责人（按钮）；助手（顺序，与 1.5.4 之前相同） |
| 2 | **退出登录是带悬停提示的图标，** 与 1.5.4 之前相同，不是带文字的按钮。 | 助手 |
| 3 | **"管理"菜单和 Aa 按钮保持不变。** 负责人只提到了这三个按钮。 | 助手 |
| 4 | **顶栏用以 `rem` 为单位的容器查询来收缩，** 它跟随文字大小；顶栏的媒体查询已去掉，只保留在 640 px 及以下随页面滚走。界限是在无界面的 Edge 中测量得出的。 | 助手 |
| 5 | **在 175% 和 200% 下，窗口宽度在 1360 px 及以下时顶栏随页面滚走**（以前是 1100 px，从 125% 起仍是如此），因为那里顶栏可能有两行。 | 助手 |
| 6 | **版本 1.5.5。** | 负责人 |

## 考虑过的其他方案

- **保留菜单，同时也显示按钮。** 同样的按钮出现两次。
- **为每个文字大小写像素界限。** 九个级别，每个四个界限；容器查询只需写一次。
- **让顶栏总是可以换成两行。** 在 1920 屏幕的 200% 下会占用两倍的高度。

## 后果

- 主题、语言和退出登录又只需点一下。
- 浏览器需要支持容器查询（Edge 和 Chrome 105、Firefox 110、Safari 16 或更新）。更旧的浏览器显示的顶栏不会分级收缩，所以在较窄的窗口中可能比窗口宽。
