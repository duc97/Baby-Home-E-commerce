package model

import (
	"errors"
	"time"
)

// Purposes of a consent (user_consents.purpose). TERMS is accepted at sign-in, the others are
// the shopper's own choices through SetConsent.
const (
	ConsentTerms           = "TERMS"
	ConsentPersonalization = "PERSONALIZATION"
	ConsentMarketing       = "MARKETING"
	ConsentChildData       = "CHILD_DATA"
)

// SettablePurposes are the purposes SetConsent accepts, in the order GetProfile lists them.
var SettablePurposes = []string{ConsentPersonalization, ConsentMarketing, ConsentChildData}

// PolicyVersion is the policy text in force, for every purpose; it is the date of the text the
// storefront shows (the dev seed uses the same). A client that shows an older text is refused with
// ErrPolicyOutdated, so no consent is ever recorded against a text that is no longer in force.
// shortcut: one version for all four purposes and a constant, split or load from config when the
// texts start to change separately; deploy the backend before the storefront that sends the new one.
const PolicyVersion = "2026-09-01"

// Why a consent call is refused. ErrPolicyOutdated: the version is not the current one;
// ErrConsentRequired: the shopper has not granted CHILD_DATA.
var (
	ErrPolicyOutdated  = errors.New("policy version outdated")
	ErrConsentRequired = errors.New("consent required")
)

// Consent is the answer now in force for a purpose. A purpose never answered has Granted false,
// no PolicyVersion and a zero UpdatedAt (no row is "not granted": nothing is ticked by default).
type Consent struct {
	Purpose       string
	Granted       bool
	PolicyVersion string
	UpdatedAt     time.Time
}

// SetConsentResult is the answer in force after SetConsent and how many children it deleted.
type SetConsentResult struct {
	Consent         Consent
	ChildrenDeleted int
}
