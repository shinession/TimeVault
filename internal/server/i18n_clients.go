package server

// The texts of the computers of people (docs/client-plan.md): the page of the administrators (web/templates/clients.html) and
// what it tells.
func init() {
	for lang, texts := range map[string]map[string]string{"en": clientsEN, "zh": clientsZH} {
		for key, text := range texts {
			messages[lang][key] = text
		}
	}
}

var clientsEN = map[string]string{
	"nav.clients":             "Computers",
	"clients.title":           "Computers of people",
	"clients.intro":           "The computers that people back up to the servers of this group with the TimeVault client, and the accounts that may do so. An account is allowed one by one, with a limit of space for all of its computers together.",
	"clients.computers":       "Computers",
	"clients.computer":        "Computer",
	"clients.owner":           "Person",
	"clients.host":            "Kept by",
	"clients.used":            "Space used",
	"clients.none":            "No computer is backed up yet.",
	"clients.private":         "The folders of a computer are its owner's: administrators see its state and its space, not its files, unless the owner gives them access to a folder.",
	"clients.accounts":        "Allowed accounts",
	"clients.accounts_intro":  "Only these accounts can sign in with the client and back up their computers.",
	"clients.computers_count": "Computers",
	"clients.quota":           "Limit",
	"clients.allowed_by":      "Allowed by",
	"clients.remove":          "Take away",
	"clients.remove_hint":     "The account can no longer sign in with the client; its computers and their backups stay.",
	"clients.no_accounts":     "No account is allowed yet.",
	"clients.employee_id":     "Employee ID",
	"clients.quota_gib":       "Limit of space (GiB)",
	"clients.allow":           "Allow or change",
	"clients.allow_hint":      "An account that is allowed already keeps its limit when the field is left empty; a new one gets the limit shown.",

	"clients.share":         "Share",
	"clients.share_n":       "Shared (%d)",
	"clients.share_title":   "Who may see this folder",
	"clients.share_intro":   "The folders of your computer are yours: nobody else sees them, administrators included, unless you name them here. You can take it back at any time.",
	"clients.share_nobody":  "Only you see this folder.",
	"clients.share_hint":    "Back up includes Browse, so list a person once. An administrator is listed here like everybody else.",
	"clients.share_browse":  "See the files, their names, sizes and history, and the current files while the computer is connected. No restore.",
	"clients.share_backup":  "Everything in Browse, and back up now, verify, stop jobs, and restore; a restore always writes to your computer.",
	"clients.share_back":    "Back to the backups",
	"clients.share_full":    "Full control of a folder of a computer is its owner's alone.",
	"clients.share_guest":   "A folder of a computer is not shown to people who are not signed in.",
	"clients.restore_owner": "Restores of this folder write to its owner's computer, so only the owner and people with Back up can start them.",

	"flash.share_saved":            "Saved who may see this folder.",
	"flash.client_account_saved":   "The account was saved.",
	"flash.client_account_removed": "The account was taken away. Its computers and their backups stay.",
	"auditaction.client.account":   "Account for computers changed",
	"errors.client_offline":        "The computer is not connected now, so its current files cannot be shown: its history is in the Time Machine.",
}

var clientsZH = map[string]string{
	"nav.clients":             "个人电脑",
	"clients.title":           "个人电脑",
	"clients.intro":           "人们用 TimeVault 客户端备份到本组服务器的电脑，以及可以这样做的账号。账号需要逐个开通，每个账号的所有电脑合计有一个空间上限。",
	"clients.computers":       "电脑",
	"clients.computer":        "电脑",
	"clients.owner":           "使用人",
	"clients.host":            "保存于",
	"clients.used":            "已用空间",
	"clients.none":            "还没有备份任何电脑。",
	"clients.private":         "电脑的文件夹属于它的所有者：管理员只能看到它的状态和占用的空间，看不到文件，除非所有者为某个文件夹授权。",
	"clients.accounts":        "已开通的账号",
	"clients.accounts_intro":  "只有这些账号可以用客户端登录并备份自己的电脑。",
	"clients.computers_count": "电脑数",
	"clients.quota":           "上限",
	"clients.allowed_by":      "开通人",
	"clients.remove":          "取消开通",
	"clients.remove_hint":     "该账号将无法再用客户端登录；它的电脑及其备份保留。",
	"clients.no_accounts":     "还没有开通任何账号。",
	"clients.employee_id":     "工号",
	"clients.quota_gib":       "空间上限（GiB）",
	"clients.allow":           "开通或修改",
	"clients.allow_hint":      "已开通的账号在此项留空时保持原有上限；新账号使用显示的上限。",

	"clients.share":         "共享",
	"clients.share_n":       "已共享（%d）",
	"clients.share_title":   "谁可以看到这个文件夹",
	"clients.share_intro":   "你电脑上的文件夹属于你自己：除非你在这里写明，否则任何人（包括管理员）都看不到。你可以随时收回。",
	"clients.share_nobody":  "只有你能看到这个文件夹。",
	"clients.share_hint":    "“备份”包含“浏览”，所以每个人只需列一次。管理员在这里和其他人一样，需要单独列出。",
	"clients.share_browse":  "查看文件及其名称、大小和历史；电脑在线时还能看到当前文件。不能恢复。",
	"clients.share_backup":  "包含“浏览”的全部权限，并可立即备份、校验、停止任务和恢复；恢复始终写到你的电脑上。",
	"clients.share_back":    "返回备份页",
	"clients.share_full":    "电脑文件夹的完全控制权只属于它的所有者。",
	"clients.share_guest":   "电脑的文件夹不会显示给未登录的人。",
	"clients.restore_owner": "从这个文件夹恢复会写到它所有者的电脑上，所以只有所有者和拥有“备份”权限的人可以发起。",

	"flash.share_saved":            "已保存谁可以看到这个文件夹。",
	"flash.client_account_saved":   "账号已保存。",
	"flash.client_account_removed": "已取消该账号的开通。它的电脑及其备份保留。",
	"auditaction.client.account":   "修改电脑备份账号",
	"errors.client_offline":        "这台电脑现在没有连接，所以无法显示它上面的当前文件：它的历史在时光机中。",
}
