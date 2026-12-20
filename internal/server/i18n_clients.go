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

	"flash.client_account_saved":   "The account was saved.",
	"flash.client_account_removed": "The account was taken away. Its computers and their backups stay.",
	"auditaction.client.account":   "Account for computers changed",
	"errors.client_live":           "The current files of a computer are not shown here yet, only the history of its folders: open it in the Time Machine.",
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

	"flash.client_account_saved":   "账号已保存。",
	"flash.client_account_removed": "已取消该账号的开通。它的电脑及其备份保留。",
	"auditaction.client.account":   "修改电脑备份账号",
	"errors.client_live":           "这里还不显示电脑上的当前文件，只显示其文件夹的历史：请在时光机中打开。",
}
