package server

// The texts of the header of 1.5.4 (ADR 0025): the menu Manage, the text size button, the menu of the account, and the
// details and targets of the audit log.
func init() {
	for lang, texts := range map[string]map[string]string{"en": layoutEN, "zh": layoutZH} {
		for key, text := range texts {
			messages[lang][key] = text
		}
	}
}

var layoutEN = map[string]string{
	"nav.manage":       "Manage",
	"textsize.label":   "Text size",
	"textsize.default": "%d%% (default)",
	"account.menu":     "Your account",
	"theme.to_dark":    "Dark theme",
	"theme.to_light":   "Light theme",

	"tour.manage.title":   "Manage",
	"tour.manage.text":    "The pages you open less often: Audit, Settings and Status, and for administrators the computers of people and the shares and permissions of the server.",
	"tour.textsize.title": "Text size",
	"tour.textsize.text":  "Makes all text of the pages smaller or larger, from 50 % to 200 %, for a large or a high-resolution screen. This browser remembers your choice.",

	"audit.lines":             "%d lines",
	"audit.target.source":     "Folder",
	"audit.target.job":        "Job",
	"audit.target.point":      "Recovery point",
	"audit.target.site":       "Site settings",
	"audit.target.account":    "Account",
	"audit.target.app":        "Program",
	"audit.target.repository": "Backup storage",
	"audit.target.user":       "Account",
	"audit.target.win_share":  "Share",
	"audit.target.win_folder": "Folder permissions",
	"audit.target.win_group":  "Local group",
}

var layoutZH = map[string]string{
	"nav.manage":       "管理",
	"textsize.label":   "文字大小",
	"textsize.default": "%d%%（默认）",
	"account.menu":     "你的账号",
	"theme.to_dark":    "深色主题",
	"theme.to_light":   "浅色主题",

	"tour.manage.title":   "管理",
	"tour.manage.text":    "不常打开的页面：审计、设置和状态；管理员还有个人电脑以及服务器的共享与权限。",
	"tour.textsize.title": "文字大小",
	"tour.textsize.text":  "把页面上所有文字调小或调大，从 50% 到 200%，适合大屏或高分辨率屏幕。这个浏览器会记住你的选择。",

	"audit.lines":             "%d 行",
	"audit.target.source":     "文件夹",
	"audit.target.job":        "任务",
	"audit.target.point":      "恢复点",
	"audit.target.site":       "站点设置",
	"audit.target.account":    "账号",
	"audit.target.app":        "程序",
	"audit.target.repository": "备份存储",
	"audit.target.user":       "账号",
	"audit.target.win_share":  "共享",
	"audit.target.win_folder": "文件夹权限",
	"audit.target.win_group":  "本机组",
}
