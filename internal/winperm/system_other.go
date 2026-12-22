//go:build !windows

package winperm

// Native is the System of this computer; outside Windows every call is ErrUnsupported.
func Native() System { return unsupported{} }

type unsupported struct{}

func (unsupported) Domain() string                         { return "" }
func (unsupported) Lookup(string) (Principal, error)       { return Principal{}, ErrUnsupported }
func (unsupported) Shares() ([]Share, error)               { return nil, ErrUnsupported }
func (unsupported) Share(string) (Share, error)            { return Share{}, ErrUnsupported }
func (unsupported) AddShare(string, string, string) error  { return ErrUnsupported }
func (unsupported) SetShare(string, string, []Entry) error { return ErrUnsupported }
func (unsupported) DeleteShare(string) error               { return ErrUnsupported }
func (unsupported) FolderACL(string) (ACL, error)          { return ACL{}, ErrUnsupported }
func (unsupported) SetFolderACL(string, bool, []Entry) error {
	return ErrUnsupported
}
func (unsupported) Groups() ([]Group, error)            { return nil, ErrUnsupported }
func (unsupported) Group(string) (Group, error)         { return Group{}, ErrUnsupported }
func (unsupported) Members(string) ([]Principal, error) { return nil, ErrUnsupported }
func (unsupported) AddGroup(string, string) error       { return ErrUnsupported }
func (unsupported) DeleteGroup(string) error            { return ErrUnsupported }
func (unsupported) AddMember(string, string) error      { return ErrUnsupported }
func (unsupported) RemoveMember(string, string) error   { return ErrUnsupported }
