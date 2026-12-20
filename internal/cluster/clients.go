package cluster

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"timevault/internal/db"
)

// The clients on people's computers (version 3 of the register, docs/client-plan.md). A client is a row of the register
// like a server, with a schema of its own that its host keeps for it. It holds no database password: its host does
// everything in the register for it, with the functions below.

const (
	// PCContract is the read contract that the row of a client reports: its folders are private to the person whose
	// computer it is, and being an administrator gives nothing. Servers up to 1.3.0 know Contract only, so they show the row
	// as "version not compatible" and do not read it. The register refuses a client row with a contract below 2.
	PCContract = 2
	// DefaultQuota is the space an allowed account may use with all of its computers together, unless an administrator
	// gives it another limit.
	DefaultQuota int64 = 200 << 30

	// StorageServer: the content of a client is in a repository folder of its host, for that client alone.
	StorageServer = "server"
	// StorageFolder: the content is in a shared folder or NAS that the client writes and reads itself; the host keeps the
	// catalog only.
	StorageFolder = "folder"

	// pcSchemaPrefix starts the schema of every client.
	pcSchemaPrefix = "tv_pc_"
	// pcNameMax leaves room in a name for "-2" to "-99" when the name made from the computer is taken.
	pcNameMax   = 28
	pcNameTries = 99
	// tokenUseEvery is how often the time a sign-in was last used is written; a client asks every 10 to 20 seconds.
	tokenUseEvery = time.Minute
)

// Errors of the clients.
var (
	// ErrRegisterTooOld: the register is older than version 3, which has the clients, and has to be upgraded ("timevault-server cluster upgrade").
	ErrRegisterTooOld = errors.New("cluster: the register does not have the clients of version 3 yet: run \"timevault-server cluster upgrade\"")
	// ErrUnknownPC: the register has no client of that name (or that computer).
	ErrUnknownPC = errors.New("cluster: no such client")
	// ErrNotAllowed: the account is not among the accounts that may use a client.
	ErrNotAllowed = errors.New("cluster: that account may not use a client")
	// ErrMachineTaken: another client is registered for that computer.
	ErrMachineTaken = errors.New("cluster: that computer is already registered as a client")
	// ErrNotOwner: the client belongs to another account.
	ErrNotOwner = errors.New("cluster: that client belongs to another account")
	// ErrUnknownToken: the sign-in is not known, or it has ended.
	ErrUnknownToken = errors.New("cluster: that sign-in is not known")
)

// PC is a client of the register: timevault.exe on the computer of a person (kind 'client'). The name Client is taken by the
// caller of the server-to-server API (peer.go), so the clients are PCs in this package, as their schemas are tv_pc_<name>.
type PC struct {
	// Server holds the columns that a client shares with a server. Contract is PCContract or higher; RepositoryRoot is
	// the repository folder of the client on its host (empty with StorageFolder), RestoreRoot the restore folder on the
	// person's computer.
	Server
	// Host is the name of the server that keeps the client.
	Host string
	// Owner is the employee ID of the person whose computer it is, OwnerName the name shown for that person.
	Owner, OwnerName string
	// Computer is the name of the computer as the client reports it; Machine the SHA-256 of the id of the computer (see
	// MachineHash).
	Computer, Machine string
	// Storage is StorageServer or StorageFolder; StoragePath is the shared folder with StorageFolder.
	Storage, StoragePath string
	// UsedBytes is the space the client uses, as its host last reported it.
	UsedBytes int64
}

// State is how the client looks: waiting before its host has reported for it, then online or offline. A client is
// online while it asks its host, which reports for it.
func (c PC) State() State {
	switch {
	case c.LastSeen == nil:
		return StateWaiting
	case c.SeenAgo > OnlineWithin:
		return StateOffline
	}
	return StateOnline
}

// NewPC is what a host knows of a computer that signs in for the first time.
type NewPC struct {
	Host, Owner, OwnerName string
	Computer, Machine      string
	Storage, StoragePath   string
	// By says who registered the client, for registered_by.
	By string
}

// PCReport is what a host reports for one of its clients.
type PCReport struct {
	// Version is the version of the program on the computer.
	Version string
	// Computer is the name of the computer, when it changed; empty keeps the one that is registered.
	Computer                                  string
	RepositoryID, RepositoryRoot, RestoreRoot string
	// UsedBytes replaces the space the client uses; nil keeps it. The host adds what it stores as it stores it
	// (AddPCUsage), so a report that does not count it again leaves it alone.
	UsedBytes *int64
}

// Account is an account that may use a client.
type Account struct {
	Owner, OwnerName string
	// QuotaBytes is the space the account may use with all of its computers together.
	QuotaBytes int64
	AllowedAt  time.Time
	AllowedBy  string
	// UsedBytes is the space its clients use together, as their hosts last reported; Clients is how many it has.
	UsedBytes int64
	Clients   int
}

// Token is a sign-in of a client. Only its SHA-256 is in the register.
type Token struct {
	PC, Owner, Computer string
	CreatedAt           time.Time
	LastUsedAt          *time.Time
}

var machinePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidMachine checks the id of a computer as the register keeps it: a SHA-256 in lower-case hex (MachineHash).
func ValidMachine(machine string) error {
	if !machinePattern.MatchString(machine) {
		return errors.New("cluster: the id of the computer must be a SHA-256 in lower-case hex (MachineHash)")
	}
	return nil
}

// MachineHash is what the register keeps of the id of a computer (on Windows, MachineGuid): enough to recognise the
// computer, nothing more.
func MachineHash(id string) string {
	sum := sha256.Sum256([]byte("timevault-machine\x00" + strings.ToLower(strings.TrimSpace(id))))
	return hex.EncodeToString(sum[:])
}

// PCName makes the name of a client from the name of its computer: lower case, letters, digits, hyphens and
// underscores, at most pcNameMax characters. A computer without a usable name is "pc".
func PCName(computer string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(computer)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-_")
	if len(name) > pcNameMax {
		name = strings.TrimRight(name[:pcNameMax], "-_")
	}
	if name == "" {
		return "pc"
	}
	return name
}

// pcSchema is the schema of the client called name.
func pcSchema(name string) string {
	return pcSchemaPrefix + strings.ReplaceAll(name, "-", "_")
}

// cleanText checks a text that a person or a computer gave and returns it without the spaces around it. A control character
// is refused before the spaces are cut, so that a line break at the end is refused and not cut off; then the text must not
// be longer than max bytes, nor empty when it is required.
func cleanText(what, s string, required bool, max int) (string, error) {
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("cluster: the %s holds a control character", what)
	}
	s = strings.TrimSpace(s)
	switch {
	case required && s == "":
		return "", fmt.Errorf("cluster: the %s is missing", what)
	case len(s) > max:
		return "", fmt.Errorf("cluster: the %s is longer than %d bytes", what, max)
	}
	return s, nil
}

func (r *Registry) tableOf(name string) string { return pgx.Identifier{r.schema, name}.Sanitize() }

const pcColumns = `, host, owner, owner_name, computer, machine, storage, storage_path, used_bytes`

func (r *Registry) selectPC() string { return r.selectServer() + pcColumns }

func scanPC(row pgx.Row) (PC, error) {
	var c PC
	var ago *float64
	dest := append(serverFields(&c.Server, &ago), &c.Host, &c.Owner, &c.OwnerName, &c.Computer, &c.Machine, &c.Storage,
		&c.StoragePath, &c.UsedBytes)
	if err := row.Scan(dest...); err != nil {
		return PC{}, err
	}
	c.setSeenAgo(ago)
	return c, nil
}

func (r *Registry) needClients() error {
	if !r.clients.Load() {
		return ErrRegisterTooOld
	}
	return nil
}

func uniqueViolation(err error) (constraint string, ok bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName, true
	}
	return "", false
}

// AddPC registers a computer that signs in for the first time. Its name is made from the name of the computer
// (PCName), with "-2", "-3" and so on when the name or its schema is taken; its schema is tv_pc_<name>. The host must be
// a server of the register and the owner an allowed account. The schema itself is made by the host.
func (r *Registry) AddPC(ctx context.Context, nc NewPC) (PC, error) {
	if err := r.needClients(); err != nil {
		return PC{}, err
	}
	if nc.Storage == "" {
		nc.Storage = StorageServer
	}
	if err := ValidName(nc.Host); err != nil {
		return PC{}, err
	}
	for _, f := range []struct {
		what     string
		s        *string
		required bool
		max      int
	}{{"employee ID", &nc.Owner, true, 128}, {"name of the person", &nc.OwnerName, false, 256}, {"name of the computer", &nc.Computer, true, 255},
		{"shared folder", &nc.StoragePath, nc.Storage == StorageFolder, 1024}, {"registered by", &nc.By, false, 256}} {
		v, err := cleanText(f.what, *f.s, f.required, f.max)
		if err != nil {
			return PC{}, err
		}
		*f.s = v
	}
	switch {
	case ValidMachine(nc.Machine) != nil:
		return PC{}, ValidMachine(nc.Machine)
	case nc.Storage != StorageServer && nc.Storage != StorageFolder:
		return PC{}, fmt.Errorf("cluster: %q is not a kind of storage", nc.Storage)
	case nc.Storage == StorageServer && nc.StoragePath != "":
		return PC{}, errors.New("cluster: a client whose content is on its host has no shared folder")
	}

	base := PCName(nc.Computer)
	for i := 1; i <= pcNameTries; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		schema := pcSchema(name)
		if err := db.ValidSchemaName(schema); err != nil {
			return PC{}, err
		}
		tag, err := r.pool.Exec(ctx, `INSERT INTO `+r.table()+`
			    (name, schema, contract, registered_by, kind, host, owner, owner_name, computer, machine, storage, storage_path)
			SELECT $1, $2, $3, $4, 'client', h.name, a.owner, coalesce(nullif($7, ''), a.owner_name), $8, $9, $10, $11
			  FROM `+r.table()+` h, `+r.tableOf("client_accounts")+` a
			 WHERE h.name = $5 AND h.kind = 'server' AND a.owner = $6`,
			name, schema, PCContract, nc.By, nc.Host, nc.Owner, nc.OwnerName, nc.Computer, nc.Machine, nc.Storage, nc.StoragePath)
		if constraint, ok := uniqueViolation(err); ok {
			if constraint == "servers_machine_uq" {
				return PC{}, ErrMachineTaken
			}
			continue // the name or the schema is taken: try the next name
		}
		if err != nil {
			return PC{}, fmt.Errorf("cluster: register the client %s: %w", name, err)
		}
		if tag.RowsAffected() == 0 {
			return PC{}, r.whyNotAdded(ctx, nc)
		}
		return r.PC(ctx, name)
	}
	return PC{}, fmt.Errorf("cluster: no free name for the computer %q (tried %s to %s-%d)", nc.Computer, base, base, pcNameTries)
}

// whyNotAdded says why AddPC inserted nothing: the host is not a server of the register, or the owner is not allowed.
func (r *Registry) whyNotAdded(ctx context.Context, nc NewPC) error {
	var host bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+r.table()+` WHERE name = $1 AND kind = 'server')`, nc.Host).Scan(&host); err != nil {
		return fmt.Errorf("cluster: look for the host %s: %w", nc.Host, err)
	}
	if !host {
		return fmt.Errorf("%w (%s)", ErrUnknownServer, nc.Host)
	}
	return ErrNotAllowed
}

// PC returns the client called name.
func (r *Registry) PC(ctx context.Context, name string) (PC, error) {
	return r.onePC(ctx, `name = $1`, name)
}

// PCOfMachine returns the client of a computer, by its MachineHash.
func (r *Registry) PCOfMachine(ctx context.Context, machine string) (PC, error) {
	return r.onePC(ctx, `machine = $1`, machine)
}

func (r *Registry) onePC(ctx context.Context, cond string, arg any) (PC, error) {
	if err := r.needClients(); err != nil {
		return PC{}, err
	}
	c, err := scanPC(r.pool.QueryRow(ctx, `SELECT `+r.selectPC()+` FROM `+r.table()+` WHERE kind = 'client' AND `+cond, arg))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return PC{}, ErrUnknownPC
	case err != nil:
		return PC{}, fmt.Errorf("cluster: read a client: %w", err)
	}
	return c, nil
}

// Clients lists the clients by name: those of owner, or all of them when owner is empty.
func (r *Registry) PCs(ctx context.Context, owner string) ([]PC, error) {
	if err := r.needClients(); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT `+r.selectPC()+` FROM `+r.table()+`
		WHERE kind = 'client' AND ($1 = '' OR owner = $1) ORDER BY name`, owner)
	if err != nil {
		return nil, fmt.Errorf("cluster: list the clients: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PC, error) { return scanPC(row) })
	if err != nil {
		return nil, fmt.Errorf("cluster: list the clients: %w", err)
	}
	return out, nil
}

// PCHeartbeat records that a client is there and what its host reports for it, and says whether the client is in the
// register. The time is the clock of the database.
func (r *Registry) PCHeartbeat(ctx context.Context, name string, rep PCReport) (bool, error) {
	if err := r.needClients(); err != nil {
		return false, err
	}
	if rep.UsedBytes != nil && *rep.UsedBytes < 0 {
		return false, errors.New("cluster: the space a client uses cannot be negative")
	}
	computer, err := cleanText("name of the computer", rep.Computer, false, 255)
	if err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE `+r.table()+`
		SET version = $2, contract = $3, computer = coalesce(nullif($4, ''), computer), repository_id = $5, repository_root = $6,
		    restore_root = $7, used_bytes = coalesce($8, used_bytes), last_seen = now()
		WHERE name = $1 AND kind = 'client'`,
		name, rep.Version, PCContract, computer, rep.RepositoryID, rep.RepositoryRoot, rep.RestoreRoot, rep.UsedBytes)
	if err != nil {
		return false, fmt.Errorf("cluster: report for the client %s: %w", name, err)
	}
	return tag.RowsAffected() > 0, nil
}

// TouchPC records that a client is there now, and nothing else: while it runs a long job it does not report anything new.
func (r *Registry) TouchPC(ctx context.Context, name string) error {
	if err := r.needClients(); err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, `UPDATE `+r.table()+` SET last_seen = now() WHERE name = $1 AND kind = 'client'`, name); err != nil {
		return fmt.Errorf("cluster: report for the client %s: %w", name, err)
	}
	return nil
}

// SetPCUsage replaces the space a client uses, after its host counted it. It says nothing about whether the client is there.
func (r *Registry) SetPCUsage(ctx context.Context, name string, used int64) error {
	if err := r.needClients(); err != nil {
		return err
	}
	if used < 0 {
		return errors.New("cluster: the space a client uses cannot be negative")
	}
	tag, err := r.pool.Exec(ctx, `UPDATE `+r.table()+` SET used_bytes = $2 WHERE name = $1 AND kind = 'client'`, name, used)
	if err != nil {
		return fmt.Errorf("cluster: count the space of the client %s: %w", name, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownPC
	}
	return nil
}

// AllowAccount lets an account use a client, or changes the account when it is allowed already. quota is the space it may
// use with all of its computers together; 0 means DefaultQuota for a new account and no change for one that is allowed.
func (r *Registry) AllowAccount(ctx context.Context, owner, ownerName string, quota int64, by string) (Account, error) {
	if err := r.needClients(); err != nil {
		return Account{}, err
	}
	owner, err := cleanText("employee ID", owner, true, 128)
	if err != nil {
		return Account{}, err
	}
	if ownerName, err = cleanText("name of the person", ownerName, false, 256); err != nil {
		return Account{}, err
	}
	if quota < 0 {
		return Account{}, errors.New("cluster: the limit of space cannot be negative")
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO `+r.tableOf("client_accounts")+` AS a (owner, owner_name, quota_bytes, allowed_by)
		VALUES ($1, $2, CASE WHEN $3::bigint > 0 THEN $3::bigint ELSE $4::bigint END, $5)
		ON CONFLICT (owner) DO UPDATE
		   SET owner_name = coalesce(nullif(EXCLUDED.owner_name, ''), a.owner_name),
		       quota_bytes = CASE WHEN $3::bigint > 0 THEN $3::bigint ELSE a.quota_bytes END`,
		owner, ownerName, quota, DefaultQuota, by)
	if err != nil {
		return Account{}, fmt.Errorf("cluster: allow the account %s: %w", owner, err)
	}
	return r.Account(ctx, owner)
}

// DisallowAccount takes an account out of the allowed ones and says whether it was there. Its sign-ins end at once; its
// clients stay in the register with their history, and cannot sign in until the account is allowed again.
func (r *Registry) DisallowAccount(ctx context.Context, owner string) (bool, error) {
	if err := r.needClients(); err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM `+r.tableOf("client_accounts")+` WHERE owner = $1`, strings.TrimSpace(owner))
	if err != nil {
		return false, fmt.Errorf("cluster: disallow the account %s: %w", owner, err)
	}
	return tag.RowsAffected() > 0, nil
}

const accountQuery = `SELECT a.owner, a.owner_name, a.quota_bytes, a.allowed_at, a.allowed_by,
	       coalesce(sum(s.used_bytes), 0)::bigint, count(s.name)::int
	  FROM %s a LEFT JOIN %s s ON s.kind = 'client' AND s.owner = a.owner
	 WHERE $1 = '' OR a.owner = $1
	 GROUP BY a.owner
	 ORDER BY a.owner`

func scanAccount(row pgx.Row) (Account, error) {
	var a Account
	err := row.Scan(&a.Owner, &a.OwnerName, &a.QuotaBytes, &a.AllowedAt, &a.AllowedBy, &a.UsedBytes, &a.Clients)
	return a, err
}

// Accounts lists the allowed accounts by employee ID, with the space their clients use.
func (r *Registry) Accounts(ctx context.Context) ([]Account, error) {
	if err := r.needClients(); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, fmt.Sprintf(accountQuery, r.tableOf("client_accounts"), r.table()), "")
	if err != nil {
		return nil, fmt.Errorf("cluster: list the allowed accounts: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Account, error) { return scanAccount(row) })
	if err != nil {
		return nil, fmt.Errorf("cluster: list the allowed accounts: %w", err)
	}
	return out, nil
}

// Account returns an allowed account with the space its clients use, or ErrNotAllowed.
func (r *Registry) Account(ctx context.Context, owner string) (Account, error) {
	if err := r.needClients(); err != nil {
		return Account{}, err
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return Account{}, ErrNotAllowed
	}
	a, err := scanAccount(r.pool.QueryRow(ctx, fmt.Sprintf(accountQuery, r.tableOf("client_accounts"), r.table()), owner))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Account{}, ErrNotAllowed
	case err != nil:
		return Account{}, fmt.Errorf("cluster: read the account %s: %w", owner, err)
	}
	return a, nil
}

// newToken makes a sign-in: 32 random bytes in base64 (URL alphabet), and the SHA-256 that the register keeps of it.
func newToken() (token string, sum []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("cluster: make a sign-in: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, tokenSum(token), nil
}

func tokenSum(token string) []byte {
	s := sha256.Sum256([]byte(token))
	return s[:]
}

// querier is a pool or a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// IssueToken makes a sign-in for a client, for its owner, and returns it. It is shown once: the register keeps its SHA-256
// only. The owner of the client must be an allowed account.
func (r *Registry) IssueToken(ctx context.Context, client, computer string) (string, error) {
	if err := r.needClients(); err != nil {
		return "", err
	}
	return r.issueToken(ctx, r.pool, client, computer)
}

func (r *Registry) issueToken(ctx context.Context, q querier, client, computer string) (string, error) {
	computer, err := cleanText("name of the computer", computer, false, 255)
	if err != nil {
		return "", err
	}
	token, sum, err := newToken()
	if err != nil {
		return "", err
	}
	tag, err := q.Exec(ctx, `INSERT INTO `+r.tableOf("client_tokens")+` (token_sha256, client, owner, computer)
		SELECT $1, s.name, a.owner, $3
		  FROM `+r.table()+` s JOIN `+r.tableOf("client_accounts")+` a ON a.owner = s.owner
		 WHERE s.name = $2 AND s.kind = 'client'`, sum, client, computer)
	if err != nil {
		return "", fmt.Errorf("cluster: make a sign-in for the client %s: %w", client, err)
	}
	if tag.RowsAffected() == 0 {
		var found bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+r.table()+` WHERE name = $1 AND kind = 'client')`, client).Scan(&found); err != nil {
			return "", fmt.Errorf("cluster: look for the client %s: %w", client, err)
		}
		if !found {
			return "", ErrUnknownPC
		}
		return "", ErrNotAllowed
	}
	return token, nil
}

// Authenticate looks a sign-in up and returns whose it is, or ErrUnknownToken. A sign-in ends when it is revoked, when its
// client is taken over by another computer or taken out of the register, and when its account is no longer allowed.
func (r *Registry) Authenticate(ctx context.Context, token string) (Token, error) {
	if err := r.needClients(); err != nil {
		return Token{}, err
	}
	if token == "" || len(token) > 128 {
		return Token{}, ErrUnknownToken
	}
	sum := tokenSum(token)
	var t Token
	var stale bool
	err := r.pool.QueryRow(ctx, `SELECT client, owner, computer, created_at, last_used_at,
		       last_used_at IS NULL OR last_used_at < now() - make_interval(secs => $2)
		  FROM `+r.tableOf("client_tokens")+` WHERE token_sha256 = $1`, sum, tokenUseEvery.Seconds()).
		Scan(&t.PC, &t.Owner, &t.Computer, &t.CreatedAt, &t.LastUsedAt, &stale)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Token{}, ErrUnknownToken
	case err != nil:
		return Token{}, fmt.Errorf("cluster: look a sign-in up: %w", err)
	}
	if stale {
		if err := r.pool.QueryRow(ctx, `UPDATE `+r.tableOf("client_tokens")+` SET last_used_at = now() WHERE token_sha256 = $1
			RETURNING last_used_at`, sum).Scan(&t.LastUsedAt); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Token{}, fmt.Errorf("cluster: record the use of a sign-in: %w", err)
		}
	}
	return t, nil
}

// RevokeToken ends one sign-in and says whether it was there.
func (r *Registry) RevokeToken(ctx context.Context, token string) (bool, error) {
	if err := r.needClients(); err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM `+r.tableOf("client_tokens")+` WHERE token_sha256 = $1`, tokenSum(token))
	if err != nil {
		return false, fmt.Errorf("cluster: end a sign-in: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// RevokePCTokens ends every sign-in of a client and says how many there were.
func (r *Registry) RevokePCTokens(ctx context.Context, client string) (int64, error) {
	if err := r.needClients(); err != nil {
		return 0, err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM `+r.tableOf("client_tokens")+` WHERE client = $1`, client)
	if err != nil {
		return 0, fmt.Errorf("cluster: end the sign-ins of the client %s: %w", client, err)
	}
	return tag.RowsAffected(), nil
}

// TakeOver gives a client to a new computer of the same owner: in one transaction the sign-ins of the old computer end,
// the client gets the name and the id of the new computer, and a sign-in for the new one is made and returned. The host
// switches every folder of the client off first (docs/client-plan.md, 3.6); that is in the schema of the client, not here.
func (r *Registry) TakeOver(ctx context.Context, client, owner, computer, machine string) (string, error) {
	if err := r.needClients(); err != nil {
		return "", err
	}
	computer, err := cleanText("name of the computer", computer, true, 255)
	if err != nil {
		return "", err
	}
	if err := ValidMachine(machine); err != nil {
		return "", err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("cluster: take over the client %s: %w", client, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var current string
	err = tx.QueryRow(ctx, `SELECT owner FROM `+r.table()+` WHERE name = $1 AND kind = 'client' FOR UPDATE`, client).Scan(&current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", ErrUnknownPC
	case err != nil:
		return "", fmt.Errorf("cluster: take over the client %s: %w", client, err)
	case current != strings.TrimSpace(owner):
		return "", ErrNotOwner
	}
	if _, err := tx.Exec(ctx, `DELETE FROM `+r.tableOf("client_tokens")+` WHERE client = $1`, client); err != nil {
		return "", fmt.Errorf("cluster: end the sign-ins of the client %s: %w", client, err)
	}
	_, err = tx.Exec(ctx, `UPDATE `+r.table()+` SET computer = $2, machine = $3 WHERE name = $1`, client, computer, machine)
	if constraint, ok := uniqueViolation(err); ok && constraint == "servers_machine_uq" {
		return "", ErrMachineTaken
	}
	if err != nil {
		return "", fmt.Errorf("cluster: take over the client %s: %w", client, err)
	}
	token, err := r.issueToken(ctx, tx, client, computer)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("cluster: take over the client %s: %w", client, err)
	}
	return token, nil
}

// SetPCStorage changes where the content of a client is: StorageServer (path empty) or StorageFolder with the shared
// folder that the client writes itself. The host allows it only while the client has no backup, because the content that
// is stored already would be left behind.
func (r *Registry) SetPCStorage(ctx context.Context, name, storage, path string) error {
	if err := r.needClients(); err != nil {
		return err
	}
	path, err := cleanText("shared folder", path, storage == StorageFolder, 1024)
	switch {
	case err != nil:
		return err
	case storage != StorageServer && storage != StorageFolder:
		return fmt.Errorf("cluster: %q is not a kind of storage", storage)
	case storage == StorageServer && path != "":
		return errors.New("cluster: a client whose content is on its host has no shared folder")
	}
	tag, err := r.pool.Exec(ctx, `UPDATE `+r.table()+` SET storage = $2, storage_path = $3 WHERE name = $1 AND kind = 'client'`, name, storage, path)
	if err != nil {
		return fmt.Errorf("cluster: change the storage of the client %s: %w", name, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownPC
	}
	return nil
}

// AddPCUsage adds delta bytes (negative: takes them away) to the space a client uses, at once and without reading it
// first, so that the content that two calls store at the same time is counted twice and not once.
func (r *Registry) AddPCUsage(ctx context.Context, name string, delta int64) error {
	if err := r.needClients(); err != nil {
		return err
	}
	tag, err := r.pool.Exec(ctx, `UPDATE `+r.table()+` SET used_bytes = greatest(used_bytes + $2, 0) WHERE name = $1 AND kind = 'client'`, name, delta)
	if err != nil {
		return fmt.Errorf("cluster: count the space of the client %s: %w", name, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownPC
	}
	return nil
}
