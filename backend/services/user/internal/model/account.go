package model

import (
	"errors"
	"time"
)

// ErrRoleHeld means the account holds a role (ADMIN, CONTENT_EDITOR, SUPPORT) and cannot be deleted
// until it is revoked: the audit log and role grants still name it.
var ErrRoleHeld = errors.New("account holds a role")

// ExportSchemaVersion is the version of the export file's shape (ExportMyDataResponse).
const ExportSchemaVersion = 1

// ConsentRecord is one row of the consent history.
type ConsentRecord struct {
	Purpose, PolicyVersion, Source string
	Granted                        bool
	CreatedAt                      time.Time
}

// RoleGrant is a role the account holds.
type RoleGrant struct {
	Role      string
	GrantedAt time.Time
}

// Export is everything the user service holds about one account.
type Export struct {
	ExportedAt time.Time
	Phone      string
	CreatedAt  time.Time
	Children   []Child
	Addresses  []Address
	Prefs      []NotificationPref
	Consents   []ConsentRecord
	Roles      []RoleGrant
}

// ErrAdminExists means an ADMIN is already granted: the bootstrap that makes the first one is over.
var ErrAdminExists = errors.New("an admin exists")

// ValidRole reports whether role is one of the values user_roles accepts.
func ValidRole(role string) bool {
	return role == "ADMIN" || role == "CONTENT_EDITOR" || role == "SUPPORT"
}

// What the staff management API (B4.6c) answers besides data.
var (
	ErrForbidden   = errors.New("not an admin") // the actor does not hold ADMIN (now, in Postgres)
	ErrRoleExists  = errors.New("role held")    // the grant is already there
	ErrLastAdmin   = errors.New("last admin")   // the revoke would leave no ADMIN
	ErrAdminLimit  = errors.New("admin limit")  // the grant would make more than MaxAdmins ADMINs
	ErrLastPasskey = errors.New("last passkey") // the revoke would leave the account no way to sign in
)

// MaxAdmins is how many accounts may hold ADMIN at once (decision 2026-12-07).
const MaxAdmins = 5

// PendingAction is an ADMIN change (action: role.grant, role.revoke or passkey.enroll_code) that waits for a second ADMIN (P3a).
type PendingAction struct {
	ID, Action, TargetUser, Role, RequestedBy string
	RequestedAt, ExpiresAt                    time.Time
}

// StaffMember is an account that holds roles. Only an ADMIN reads the list, so it carries the phone as stored and the name.
type StaffMember struct {
	UserID      string
	Phone       string
	FullName    string
	MaskedPhone string
	Roles       []RoleGrant
	Passkeys    int
}
