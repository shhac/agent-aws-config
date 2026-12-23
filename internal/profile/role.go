package profile

import (
	"regexp"
	"strings"
)

var rolePattern = regexp.MustCompile(`^arn:(aws[a-z-]*):iam::(\d{12}):role/(.+)$`)

// Role is a parsed role_arn.
type Role struct {
	Partition, AccountID, Path string
}

// ParseRole reads a role ARN.
func ParseRole(arn string) (Role, bool) {
	m := rolePattern.FindStringSubmatch(arn)
	if m == nil {
		return Role{}, false
	}
	return Role{Partition: m[1], AccountID: m[2], Path: m[3]}, true
}

// ARN renders the role back.
func (r Role) ARN() string {
	return "arn:" + r.Partition + ":iam::" + r.AccountID + ":role/" + r.Path
}

// Name is the role without its path.
func (r Role) Name() string { return r.Path[strings.LastIndex(r.Path, "/")+1:] }

// Role returns the profile's role, if it has one.
func (p *Profile) Role() (Role, bool) { return ParseRole(p.Get(RoleARN)) }
